package management

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/miekg/dns"
	"github.com/zmide/nsd-dns-panel/modules/sync/primary"
	"github.com/zmide/nsd-dns-panel/modules/sync/zonefile"
	"github.com/zmide/nsd-dns-panel/pkg/dnszone"
	"github.com/zmide/nsd-dns-panel/pkg/hooks"
	"github.com/zmide/nsd-dns-panel/pkg/nsdctl"
	nsddnstap "github.com/zmide/nsd-dns-panel/pkg/nsdctl/dnstap"
	nsdmetrics "github.com/zmide/nsd-dns-panel/pkg/nsdctl/metrics"
	"github.com/zmide/nsd-dns-panel/pkg/secrets"
	"github.com/zmide/nsd-dns-panel/pkg/state"
	"github.com/zmide/nsd-dns-panel/pkg/syncer"
	dnsluxo "github.com/zmide/nsd-dns-panel/service/dns/luxo"
)

type actorCtxKey struct{}

func WithActor(ctx context.Context, actor string) context.Context {
	return context.WithValue(ctx, actorCtxKey{}, actor)
}

func actorFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(actorCtxKey{}).(string); ok && v != "" {
		return v
	}
	return "admin"
}

type ManagerConfig struct {
	Version          string
	Store            state.Store
	Sealer           secrets.Sealer
	Sync             syncer.Driver
	Hooks            []hooks.Hook
	Logger           *slog.Logger
	FlattenResolvers []string
	FlattenInterval  time.Duration
	DnstapListen     string
}

type prevZoneSnap struct {
	total    uint64
	nxdomain uint64
	servfail uint64
	udp      uint64
	tcp      uint64
	tls      uint64
	ipv4     uint64
	ipv6     uint64
	qtypes   map[string]uint64
	rcodes   map[string]uint64
}

type prevStatsSnap struct {
	at       time.Time
	total    uint64
	nxdomain uint64
	servfail uint64
	udp      uint64
	tcp      uint64
	tls      uint64
	ipv4     uint64
	ipv6     uint64
	qtypes   map[string]uint64
	rcodes   map[string]uint64
	zones    map[string]prevZoneSnap
}

// Manager implements all Cloudflare-aligned DNS control-plane operations,
// zone compilation, NSD synchronization, DNSSEC, Flattening, Revisions, and Analytics.
type Manager struct {
	version   string
	store     state.Store
	sealer    secrets.Sealer
	sync      syncer.Driver
	zfDriver  *zonefile.Driver
	hooks     []hooks.Hook
	logger    *slog.Logger
	flattener *dnszone.Flattener
	flatIntv  time.Duration

	zoneMu sync.Mutex // serializes zone compilation & serial updates

	subMu       sync.RWMutex
	subscribers map[string]chan dnsluxo.SyncUpdate

	statsMu   sync.Mutex
	prevStats map[string]*prevStatsSnap

	dnstapListen string
	dnstapCol    *nsddnstap.Collector

	workerCancel context.CancelFunc
	workerWG     sync.WaitGroup
}

func NewManager(cfg ManagerConfig) *Manager {
	intv := cfg.FlattenInterval
	if intv <= 0 {
		intv = 60 * time.Second
	}
	return &Manager{
		version:     cfg.Version,
		store:       cfg.Store,
		sealer:      cfg.Sealer,
		sync:        cfg.Sync,
		zfDriver:    &zonefile.Driver{ZonefileTemplate: "%s.zone"},
		hooks:       cfg.Hooks,
		logger:      cfg.Logger,
		flattener:    dnszone.NewFlattener(cfg.FlattenResolvers),
		flatIntv:     intv,
		subscribers:  make(map[string]chan dnsluxo.SyncUpdate),
		prevStats:    make(map[string]*prevStatsSnap),
		dnstapListen: strings.TrimSpace(cfg.DnstapListen),
	}
}

// SubscribeSync registers a live subscriber channel for SyncUpdate events (Luxo WebSocket stream).
func (m *Manager) SubscribeSync() (string, <-chan dnsluxo.SyncUpdate) {
	id := uuid.NewString()
	ch := make(chan dnsluxo.SyncUpdate, 32)
	m.subMu.Lock()
	m.subscribers[id] = ch
	m.subMu.Unlock()
	return id, ch
}

func (m *Manager) UnsubscribeSync(id string) {
	m.subMu.Lock()
	if ch, ok := m.subscribers[id]; ok {
		delete(m.subscribers, id)
		close(ch)
	}
	m.subMu.Unlock()
}

func (m *Manager) broadcastSync(u dnsluxo.SyncUpdate) {
	if u.Timestamp == "" {
		u.Timestamp = time.Now().UTC().Format(time.RFC3339)
	}
	m.subMu.RLock()
	defer m.subMu.RUnlock()
	for _, ch := range m.subscribers {
		select {
		case ch <- u:
		default:
		}
	}
}

func (m *Manager) emitAudit(ctx context.Context, zoneID, action, resType, resID, summary string, detail map[string]any) {
	actor := actorFromContext(ctx)
	detBytes, _ := json.Marshal(detail)
	_ = m.store.AddAuditLog(ctx, &state.AuditLogEntity{
		ZoneID:       zoneID,
		Action:       action,
		ResourceType: resType,
		ResourceID:   resID,
		Actor:        actor,
		Summary:      summary,
		DetailJSON:   string(detBytes),
	})
	ev := hooks.Event{
		Name:         action,
		Actor:        actor,
		ResourceType: resType,
		ResourceID:   resID,
		Summary:      summary,
		Detail:       detail,
		Timestamp:    time.Now().UTC(),
	}
	for _, h := range m.hooks {
		go func(hk hooks.Hook) {
			c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = hk.OnEvent(c, ev)
		}(h)
	}
}

// BootstrapZones loads all persisted zones into the Hidden Primary server on startup.
func (m *Manager) BootstrapZones(ctx context.Context) error {
	pri, ok := m.sync.(*primary.Driver)
	if !ok {
		return nil
	}
	nodes, err := m.decryptedNodes(ctx)
	if err == nil {
		for _, n := range nodes {
			pri.RegisterTSIG(n.TSIGKeyName, n.TSIGSecret)
		}
	}
	zones, err := m.store.ListZones(ctx, "")
	if err != nil {
		return err
	}
	var catMembers []dnszone.CatalogMember
	for _, z := range zones {
		recs, err := m.store.ListAllZoneRecords(ctx, z.ID)
		if err != nil {
			continue
		}
		dnssecCfg, _ := m.loadDNSSECConfig(ctx, z)
		compiled, err := dnszone.CompileZone(zoneEntityToConfig(z), toLogicalRecords(recs), dnssecCfg)
		if err != nil {
			continue
		}
		pri.SetZone(syncer.PublishedZone{
			Zone:        zoneEntityToConfig(z),
			Pattern:     z.Pattern,
			NewSerial:   z.Serial,
			CompiledRRs: compiled,
		})
		if z.CatalogEnabled {
			catMembers = append(catMembers, dnszone.CatalogMember{ZoneName: z.Name, Group: z.CatalogGroup})
		}
	}
	if len(catMembers) > 0 {
		_ = pri.UpdateCatalog(ctx, catMembers, nodes)
	}
	return nil
}

// --- Background Workers ---

func (m *Manager) StartWorkers() {
	if m.dnstapListen != "" && m.dnstapCol == nil {
		col := nsddnstap.NewCollector(m.dnstapListen, 4000)
		if err := col.Start(); err != nil {
			if m.logger != nil {
				m.logger.Warn("dnstap collector failed to start", "addr", m.dnstapListen, "error", err)
			}
		} else {
			m.dnstapCol = col
			if m.logger != nil {
				m.logger.Info("dnstap query collector started", "addr", col.Addr())
			}
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.workerCancel = cancel

	// Worker 1: Periodic Node Health & Analytics Collector
	m.workerWG.Add(1)
	go func() {
		defer m.workerWG.Done()
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				m.pollNodesAndAnalytics(ctx)
			}
		}
	}()

	// Worker 2: Periodic CNAME Flattener
	m.workerWG.Add(1)
	go func() {
		defer m.workerWG.Done()
		ticker := time.NewTicker(m.flatIntv)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				m.refreshFlattenedCNAMEs(ctx)
			}
		}
	}()
}

func (m *Manager) StopWorkers() {
	if m.workerCancel != nil {
		m.workerCancel()
		m.workerWG.Wait()
	}
	if m.dnstapCol != nil {
		_ = m.dnstapCol.Stop()
		m.dnstapCol = nil
	}
}

// DnstapAddr returns the bound dnstap listener address when active.
func (m *Manager) DnstapAddr() string {
	if m.dnstapCol == nil {
		return ""
	}
	return m.dnstapCol.Addr()
}

func (m *Manager) pollNodesAndAnalytics(ctx context.Context) {
	nodes, err := m.store.ListNodes(ctx)
	if err != nil {
		return
	}
	for _, n := range nodes {
		ep, err := m.decryptNode(n)
		if err != nil {
			continue
		}
		client, err := m.controlClient(ep)
		if err != nil {
			n.Healthy = false
			n.LastError = err.Error()
			n.LastCheckedAt = time.Now().UTC()
			_ = m.store.SaveNode(ctx, &n)
			continue
		}
		st, err := client.Status(ctx)
		if err != nil {
			n.Healthy = false
			n.LastError = err.Error()
			n.LastCheckedAt = time.Now().UTC()
			_ = m.store.SaveNode(ctx, &n)
			continue
		}
		n.Healthy = true
		n.NSDVersion = st.Version
		n.Verbosity = st.Verbosity
		n.Ratelimit = st.Ratelimit
		n.LastError = ""
		n.LastCheckedAt = time.Now().UTC()

		if zs, err := client.ZoneStatus(ctx, ""); err == nil {
			n.ZoneCount = len(zs)
		}
		_ = m.store.SaveNode(ctx, &n)

		var stats *nsdctl.StatsReport
		if strings.TrimSpace(n.MetricsURL) != "" {
			if ms, merr := nsdmetrics.Scrape(ctx, n.MetricsURL); merr == nil {
				stats = ms
			}
		}
		if stats == nil {
			if cs, cerr := client.StatsNoReset(ctx); cerr == nil {
				stats = cs
			}
		}
		if stats != nil {
			m.recordStatsSample(ctx, n.ID, stats)
		}
	}
}

func (m *Manager) recordStatsSample(ctx context.Context, nodeID string, rep *nsdctl.StatsReport) {
	now := time.Now().UTC()
	m.statsMu.Lock()
	prev := m.prevStats[nodeID]
	cur := &prevStatsSnap{
		at:        now,
		total:     rep.Total.TotalQueries,
		nxdomain:  rep.Total.RCodes["NXDOMAIN"],
		servfail:  rep.Total.RCodes["SERVFAIL"],
		udp:       rep.Total.UDP + rep.Total.UDP6,
		tcp:       rep.Total.TCP + rep.Total.TCP6,
		tls:       rep.Total.TLS + rep.Total.TLS6,
		ipv4:      rep.Total.UDP + rep.Total.TCP + rep.Total.TLS,
		ipv6:      rep.Total.UDP6 + rep.Total.TCP6 + rep.Total.TLS6,
		qtypes:   maps.Clone(rep.Total.QTypes),
		rcodes:   maps.Clone(rep.Total.RCodes),
		zones:    make(map[string]prevZoneSnap, len(rep.Zones)),
	}
	for zn, zb := range rep.Zones {
		cur.zones[zn] = prevZoneSnap{
			total:    zb.TotalQueries,
			nxdomain: zb.RCodes["NXDOMAIN"],
			servfail: zb.RCodes["SERVFAIL"],
			udp:      zb.UDP + zb.UDP6,
			tcp:      zb.TCP + zb.TCP6,
			tls:      zb.TLS + zb.TLS6,
			ipv4:     zb.UDP + zb.TCP + zb.TLS,
			ipv6:     zb.UDP6 + zb.TCP6 + zb.TLS6,
			qtypes:   maps.Clone(zb.QTypes),
			rcodes:   maps.Clone(zb.RCodes),
		}
	}
	m.prevStats[nodeID] = cur
	m.statsMu.Unlock()

	diff := func(a, b uint64) int64 {
		if a >= b {
			return int64(a - b)
		}
		return int64(a) // counter reset / restart
	}

	var dt float64 = 15
	var dTotal, dNX, dSF, dUDP, dTCP, dTLS, dV4, dV6 int64
	dQTypes := make(map[string]uint64)
	dRCodes := make(map[string]uint64)

	if prev == nil {
		dTotal = int64(cur.total)
		dNX = int64(cur.nxdomain)
		dSF = int64(cur.servfail)
		dUDP = int64(cur.udp)
		dTCP = int64(cur.tcp)
		dTLS = int64(cur.tls)
		dV4 = int64(cur.ipv4)
		dV6 = int64(cur.ipv6)
		dQTypes = cur.qtypes
		dRCodes = cur.rcodes
	} else {
		dt = max(now.Sub(prev.at).Seconds(), 1)
		dTotal = diff(cur.total, prev.total)
		dNX = diff(cur.nxdomain, prev.nxdomain)
		dSF = diff(cur.servfail, prev.servfail)
		dUDP = diff(cur.udp, prev.udp)
		dTCP = diff(cur.tcp, prev.tcp)
		dTLS = diff(cur.tls, prev.tls)
		dV4 = diff(cur.ipv4, prev.ipv4)
		dV6 = diff(cur.ipv6, prev.ipv6)
		for k, v := range cur.qtypes {
			if dv := diff(v, prev.qtypes[k]); dv > 0 {
				dQTypes[k] = uint64(dv)
			}
		}
		for k, v := range cur.rcodes {
			if dv := diff(v, prev.rcodes[k]); dv > 0 {
				dRCodes[k] = uint64(dv)
			}
		}
	}

	qtJSON, _ := json.Marshal(dQTypes)
	rcJSON, _ := json.Marshal(dRCodes)
	_ = m.store.AddAnalyticsSample(ctx, &state.AnalyticsSampleEntity{
		NodeID:     nodeID,
		ZoneName:   "",
		Timestamp:  now,
		Queries:    dTotal,
		QPS:        float64(dTotal) / dt,
		NXDOMAIN:   dNX,
		SERVFAIL:   dSF,
		UDP:        dUDP,
		TCP:        dTCP,
		TLS:        dTLS,
		IPv4:       dV4,
		IPv6:       dV6,
		QTypesJSON: string(qtJSON),
		RCodesJSON: string(rcJSON),
	})

	// Per-zone delta samples if zonestats enabled.
	for zn, curZ := range cur.zones {
		var prevZ prevZoneSnap
		hasPrev := false
		if prev != nil {
			prevZ, hasPrev = prev.zones[zn]
		}
		var dz, zNX, zSF, zUDP, zTCP, zTLS, zV4, zV6 int64
		zQTypes := make(map[string]uint64)
		zRCodes := make(map[string]uint64)
		if !hasPrev {
			dz = int64(curZ.total)
			zNX = int64(curZ.nxdomain)
			zSF = int64(curZ.servfail)
			zUDP = int64(curZ.udp)
			zTCP = int64(curZ.tcp)
			zTLS = int64(curZ.tls)
			zV4 = int64(curZ.ipv4)
			zV6 = int64(curZ.ipv6)
			zQTypes = curZ.qtypes
			zRCodes = curZ.rcodes
		} else {
			dz = diff(curZ.total, prevZ.total)
			zNX = diff(curZ.nxdomain, prevZ.nxdomain)
			zSF = diff(curZ.servfail, prevZ.servfail)
			zUDP = diff(curZ.udp, prevZ.udp)
			zTCP = diff(curZ.tcp, prevZ.tcp)
			zTLS = diff(curZ.tls, prevZ.tls)
			zV4 = diff(curZ.ipv4, prevZ.ipv4)
			zV6 = diff(curZ.ipv6, prevZ.ipv6)
			for k, v := range curZ.qtypes {
				if dv := diff(v, prevZ.qtypes[k]); dv > 0 {
					zQTypes[k] = uint64(dv)
				}
			}
			for k, v := range curZ.rcodes {
				if dv := diff(v, prevZ.rcodes[k]); dv > 0 {
					zRCodes[k] = uint64(dv)
				}
			}
		}
		zqt, _ := json.Marshal(zQTypes)
		zrc, _ := json.Marshal(zRCodes)
		_ = m.store.AddAnalyticsSample(ctx, &state.AnalyticsSampleEntity{
			NodeID:     nodeID,
			ZoneName:   dnszone.NormalizeZoneName(zn),
			Timestamp:  now,
			Queries:    dz,
			QPS:        float64(dz) / dt,
			NXDOMAIN:   zNX,
			SERVFAIL:   zSF,
			UDP:        zUDP,
			TCP:        zTCP,
			TLS:        zTLS,
			IPv4:       zV4,
			IPv6:       zV6,
			QTypesJSON: string(zqt),
			RCodesJSON: string(zrc),
		})
	}
}

func (m *Manager) refreshFlattenedCNAMEs(ctx context.Context) {
	zones, err := m.store.ListZones(ctx, "")
	if err != nil {
		return
	}
	for _, z := range zones {
		if z.FlattenMode == "disabled" || z.Paused {
			continue
		}
		recs, err := m.store.ListAllZoneRecords(ctx, z.ID)
		if err != nil {
			continue
		}
		changed := false
		for i := range recs {
			r := &recs[i]
			if r.Disabled || r.RecordType != "CNAME" {
				continue
			}
			isApex := dnszone.RelativeName(r.Name, z.Name) == "@"
			if !isApex && z.FlattenMode != "all" {
				continue
			}
			res, err := m.flattener.Resolve(ctx, r.Content)
			if err != nil {
				continue
			}
			if !slices.Equal(r.FlattenedIPs, res.IPs) {
				r.FlattenedIPs = res.IPs
				_ = m.store.SaveRecord(ctx, r)
				changed = true
			}
		}
		if changed {
			_, _ = m.PublishZone(ctx, z.ID, "CNAME Flattening auto-refresh", false)
		}
	}
}

// --- Helper conversions ---

func (m *Manager) decryptNode(n state.NodeEntity) (syncer.NodeEndpoint, error) {
	ep := syncer.NodeEndpoint{
		ID:               n.ID,
		Name:             n.Name,
		Transport:        n.Transport,
		ControlAddr:      n.ControlAddr,
		DNSAddr:          n.DNSAddr,
		MetricsURL:       n.MetricsURL,
		SyncMode:         n.SyncMode,
		DefaultPattern:   n.DefaultPattern,
		ServerCertPEM:    []byte(n.ServerCertPEM),
		ClientCertPEM:    []byte(n.ClientCertPEM),
		TSIGKeyName:      n.TSIGKeyName,
		TSIGAlgorithm:    n.TSIGAlgorithm,
		ZonesDir:         n.ZonesDir,
		ZonefileTemplate: n.ZonefileTemplate,
	}
	if n.ClientKeySealed != "" {
		raw, err := m.sealer.Open(n.ClientKeySealed, []byte("node:"+n.ID+":client_key"))
		if err != nil {
			return ep, fmt.Errorf("decrypt client key for node %s: %w", n.Name, err)
		}
		ep.ClientKeyPEM = raw
	}
	if n.TSIGSecretSealed != "" {
		raw, err := m.sealer.Open(n.TSIGSecretSealed, []byte("node:"+n.ID+":tsig_secret"))
		if err != nil {
			return ep, fmt.Errorf("decrypt TSIG secret for node %s: %w", n.Name, err)
		}
		ep.TSIGSecret = string(raw)
	}
	return ep, nil
}

func (m *Manager) decryptedNodes(ctx context.Context) ([]syncer.NodeEndpoint, error) {
	rows, err := m.store.ListNodes(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]syncer.NodeEndpoint, 0, len(rows))
	for _, n := range rows {
		ep, err := m.decryptNode(n)
		if err != nil {
			continue
		}
		out = append(out, ep)
	}
	return out, nil
}

func (m *Manager) controlClient(ep syncer.NodeEndpoint) (*nsdctl.Client, error) {
	return nsdctl.NewClient(nsdctl.Config{
		Transport:     nsdctl.Transport(ep.Transport),
		Addr:          ep.ControlAddr,
		ServerCertPEM: ep.ServerCertPEM,
		ClientCertPEM: ep.ClientCertPEM,
		ClientKeyPEM:  ep.ClientKeyPEM,
	})
}

func zoneEntityToConfig(z state.ZoneEntity) dnszone.ZoneConfig {
	return dnszone.ZoneConfig{
		Name:             z.Name,
		PrimaryNS:        z.PrimaryNS,
		AdminEmail:       z.AdminEmail,
		Serial:           z.Serial,
		SOARefresh:       z.SOARefresh,
		SOARetry:         z.SOARetry,
		SOAExpire:        z.SOAExpire,
		SOAMinimum:       z.SOAMinimum,
		DefaultTTL:       z.DefaultTTL,
		FlattenMode:      z.FlattenMode,
		ProxyIPv4Pool:    z.ProxyIPv4Pool,
		ProxyIPv6Pool:    z.ProxyIPv6Pool,
		ProxyCNAMETarget: z.ProxyCNAMETarget,
		Nameservers:      z.Nameservers,
		Paused:           z.Paused,
	}.WithDefaults()
}

func toLogicalRecords(rows []state.DNSRecordEntity) []dnszone.Record {
	out := make([]dnszone.Record, 0, len(rows))
	for _, r := range rows {
		out = append(out, dnszone.Record{
			ID:           r.ID,
			Name:         r.Name,
			Type:         r.RecordType,
			Content:      r.Content,
			TTL:          r.TTL,
			Proxied:      r.Proxied,
			Priority:     r.Priority,
			DataJSON:     r.DataJSON,
			Comment:      r.Comment,
			Tags:         r.Tags,
			Disabled:     r.Disabled,
			FlattenedIPs: r.FlattenedIPs,
		})
	}
	return out
}

func (m *Manager) loadDNSSECConfig(ctx context.Context, z state.ZoneEntity) (*dnszone.DNSSECConfig, error) {
	if !z.DNSSECEnabled {
		return nil, nil
	}
	keys, err := m.store.ListDNSSECKeys(ctx, z.ID)
	if err != nil {
		return nil, err
	}
	cfg := &dnszone.DNSSECConfig{Enabled: true}
	for _, k := range keys {
		if !k.Active {
			continue
		}
		priv, err := m.sealer.Open(k.PrivateKeySealed, []byte("dnssec:"+z.ID+":"+k.Role))
		if err != nil {
			return nil, err
		}
		mat := &dnszone.DNSSECKeyMaterial{
			Role:          k.Role,
			Algorithm:     k.Algorithm,
			Flags:         k.Flags,
			KeyTag:        k.KeyTag,
			PublicKey:     k.PublicKey,
			DNSKEYRR:      k.DNSKEYRR,
			PrivateKeyPEM: priv,
			DSRecord:      k.DSRecord,
			Digest:        k.Digest,
			DigestType:    k.DigestType,
			CreatedAt:     k.CreatedAt,
		}
		if k.Role == "KSK" {
			cfg.KSK = mat
		} else if k.Role == "ZSK" {
			cfg.ZSK = mat
		}
	}
	if cfg.KSK == nil || cfg.ZSK == nil {
		return nil, nil
	}
	return cfg, nil
}

// --- System & Node Operations ---

func (m *Manager) GetSystemInfo(ctx context.Context) (dnsluxo.SystemInfo, error) {
	nodes, _ := m.store.ListNodes(ctx)
	zones, _ := m.store.ListZones(ctx, "")
	recs, _ := m.store.CountAllRecords(ctx)
	return dnsluxo.SystemInfo{
		Version:           m.version,
		SyncDriver:        m.sync.Name(),
		PrimaryListenAddr: m.sync.PrimaryListenAddr(),
		CatalogZone:       m.sync.CatalogZoneName(),
		NodeCount:         int64(len(nodes)),
		ZoneCount:         int64(len(zones)),
		RecordCount:       recs,
	}, nil
}

func (m *Manager) ListNodes(ctx context.Context) ([]dnsluxo.NodeInfo, error) {
	rows, err := m.store.ListNodes(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]dnsluxo.NodeInfo, 0, len(rows))
	for _, n := range rows {
		out = append(out, nodeEntityToLuxo(n))
	}
	return out, nil
}

func (m *Manager) SaveNode(ctx context.Context, in dnsluxo.SaveNodeInput) (dnsluxo.NodeInfo, error) {
	if strings.TrimSpace(in.Name) == "" {
		return dnsluxo.NodeInfo{}, errors.New("node name is required")
	}
	if strings.TrimSpace(in.ControlAddr) == "" {
		return dnsluxo.NodeInfo{}, errors.New("control address is required")
	}
	tr := strings.ToLower(strings.TrimSpace(in.Transport))
	if tr == "" {
		if strings.HasPrefix(in.ControlAddr, "/") {
			tr = "unix"
		} else {
			tr = "tls"
		}
	}
	if tr != "tls" && tr != "unix" {
		return dnsluxo.NodeInfo{}, fmt.Errorf("transport must be tls or unix, got %q", in.Transport)
	}
	mode := strings.ToLower(strings.TrimSpace(in.SyncMode))
	if mode == "" {
		mode = "primary"
	}

	var ent state.NodeEntity
	if in.Id != nil && strings.TrimSpace(*in.Id) != "" {
		if existing, err := m.store.GetNode(ctx, strings.TrimSpace(*in.Id)); err == nil {
			ent = *existing
		} else {
			ent.ID = strings.TrimSpace(*in.Id)
		}
	}
	if ent.ID == "" {
		ent.ID = uuid.NewString()
	}

	ent.Name = strings.TrimSpace(in.Name)
	ent.Transport = tr
	ent.ControlAddr = strings.TrimSpace(in.ControlAddr)
	ent.SyncMode = mode
	if in.DnsAddr != nil {
		ent.DNSAddr = strings.TrimSpace(*in.DnsAddr)
	}
	if in.MetricsUrl != nil {
		ent.MetricsURL = strings.TrimSpace(*in.MetricsUrl)
	}
	if in.DefaultPattern != nil {
		ent.DefaultPattern = strings.TrimSpace(*in.DefaultPattern)
	}
	if ent.DefaultPattern == "" {
		if mode == "zonefile" {
			ent.DefaultPattern = "primary"
		} else {
			ent.DefaultPattern = "secondary"
		}
	}
	if in.ServerCertPem != nil && strings.TrimSpace(*in.ServerCertPem) != "" {
		ent.ServerCertPEM = strings.TrimSpace(*in.ServerCertPem) + "\n"
	}
	if in.ClientCertPem != nil && strings.TrimSpace(*in.ClientCertPem) != "" {
		ent.ClientCertPEM = strings.TrimSpace(*in.ClientCertPem) + "\n"
	}
	if in.ClientKeyPem != nil && strings.TrimSpace(*in.ClientKeyPem) != "" {
		sealed, err := m.sealer.Seal([]byte(strings.TrimSpace(*in.ClientKeyPem)+"\n"), []byte("node:"+ent.ID+":client_key"))
		if err != nil {
			return dnsluxo.NodeInfo{}, err
		}
		ent.ClientKeySealed = sealed
	}
	if in.TsigKeyName != nil {
		ent.TSIGKeyName = strings.TrimSpace(*in.TsigKeyName)
	}
	if in.TsigAlgorithm != nil && strings.TrimSpace(*in.TsigAlgorithm) != "" {
		ent.TSIGAlgorithm = strings.TrimSpace(*in.TsigAlgorithm)
	} else if ent.TSIGAlgorithm == "" {
		ent.TSIGAlgorithm = "hmac-sha256"
	}
	if in.TsigSecret != nil && strings.TrimSpace(*in.TsigSecret) != "" {
		sealed, err := m.sealer.Seal([]byte(strings.TrimSpace(*in.TsigSecret)), []byte("node:"+ent.ID+":tsig_secret"))
		if err != nil {
			return dnsluxo.NodeInfo{}, err
		}
		ent.TSIGSecretSealed = sealed
		if pri, ok := m.sync.(*primary.Driver); ok && ent.TSIGKeyName != "" {
			pri.RegisterTSIG(ent.TSIGKeyName, strings.TrimSpace(*in.TsigSecret))
		}
	}
	if in.ZonesDir != nil {
		ent.ZonesDir = strings.TrimSpace(*in.ZonesDir)
	}
	if in.ZonefileTemplate != nil && strings.TrimSpace(*in.ZonefileTemplate) != "" {
		ent.ZonefileTemplate = strings.TrimSpace(*in.ZonefileTemplate)
	} else if ent.ZonefileTemplate == "" {
		ent.ZonefileTemplate = "%s.zone"
	}

	// Best-effort health probe right on save.
	if ep, err := m.decryptNode(ent); err == nil {
		if client, err := m.controlClient(ep); err == nil {
			probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			if st, err := client.Status(probeCtx); err == nil {
				ent.Healthy = true
				ent.NSDVersion = st.Version
				ent.Verbosity = st.Verbosity
				ent.Ratelimit = st.Ratelimit
				ent.LastError = ""
				if zs, err := client.ZoneStatus(probeCtx, ""); err == nil {
					ent.ZoneCount = len(zs)
				}
			} else {
				ent.Healthy = false
				ent.LastError = err.Error()
			}
			ent.LastCheckedAt = time.Now().UTC()
			cancel()
		}
	}

	if err := m.store.SaveNode(ctx, &ent); err != nil {
		return dnsluxo.NodeInfo{}, err
	}
	m.emitAudit(ctx, "", "node.saved", "node", ent.ID, "Saved NSD node "+ent.Name, map[string]any{"addr": ent.ControlAddr, "syncMode": ent.SyncMode})
	return nodeEntityToLuxo(ent), nil
}

func (m *Manager) DeleteNode(ctx context.Context, id string) (bool, error) {
	if err := m.store.DeleteNode(ctx, id); err != nil {
		return false, err
	}
	m.emitAudit(ctx, "", "node.deleted", "node", id, "Deleted NSD node "+id, nil)
	return true, nil
}

func (m *Manager) TestNode(ctx context.Context, id string) (dnsluxo.NodeTestResult, error) {
	ent, err := m.store.GetNode(ctx, id)
	if err != nil {
		return dnsluxo.NodeTestResult{}, err
	}
	ep, err := m.decryptNode(*ent)
	if err != nil {
		return dnsluxo.NodeTestResult{Ok: false, Message: err.Error()}, nil
	}
	client, err := m.controlClient(ep)
	if err != nil {
		return dnsluxo.NodeTestResult{Ok: false, Message: err.Error()}, nil
	}
	start := time.Now()
	st, err := client.Status(ctx)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		ent.Healthy = false
		ent.LastError = err.Error()
		ent.LastCheckedAt = time.Now().UTC()
		_ = m.store.SaveNode(ctx, ent)
		return dnsluxo.NodeTestResult{Ok: false, LatencyMs: latency, Message: err.Error()}, nil
	}
	pid, _ := client.ServerPID(ctx)
	ent.Healthy = true
	ent.NSDVersion = st.Version
	ent.Verbosity = st.Verbosity
	ent.Ratelimit = st.Ratelimit
	ent.LastError = ""
	ent.LastCheckedAt = time.Now().UTC()
	if zs, err := client.ZoneStatus(ctx, ""); err == nil {
		ent.ZoneCount = len(zs)
	}
	_ = m.store.SaveNode(ctx, ent)
	if stats, err := client.StatsNoReset(ctx); err == nil {
		m.recordStatsSample(ctx, ent.ID, stats)
	}
	return dnsluxo.NodeTestResult{
		Ok:         true,
		NsdVersion: st.Version,
		Verbosity:  int64(st.Verbosity),
		Ratelimit:  int64(st.Ratelimit),
		ServerPid:  int64(pid),
		LatencyMs:  latency,
		Message:    fmt.Sprintf("Connected to NSD %s (PID %d) in %dms", st.Version, pid, latency),
	}, nil
}

func (m *Manager) NodeControl(ctx context.Context, nodeID, command string, args []string) (dnsluxo.ControlResult, error) {
	ent, err := m.store.GetNode(ctx, nodeID)
	if err != nil {
		return dnsluxo.ControlResult{}, err
	}
	ep, err := m.decryptNode(*ent)
	if err != nil {
		return dnsluxo.ControlResult{Ok: false, Error: err.Error()}, nil
	}
	client, err := m.controlClient(ep)
	if err != nil {
		return dnsluxo.ControlResult{Ok: false, Error: err.Error()}, nil
	}
	cmdArgs := append([]string{strings.TrimSpace(command)}, args...)
	out, err := client.Exec(ctx, cmdArgs...)
	if err != nil {
		return dnsluxo.ControlResult{Ok: false, Error: err.Error()}, nil
	}
	m.emitAudit(ctx, "", "node.control", "node", nodeID, fmt.Sprintf("Ran nsd-control %s on %s", strings.Join(cmdArgs, " "), ent.Name), nil)
	return dnsluxo.ControlResult{Ok: true, Output: strings.TrimSpace(out)}, nil
}

func (m *Manager) SetNodeVerbosity(ctx context.Context, nodeID string, level int) (dnsluxo.ControlResult, error) {
	if level < 0 || level > 5 {
		return dnsluxo.ControlResult{Ok: false, Error: "verbosity level must be between 0 and 5"}, nil
	}
	ent, err := m.store.GetNode(ctx, nodeID)
	if err != nil {
		return dnsluxo.ControlResult{}, err
	}
	ep, err := m.decryptNode(*ent)
	if err != nil {
		return dnsluxo.ControlResult{Ok: false, Error: err.Error()}, nil
	}
	client, err := m.controlClient(ep)
	if err != nil {
		return dnsluxo.ControlResult{Ok: false, Error: err.Error()}, nil
	}
	if err := client.SetVerbosity(ctx, level); err != nil {
		return dnsluxo.ControlResult{Ok: false, Error: err.Error()}, nil
	}
	ent.Verbosity = level
	_ = m.store.SaveNode(ctx, ent)
	m.emitAudit(ctx, "", "node.verbosity", "node", ent.ID, fmt.Sprintf("Set verbosity=%d on %s", level, ent.Name), nil)
	return dnsluxo.ControlResult{Ok: true, Output: fmt.Sprintf("verbosity %d", level)}, nil
}

// SyncAllZonesToNode pushes all managed zones onto the target node using streaming `addzones`
// followed by zone transfer / reload verification.
func (m *Manager) SyncAllZonesToNode(ctx context.Context, nodeID string) (dnsluxo.ControlResult, error) {
	ent, err := m.store.GetNode(ctx, nodeID)
	if err != nil {
		return dnsluxo.ControlResult{}, err
	}
	ep, err := m.decryptNode(*ent)
	if err != nil {
		return dnsluxo.ControlResult{Ok: false, Error: err.Error()}, nil
	}
	client, err := m.controlClient(ep)
	if err != nil {
		return dnsluxo.ControlResult{Ok: false, Error: err.Error()}, nil
	}
	zones, err := m.store.ListZones(ctx, "")
	if err != nil {
		return dnsluxo.ControlResult{}, err
	}
	specs := make([]nsdctl.ZoneSpec, 0, len(zones))
	for _, z := range zones {
		if z.Paused {
			continue
		}
		pat := strings.TrimSpace(z.Pattern)
		if pat == "" {
			pat = strings.TrimSpace(ent.DefaultPattern)
		}
		if pat == "" {
			pat = "default"
		}
		specs = append(specs, nsdctl.ZoneSpec{Zone: z.Name, Pattern: pat})
	}
	if len(specs) == 0 {
		return dnsluxo.ControlResult{Ok: true, Output: "no active zones to sync"}, nil
	}
	batch, err := client.AddZones(ctx, specs)
	if err != nil {
		return dnsluxo.ControlResult{Ok: false, Error: err.Error()}, nil
	}
	// Trigger transfer/reload for all synced zones.
	if ep.SyncMode == "zonefile" {
		for _, z := range zones {
			if !z.Paused {
				_, _ = m.PublishZone(ctx, z.ID, "Bulk sync to "+ent.Name, false)
			}
		}
	} else {
		_ = client.ForceTransfer(ctx, "")
	}
	if zs, err := client.ZoneStatus(ctx, ""); err == nil {
		ent.ZoneCount = len(zs)
		_ = m.store.SaveNode(ctx, ent)
	}
	m.emitAudit(ctx, "", "node.sync_all", "node", ent.ID, fmt.Sprintf("Bulk synced %d zones to %s via addzones", len(specs), ent.Name), nil)
	return dnsluxo.ControlResult{
		Ok:     len(batch.Errors) == 0,
		Output: fmt.Sprintf("synced %d zones (%d added)", len(specs), batch.ReportedCount),
		Error:  strings.Join(batch.Errors, "; "),
	}, nil
}

func (m *Manager) ListNodeZoneStatuses(ctx context.Context, nodeID string, zone *string) ([]dnsluxo.NodeZoneStatus, error) {
	ent, err := m.store.GetNode(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	ep, err := m.decryptNode(*ent)
	if err != nil {
		return nil, err
	}
	client, err := m.controlClient(ep)
	if err != nil {
		return nil, err
	}
	zArg := ""
	if zone != nil {
		zArg = *zone
	}
	statuses, err := client.ZoneStatus(ctx, zArg)
	if err != nil {
		return nil, err
	}
	out := make([]dnsluxo.NodeZoneStatus, 0, len(statuses))
	for _, s := range statuses {
		out = append(out, dnsluxo.NodeZoneStatus{
			NodeId:          ent.ID,
			NodeName:        ent.Name,
			Zone:            s.Zone,
			Pattern:         s.Pattern,
			State:           s.State,
			Role:            s.Role,
			ServedSerial:    int64(s.ServedSerial),
			ServedSince:     s.ServedSince,
			CommitSerial:    int64(s.CommitSerial),
			CommitSince:     s.CommitSince,
			NotifiedSerial:  int64(s.NotifiedSerial),
			WaitStatus:      s.Wait,
			TransferStatus:  s.Transfer,
			NotifyStatus:    s.Notify,
			CatalogRole:     s.CatalogRole,
			CatalogSerial:   int64(s.CatalogSerial),
			CatalogMembers:  int64(s.CatalogMembers),
			CatalogInvalid:  s.CatalogInvalid,
			CatalogMemberId: s.CatalogMemberID,
		})
	}
	return out, nil
}

func (m *Manager) ListTsigKeys(ctx context.Context, nodeID string) ([]dnsluxo.TsigKey, error) {
	ent, err := m.store.GetNode(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	ep, err := m.decryptNode(*ent)
	if err != nil {
		return nil, err
	}
	client, err := m.controlClient(ep)
	if err != nil {
		return nil, err
	}
	keys, err := client.PrintTSIG(ctx, "")
	if err != nil {
		return nil, err
	}
	out := make([]dnsluxo.TsigKey, 0, len(keys))
	for _, k := range keys {
		out = append(out, dnsluxo.TsigKey{Name: k.Name, Secret: k.Secret, Algorithm: k.Algorithm})
	}
	return out, nil
}

func (m *Manager) ManageTsig(ctx context.Context, in dnsluxo.ManageTsigInput) (dnsluxo.ControlResult, error) {
	ent, err := m.store.GetNode(ctx, in.NodeId)
	if err != nil {
		return dnsluxo.ControlResult{}, err
	}
	ep, err := m.decryptNode(*ent)
	if err != nil {
		return dnsluxo.ControlResult{Ok: false, Error: err.Error()}, nil
	}
	client, err := m.controlClient(ep)
	if err != nil {
		return dnsluxo.ControlResult{Ok: false, Error: err.Error()}, nil
	}
	sec, alg, zn := derefStr(in.Secret), derefStr(in.Algorithm), derefStr(in.Zone)
	switch strings.ToLower(strings.TrimSpace(in.Action)) {
	case "add":
		err = client.AddTSIG(ctx, in.Name, sec, alg)
	case "update":
		err = client.UpdateTSIG(ctx, in.Name, sec)
	case "assoc":
		err = client.AssocTSIG(ctx, zn, in.Name)
	case "delete", "del":
		err = client.DelTSIG(ctx, in.Name)
	default:
		return dnsluxo.ControlResult{Ok: false, Error: "unknown TSIG action: " + in.Action}, nil
	}
	if err != nil {
		return dnsluxo.ControlResult{Ok: false, Error: err.Error()}, nil
	}
	m.emitAudit(ctx, "", "tsig."+in.Action, "node", ent.ID, fmt.Sprintf("TSIG %s %s on %s", in.Action, in.Name, ent.Name), nil)
	return dnsluxo.ControlResult{Ok: true, Output: "ok"}, nil
}

func (m *Manager) ListCookieSecrets(ctx context.Context, nodeID string) (dnsluxo.CookieSecretState, error) {
	ent, err := m.store.GetNode(ctx, nodeID)
	if err != nil {
		return dnsluxo.CookieSecretState{}, err
	}
	ep, err := m.decryptNode(*ent)
	if err != nil {
		return dnsluxo.CookieSecretState{}, err
	}
	client, err := m.controlClient(ep)
	if err != nil {
		return dnsluxo.CookieSecretState{}, err
	}
	st, err := client.PrintCookieSecrets(ctx)
	if err != nil {
		return dnsluxo.CookieSecretState{}, err
	}
	items := make([]dnsluxo.CookieSecretItem, 0, len(st.Secrets))
	for _, s := range st.Secrets {
		items = append(items, dnsluxo.CookieSecretItem{Status: s.Status, Secret: s.Secret})
	}
	return dnsluxo.CookieSecretState{Source: st.Source, Secrets: items}, nil
}

func (m *Manager) ManageCookie(ctx context.Context, nodeID, action string, secret *string) (dnsluxo.ControlResult, error) {
	ent, err := m.store.GetNode(ctx, nodeID)
	if err != nil {
		return dnsluxo.ControlResult{}, err
	}
	ep, err := m.decryptNode(*ent)
	if err != nil {
		return dnsluxo.ControlResult{Ok: false, Error: err.Error()}, nil
	}
	client, err := m.controlClient(ep)
	if err != nil {
		return dnsluxo.ControlResult{Ok: false, Error: err.Error()}, nil
	}
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "add":
		sec := strings.TrimSpace(derefStr(secret))
		if sec == "" {
			buf := make([]byte, 16)
			if _, rerr := rand.Read(buf); rerr != nil {
				return dnsluxo.ControlResult{Ok: false, Error: rerr.Error()}, nil
			}
			sec = hex.EncodeToString(buf)
		}
		err = client.AddCookieSecret(ctx, sec)
	case "activate":
		err = client.ActivateCookieSecret(ctx)
	case "drop":
		err = client.DropCookieSecret(ctx)
	default:
		return dnsluxo.ControlResult{Ok: false, Error: "unknown cookie action: " + action}, nil
	}
	if err != nil {
		return dnsluxo.ControlResult{Ok: false, Error: err.Error()}, nil
	}
	m.emitAudit(ctx, "", "cookie."+action, "node", ent.ID, fmt.Sprintf("Cookie secret %s on %s", action, ent.Name), nil)
	return dnsluxo.ControlResult{Ok: true, Output: "ok"}, nil
}

// --- Zone Operations ---

func (m *Manager) ListZones(ctx context.Context, search *string) ([]dnsluxo.ZoneSummary, error) {
	zones, err := m.store.ListZones(ctx, derefStr(search))
	if err != nil {
		return nil, err
	}
	out := make([]dnsluxo.ZoneSummary, 0, len(zones))
	for _, z := range zones {
		recs, _ := m.store.ListAllZoneRecords(ctx, z.ID)
		var proxied int64
		for _, r := range recs {
			if r.Proxied {
				proxied++
			}
		}
		out = append(out, dnsluxo.ZoneSummary{
			Id:            z.ID,
			Name:          z.Name,
			Pattern:       z.Pattern,
			Paused:        z.Paused,
			Serial:        int64(z.Serial),
			RecordCount:   int64(len(recs)),
			ProxiedCount:  proxied,
			DnssecEnabled: z.DNSSECEnabled,
			FlattenMode:   z.FlattenMode,
			SyncStatus:    z.SyncStatus,
			SyncedNodes:   int64(z.SyncedNodes),
			TotalNodes:    int64(z.TotalNodes),
			Nameservers:   nonNilSlice(z.Nameservers),
			UpdatedAt:     z.UpdatedAt.Format(time.RFC3339),
		})
	}
	return out, nil
}

func (m *Manager) GetZone(ctx context.Context, id string) (dnsluxo.ZoneDetail, error) {
	z, err := m.store.GetZone(ctx, id)
	if err != nil {
		return dnsluxo.ZoneDetail{}, err
	}
	return m.buildZoneDetail(ctx, *z), nil
}

func (m *Manager) CreateZone(ctx context.Context, in dnsluxo.CreateZoneInput) (dnsluxo.ZoneDetail, error) {
	name := dnszone.NormalizeZoneName(in.Name)
	if err := dnszone.ValidateZoneName(name); err != nil {
		return dnsluxo.ZoneDetail{}, err
	}
	if _, err := m.store.GetZoneByName(ctx, name); err == nil {
		return dnsluxo.ZoneDetail{}, fmt.Errorf("zone %q already exists", name)
	}

	def := (dnszone.ZoneConfig{
		Name:          name,
		PrimaryNS:     derefStr(in.PrimaryNs),
		AdminEmail:    derefStr(in.AdminEmail),
		Nameservers:   in.Nameservers,
		ProxyIPv4Pool: in.ProxyIpv4Pool,
		ProxyIPv6Pool: in.ProxyIpv6Pool,
		FlattenMode:   derefStr(in.FlattenMode),
	}).WithDefaults()

	pat := strings.TrimSpace(derefStr(in.Pattern))
	if pat == "" {
		pat = "secondary"
	}
	z := &state.ZoneEntity{
		ID:            uuid.NewString(),
		Name:          def.Name,
		Pattern:       pat,
		Serial:        dnszone.NextSerial(0, time.Now().UTC()),
		PrimaryNS:     def.PrimaryNS,
		AdminEmail:    def.AdminEmail,
		SOARefresh:    def.SOARefresh,
		SOARetry:      def.SOARetry,
		SOAExpire:     def.SOAExpire,
		SOAMinimum:    def.SOAMinimum,
		DefaultTTL:    def.DefaultTTL,
		FlattenMode:   def.FlattenMode,
		ProxyIPv4Pool: def.ProxyIPv4Pool,
		ProxyIPv6Pool: def.ProxyIPv6Pool,
		Nameservers:   def.Nameservers,
		SyncStatus:    "syncing",
	}
	if err := m.store.SaveZone(ctx, z); err != nil {
		return dnsluxo.ZoneDetail{}, err
	}

	// Optional initial BIND zone import right inside the Add Zone wizard.
	if bindContent := strings.TrimSpace(derefStr(in.BindContent)); bindContent != "" {
		if prev, err := dnszone.PreviewBindImport(def, bindContent, nil); err == nil {
			for _, item := range prev.Entries {
				if item.Status == "add" {
					_ = m.store.SaveRecord(ctx, &state.DNSRecordEntity{
						ZoneID:     z.ID,
						Name:       item.Record.Name,
						RecordType: item.Record.Type,
						Content:    item.Record.Content,
						TTL:        item.Record.TTL,
						Priority:   item.Record.Priority,
						DataJSON:   item.Record.DataJSON,
					})
				}
			}
		}
	}

	m.emitAudit(ctx, z.ID, "zone.created", "zone", z.ID, "Created zone "+z.Name, map[string]any{"pattern": z.Pattern})
	_, _ = m.PublishZone(ctx, z.ID, "Initial zone creation", false)
	return m.GetZone(ctx, z.ID)
}

func (m *Manager) UpdateZoneSettings(ctx context.Context, in dnsluxo.UpdateZoneSettingsInput) (dnsluxo.ZoneDetail, error) {
	z, err := m.store.GetZone(ctx, in.Id)
	if err != nil {
		return dnsluxo.ZoneDetail{}, err
	}
	oldPattern := z.Pattern
	if in.Pattern != nil && strings.TrimSpace(*in.Pattern) != "" {
		z.Pattern = strings.TrimSpace(*in.Pattern)
	}
	if in.Paused != nil {
		z.Paused = *in.Paused
	}
	if in.PrimaryNs != nil && strings.TrimSpace(*in.PrimaryNs) != "" {
		z.PrimaryNS = strings.TrimSpace(*in.PrimaryNs)
	}
	if in.AdminEmail != nil && strings.TrimSpace(*in.AdminEmail) != "" {
		z.AdminEmail = strings.TrimSpace(*in.AdminEmail)
	}
	if in.SoaRefresh != nil && *in.SoaRefresh > 0 {
		z.SOARefresh = uint32(*in.SoaRefresh)
	}
	if in.SoaRetry != nil && *in.SoaRetry > 0 {
		z.SOARetry = uint32(*in.SoaRetry)
	}
	if in.SoaExpire != nil && *in.SoaExpire > 0 {
		z.SOAExpire = uint32(*in.SoaExpire)
	}
	if in.SoaMinimum != nil && *in.SoaMinimum > 0 {
		z.SOAMinimum = uint32(*in.SoaMinimum)
	}
	if in.DefaultTtl != nil && *in.DefaultTtl > 0 {
		z.DefaultTTL = uint32(*in.DefaultTtl)
	}
	if in.FlattenMode != nil && strings.TrimSpace(*in.FlattenMode) != "" {
		z.FlattenMode = strings.TrimSpace(*in.FlattenMode)
	}
	if in.ProxyIpv4Pool != nil {
		for _, ip := range in.ProxyIpv4Pool {
			p := net.ParseIP(strings.TrimSpace(ip))
			if p == nil || p.To4() == nil {
				return dnsluxo.ZoneDetail{}, fmt.Errorf("invalid IPv4 proxy address %q", ip)
			}
		}
		z.ProxyIPv4Pool = in.ProxyIpv4Pool
	}
	if in.ProxyIpv6Pool != nil {
		for _, ip := range in.ProxyIpv6Pool {
			p := net.ParseIP(strings.TrimSpace(ip))
			if p == nil || p.To4() != nil {
				return dnsluxo.ZoneDetail{}, fmt.Errorf("invalid IPv6 proxy address %q", ip)
			}
		}
		z.ProxyIPv6Pool = in.ProxyIpv6Pool
	}
	if in.ProxyCnameTarget != nil {
		z.ProxyCNAMETarget = strings.TrimSpace(*in.ProxyCnameTarget)
	}
	if in.CatalogEnabled != nil {
		z.CatalogEnabled = *in.CatalogEnabled
	}
	if in.CatalogGroup != nil {
		z.CatalogGroup = strings.TrimSpace(*in.CatalogGroup)
	}
	if len(in.Nameservers) > 0 {
		z.Nameservers = in.Nameservers
	}

	if err := m.store.SaveZone(ctx, z); err != nil {
		return dnsluxo.ZoneDetail{}, err
	}
	if oldPattern != z.Pattern && z.Pattern != "" {
		if eps, nerr := m.decryptedNodes(ctx); nerr == nil {
			for _, ep := range eps {
				if cli, cerr := m.controlClient(ep); cerr == nil {
					_ = cli.ChangeZone(ctx, z.Name, z.Pattern)
				}
			}
		}
	}
	m.emitAudit(ctx, z.ID, "zone.settings_updated", "zone", z.ID, "Updated settings for "+z.Name, nil)
	_, _ = m.PublishZone(ctx, z.ID, "Zone settings updated", false)
	return m.GetZone(ctx, z.ID)
}

func (m *Manager) DeleteZone(ctx context.Context, id string) (bool, error) {
	z, err := m.store.GetZone(ctx, id)
	if err != nil {
		return false, err
	}
	nodes, _ := m.decryptedNodes(ctx)
	primaryNodes, zfNodes := splitNodesByMode(nodes, m.sync.Name())
	if len(primaryNodes) > 0 {
		m.sync.DeleteZone(ctx, z.Name, primaryNodes)
	}
	if len(zfNodes) > 0 {
		m.zfDriver.DeleteZone(ctx, z.Name, zfNodes)
	}
	if err := m.store.DeleteZone(ctx, id); err != nil {
		return false, err
	}
	m.updateCatalogIfNeeded(ctx, nodes)
	m.emitAudit(ctx, id, "zone.deleted", "zone", id, "Deleted zone "+z.Name, nil)
	return true, nil
}

// PublishZone compiles the zone, increments SOA serial, records an immutable Revision + IXFR diff,
// pushes to all NSD nodes (Primary or Zonefile per node), and emits real-time SyncUpdate streams.
func (m *Manager) PublishZone(ctx context.Context, zoneID, summary string, force bool) (dnsluxo.SyncReport, error) {
	m.zoneMu.Lock()
	defer m.zoneMu.Unlock()

	z, err := m.store.GetZone(ctx, zoneID)
	if err != nil {
		return dnsluxo.SyncReport{}, err
	}
	recs, err := m.store.ListAllZoneRecords(ctx, z.ID)
	if err != nil {
		return dnsluxo.SyncReport{}, err
	}

	oldSerial := z.Serial
	newSerial := dnszone.NextSerial(oldSerial, time.Now().UTC())
	z.Serial = newSerial

	zCfg := zoneEntityToConfig(*z)
	dnssecCfg, err := m.loadDNSSECConfig(ctx, *z)
	if err != nil {
		return dnsluxo.SyncReport{}, err
	}
	compiled, err := dnszone.CompileZone(zCfg, toLogicalRecords(recs), dnssecCfg)
	if err != nil {
		return dnsluxo.SyncReport{}, err
	}

	// Compute diff against latest revision.
	var prevCompiled []dns.RR
	if revs, err := m.store.ListRevisions(ctx, z.ID, 1); err == nil && len(revs) > 0 && revs[0].CompiledRRsJSON != "" {
		var lines []string
		if json.Unmarshal([]byte(revs[0].CompiledRRsJSON), &lines) == nil {
			prevCompiled, _ = dnszone.StringsToRRs(lines)
		}
	}
	deletedRRs, addedRRs := dnszone.ComputeDiff(prevCompiled, compiled)

	recsJSON, _ := json.Marshal(recs)
	compiledLines := dnszone.RRsToStrings(compiled)
	compiledJSON, _ := json.Marshal(compiledLines)

	_ = m.store.AddRevision(ctx, &state.RevisionEntity{
		ZoneID:          z.ID,
		OldSerial:       oldSerial,
		NewSerial:       newSerial,
		Summary:         summary,
		Actor:           actorFromContext(ctx),
		RecordsJSON:     string(recsJSON),
		CompiledRRsJSON: string(compiledJSON),
		DeletedRRs:      dnszone.RRsToStrings(deletedRRs),
		AddedRRs:        dnszone.RRsToStrings(addedRRs),
	})

	comments := make(map[string]string, len(recs))
	for _, r := range recs {
		if strings.TrimSpace(r.Comment) != "" {
			key := strings.ToLower(dnszone.NormalizeFQDN(r.Name, z.Name)) + "|" + strconv.Itoa(int(dns.StringToType[r.RecordType]))
			comments[key] = r.Comment
		}
	}

	pub := syncer.PublishedZone{
		Zone:        zCfg,
		Pattern:     z.Pattern,
		OldSerial:   oldSerial,
		NewSerial:   newSerial,
		CompiledRRs: compiled,
		DeletedRRs:  deletedRRs,
		AddedRRs:    addedRRs,
		Comments:    comments,
	}

	m.broadcastSync(dnsluxo.SyncUpdate{
		ZoneId:     z.ID,
		ZoneName:   z.Name,
		Serial:     int64(newSerial),
		SyncStatus: "syncing",
		Message:    "Publishing serial " + strconv.FormatUint(uint64(newSerial), 10),
	})

	nodes, _ := m.decryptedNodes(ctx)
	var outcomes []syncer.NodeSyncOutcome
	primaryNodes, zfNodes := splitNodesByMode(nodes, m.sync.Name())
	// Always keep Hidden Primary in-memory zone fresh even if 0 nodes attached yet!
	if pri, ok := m.sync.(*primary.Driver); ok {
		pri.SetZone(pub)
	}
	if len(primaryNodes) > 0 {
		outcomes = append(outcomes, m.sync.PublishZone(ctx, pub, primaryNodes, force)...)
	}
	if len(zfNodes) > 0 {
		outcomes = append(outcomes, m.zfDriver.PublishZone(ctx, pub, zfNodes, force)...)
	}

	m.updateCatalogIfNeeded(ctx, nodes)

	syncedCount := 0
	var luxoNodes []dnsluxo.ZoneNodeSync
	for _, o := range outcomes {
		if o.Synced {
			syncedCount++
		}
		luxoNodes = append(luxoNodes, dnsluxo.ZoneNodeSync{
			NodeId:       o.NodeID,
			NodeName:     o.NodeName,
			State:        o.State,
			ServedSerial: int64(o.ServedSerial),
			CommitSerial: int64(o.CommitSerial),
			Synced:       o.Synced,
			LastError:    o.Error,
		})
	}

	status := "synced"
	if z.Paused {
		status = "paused"
	} else if len(outcomes) > 0 {
		if syncedCount == 0 {
			status = "failed"
		} else if syncedCount < len(outcomes) {
			status = "drift"
		}
	}

	nodeStatusBytes, _ := json.Marshal(luxoNodes)
	z.SyncStatus = status
	z.SyncedNodes = syncedCount
	z.TotalNodes = len(outcomes)
	z.NodeStatusesJSON = string(nodeStatusBytes)
	if err := m.store.SaveZone(ctx, z); err != nil {
		return dnsluxo.SyncReport{}, err
	}

	msg := fmt.Sprintf("Published serial %d (%d/%d nodes synced)", newSerial, syncedCount, len(outcomes))
	m.broadcastSync(dnsluxo.SyncUpdate{
		ZoneId:      z.ID,
		ZoneName:    z.Name,
		Serial:      int64(newSerial),
		SyncStatus:  status,
		SyncedNodes: int64(syncedCount),
		TotalNodes:  int64(len(outcomes)),
		Message:     msg,
	})
	m.emitAudit(ctx, z.ID, "zone.published", "zone", z.ID, summary+" (serial "+strconv.FormatUint(uint64(newSerial), 10)+")", map[string]any{"serial": newSerial, "status": status})

	return dnsluxo.SyncReport{
		ZoneId:       z.ID,
		ZoneName:     z.Name,
		Serial:       int64(newSerial),
		SyncStatus:   status,
		NodeStatuses: nonNilZoneNodeSync(luxoNodes),
		Message:      msg,
	}, nil
}

func (m *Manager) updateCatalogIfNeeded(ctx context.Context, nodes []syncer.NodeEndpoint) {
	if m.sync.CatalogZoneName() == "" {
		return
	}
	zones, err := m.store.ListZones(ctx, "")
	if err != nil {
		return
	}
	var members []dnszone.CatalogMember
	for _, z := range zones {
		if z.CatalogEnabled {
			grp := z.CatalogGroup
			if grp == "" {
				grp = z.Pattern
			}
			members = append(members, dnszone.CatalogMember{ZoneName: z.Name, Group: grp})
		}
	}
	_ = m.sync.UpdateCatalog(ctx, members, nodes)
}

// --- DNS Record CRUD ---

func (m *Manager) ListRecords(ctx context.Context, in dnsluxo.ListRecordsInput) (dnsluxo.RecordListResult, error) {
	z, err := m.store.GetZone(ctx, in.ZoneId)
	if err != nil {
		return dnsluxo.RecordListResult{}, err
	}
	page, pageSize := 1, 200
	if in.Page != nil && *in.Page > 0 {
		page = int(*in.Page)
	}
	if in.PageSize != nil && *in.PageSize > 0 {
		pageSize = int(*in.PageSize)
	}
	rows, total, err := m.store.ListRecords(ctx, state.RecordFilter{
		ZoneID:        in.ZoneId,
		Search:        derefStr(in.Search),
		RecordType:    derefStr(in.RecordType),
		ProxiedFilter: derefStr(in.ProxiedFilter),
		Tag:           derefStr(in.Tag),
		Page:          page,
		PageSize:      pageSize,
	})
	if err != nil {
		return dnsluxo.RecordListResult{}, err
	}
	zCfg := zoneEntityToConfig(*z)
	items := make([]dnsluxo.DnsRecord, 0, len(rows))
	for _, r := range rows {
		items = append(items, recordEntityToLuxo(zCfg, r))
	}
	return dnsluxo.RecordListResult{
		Items:    items,
		Total:    total,
		Page:     int64(page),
		PageSize: int64(pageSize),
	}, nil
}

func (m *Manager) CreateRecord(ctx context.Context, in dnsluxo.SaveRecordInput) (dnsluxo.DnsRecord, error) {
	return m.saveRecord(ctx, "", in)
}

func (m *Manager) UpdateRecord(ctx context.Context, id string, in dnsluxo.SaveRecordInput) (dnsluxo.DnsRecord, error) {
	if _, err := m.store.GetRecord(ctx, id); err != nil {
		return dnsluxo.DnsRecord{}, err
	}
	return m.saveRecord(ctx, id, in)
}

func (m *Manager) saveRecord(ctx context.Context, id string, in dnsluxo.SaveRecordInput) (dnsluxo.DnsRecord, error) {
	z, err := m.store.GetZone(ctx, in.ZoneId)
	if err != nil {
		return dnsluxo.DnsRecord{}, err
	}
	zCfg := zoneEntityToConfig(*z)
	existing, err := m.store.ListAllZoneRecords(ctx, z.ID)
	if err != nil {
		return dnsluxo.DnsRecord{}, err
	}

	rt := strings.ToUpper(strings.TrimSpace(in.RecordType))
	ttl := uint32(in.Ttl)
	if ttl == 0 {
		ttl = dnszone.AutoTTL
	}
	var prio *int
	if in.Priority != nil {
		p := int(*in.Priority)
		prio = &p
	}
	disabled := false
	if in.Disabled != nil {
		disabled = *in.Disabled
	}

	logical := dnszone.Record{
		ID:       id,
		Name:     dnszone.RelativeName(in.Name, z.Name),
		Type:     rt,
		Content:  strings.TrimSpace(in.Content),
		TTL:      ttl,
		Proxied:  in.Proxied && dnszone.IsProxiable(rt),
		Priority: prio,
		DataJSON: strings.TrimSpace(derefStr(in.DataJson)),
		Comment:  strings.TrimSpace(derefStr(in.Comment)),
		Tags:     cleanTags(in.Tags),
		Disabled: disabled,
	}

	if err := dnszone.ValidateRecord(zCfg, logical, toLogicalRecords(existing)); err != nil {
		return dnsluxo.DnsRecord{}, err
	}

	// Perform immediate best-effort CNAME Flattening resolution when applicable!
	if rt == "CNAME" && ((logical.Name == "@" && z.FlattenMode != "disabled") || z.FlattenMode == "all") {
		flatCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		if res, err := m.flattener.Resolve(flatCtx, logical.Content); err == nil {
			logical.FlattenedIPs = res.IPs
		}
		cancel()
	}

	ent := &state.DNSRecordEntity{
		ID:           id,
		ZoneID:       z.ID,
		Name:         logical.Name,
		RecordType:   logical.Type,
		Content:      logical.Content,
		TTL:          logical.TTL,
		Proxied:      logical.Proxied,
		Priority:     logical.Priority,
		DataJSON:     logical.DataJSON,
		Comment:      logical.Comment,
		Tags:         logical.Tags,
		Disabled:     logical.Disabled,
		FlattenedIPs: logical.FlattenedIPs,
	}
	if err := m.store.SaveRecord(ctx, ent); err != nil {
		return dnsluxo.DnsRecord{}, err
	}

	verb := "Created"
	if id != "" {
		verb = "Updated"
	}
	summary := fmt.Sprintf("%s %s %s -> %s", verb, ent.RecordType, ent.Name, ent.Content)
	_, _ = m.PublishZone(ctx, z.ID, summary, false)
	return recordEntityToLuxo(zCfg, *ent), nil
}

func (m *Manager) DeleteRecord(ctx context.Context, zoneID, id string) (bool, error) {
	rec, err := m.store.GetRecord(ctx, id)
	if err != nil {
		return false, err
	}
	if err := m.store.DeleteRecord(ctx, zoneID, id); err != nil {
		return false, err
	}
	_, _ = m.PublishZone(ctx, zoneID, fmt.Sprintf("Deleted %s %s", rec.RecordType, rec.Name), false)
	return true, nil
}

func (m *Manager) BatchRecords(ctx context.Context, in dnsluxo.BatchRecordsInput) (dnsluxo.BatchResult, error) {
	if len(in.RecordIds) == 0 {
		return dnsluxo.BatchResult{}, nil
	}
	var affected int64
	switch strings.ToLower(strings.TrimSpace(in.Action)) {
	case "delete":
		for _, id := range in.RecordIds {
			if err := m.store.DeleteRecord(ctx, in.ZoneId, id); err == nil {
				affected++
			}
		}
	case "set_ttl":
		if in.Ttl == nil || *in.Ttl < 1 {
			return dnsluxo.BatchResult{}, errors.New("valid ttl is required")
		}
		for _, id := range in.RecordIds {
			if rec, err := m.store.GetRecord(ctx, id); err == nil && rec.ZoneID == in.ZoneId {
				rec.TTL = uint32(*in.Ttl)
				if m.store.SaveRecord(ctx, rec) == nil {
					affected++
				}
			}
		}
	case "set_proxied":
		if in.Proxied == nil {
			return dnsluxo.BatchResult{}, errors.New("proxied boolean is required")
		}
		for _, id := range in.RecordIds {
			if rec, err := m.store.GetRecord(ctx, id); err == nil && rec.ZoneID == in.ZoneId && dnszone.IsProxiable(rec.RecordType) {
				rec.Proxied = *in.Proxied
				if m.store.SaveRecord(ctx, rec) == nil {
					affected++
				}
			}
		}
	default:
		return dnsluxo.BatchResult{}, fmt.Errorf("unknown batch action %q", in.Action)
	}
	rep, err := m.PublishZone(ctx, in.ZoneId, fmt.Sprintf("Batch %s (%d records)", in.Action, affected), false)
	if err != nil {
		return dnsluxo.BatchResult{}, err
	}
	return dnsluxo.BatchResult{Affected: affected, Serial: rep.Serial, SyncStatus: rep.SyncStatus}, nil
}

// --- BIND Import / Export & Live Lookup ---

func (m *Manager) PreviewBindImport(ctx context.Context, zoneID, content string) (dnsluxo.BindImportPreview, error) {
	z, err := m.store.GetZone(ctx, zoneID)
	if err != nil {
		return dnsluxo.BindImportPreview{}, err
	}
	existing, err := m.store.ListAllZoneRecords(ctx, z.ID)
	if err != nil {
		return dnsluxo.BindImportPreview{}, err
	}
	summary, err := dnszone.PreviewBindImport(zoneEntityToConfig(*z), content, toLogicalRecords(existing))
	if err != nil {
		return dnsluxo.BindImportPreview{}, err
	}
	items := make([]dnsluxo.BindImportItem, 0, len(summary.Entries))
	for _, e := range summary.Entries {
		items = append(items, dnsluxo.BindImportItem{
			Name:       e.Record.Name,
			RecordType: e.Record.Type,
			Content:    e.Record.Content,
			Ttl:        int64(e.Record.TTL),
			Status:     e.Status,
			Reason:     e.Reason,
		})
	}
	return dnsluxo.BindImportPreview{
		TotalParsed: int64(summary.TotalParsed),
		ToAdd:       int64(summary.ToAdd),
		ToSkip:      int64(summary.ToSkip),
		Warnings:    nonNilSlice(summary.Warnings),
		Items:       items,
	}, nil
}

func (m *Manager) ApplyBindImport(ctx context.Context, zoneID, content string, overwrite *bool) (dnsluxo.BindImportResult, error) {
	z, err := m.store.GetZone(ctx, zoneID)
	if err != nil {
		return dnsluxo.BindImportResult{}, err
	}
	var existing []state.DNSRecordEntity
	if overwrite == nil || !*overwrite {
		existing, _ = m.store.ListAllZoneRecords(ctx, z.ID)
	}
	summary, err := dnszone.PreviewBindImport(zoneEntityToConfig(*z), content, toLogicalRecords(existing))
	if err != nil {
		return dnsluxo.BindImportResult{}, err
	}

	var imported []state.DNSRecordEntity
	for _, e := range summary.Entries {
		if e.Status != "add" {
			continue
		}
		imported = append(imported, state.DNSRecordEntity{
			ZoneID:     z.ID,
			Name:       e.Record.Name,
			RecordType: e.Record.Type,
			Content:    e.Record.Content,
			TTL:        e.Record.TTL,
			Priority:   e.Record.Priority,
			DataJSON:   e.Record.DataJSON,
		})
	}

	if overwrite != nil && *overwrite {
		if err := m.store.ReplaceZoneRecords(ctx, z.ID, imported); err != nil {
			return dnsluxo.BindImportResult{}, err
		}
	} else {
		for i := range imported {
			if err := m.store.SaveRecord(ctx, &imported[i]); err != nil {
				return dnsluxo.BindImportResult{}, err
			}
		}
	}

	rep, err := m.PublishZone(ctx, z.ID, fmt.Sprintf("Imported %d BIND records", len(imported)), false)
	if err != nil {
		return dnsluxo.BindImportResult{}, err
	}
	return dnsluxo.BindImportResult{
		Imported:   int64(len(imported)),
		Skipped:    int64(summary.ToSkip),
		Serial:     rep.Serial,
		SyncStatus: rep.SyncStatus,
	}, nil
}

func (m *Manager) ExportBindZone(ctx context.Context, zoneID string) (string, error) {
	z, err := m.store.GetZone(ctx, zoneID)
	if err != nil {
		return "", err
	}
	recs, err := m.store.ListAllZoneRecords(ctx, z.ID)
	if err != nil {
		return "", err
	}
	zCfg := zoneEntityToConfig(*z)
	dnssecCfg, _ := m.loadDNSSECConfig(ctx, *z)
	compiled, err := dnszone.CompileZone(zCfg, toLogicalRecords(recs), dnssecCfg)
	if err != nil {
		return "", err
	}
	comments := make(map[string]string, len(recs))
	for _, r := range recs {
		if r.Comment != "" {
			key := strings.ToLower(dnszone.NormalizeFQDN(r.Name, z.Name)) + "|" + strconv.Itoa(int(dns.StringToType[r.RecordType]))
			comments[key] = r.Comment
		}
	}
	return dnszone.RenderZonefile(zCfg, compiled, comments), nil
}

func (m *Manager) LookupRecord(ctx context.Context, zoneID, fqdn, recordType string, nodeID *string) ([]dnsluxo.LookupResult, error) {
	z, err := m.store.GetZone(ctx, zoneID)
	if err != nil {
		return nil, err
	}
	fullFQDN := dnszone.NormalizeFQDN(fqdn, z.Name)
	nodes, _ := m.store.ListNodes(ctx)

	type target struct {
		id, name, addr string
	}
	var targets []target
	for _, n := range nodes {
		if nodeID != nil && *nodeID != "" && n.ID != *nodeID {
			continue
		}
		if strings.TrimSpace(n.DNSAddr) != "" {
			targets = append(targets, target{id: n.ID, name: n.Name, addr: n.DNSAddr})
		}
	}
	if len(targets) == 0 && m.sync.PrimaryListenAddr() != "" {
		targets = append(targets, target{id: "hidden-primary", name: "Built-in Hidden Primary", addr: m.sync.PrimaryListenAddr()})
	}

	out := make([]dnsluxo.LookupResult, 0, len(targets))
	for _, tg := range targets {
		res := dnszone.Lookup(ctx, tg.addr, fullFQDN, recordType)
		ans := make([]dnsluxo.LookupAnswer, 0, len(res.Answers))
		for _, a := range res.Answers {
			ans = append(ans, dnsluxo.LookupAnswer{
				Name:       a.Name,
				RecordType: a.Type,
				Ttl:        int64(a.TTL),
				Value:      a.Value,
			})
		}
		out = append(out, dnsluxo.LookupResult{
			NodeId:        tg.id,
			NodeName:      tg.name,
			ServerAddr:    res.ServerAddr,
			Rcode:         res.Rcode,
			Authoritative: res.Authoritative,
			RttMs:         res.RTTMs,
			Answers:       ans,
			Matched:       res.Error == "" && res.Rcode == "NOERROR" && len(ans) > 0,
			Error:         res.Error,
		})
	}
	return out, nil
}

// --- DNSSEC ---

func (m *Manager) GetDNSSEC(ctx context.Context, zoneID string) (dnsluxo.DnssecStatus, error) {
	z, err := m.store.GetZone(ctx, zoneID)
	if err != nil {
		return dnsluxo.DnssecStatus{}, err
	}
	st := dnsluxo.DnssecStatus{
		ZoneId:  z.ID,
		Enabled: z.DNSSECEnabled,
		Status:  "disabled",
	}
	if !z.DNSSECEnabled {
		return st, nil
	}
	keys, err := m.store.ListDNSSECKeys(ctx, z.ID)
	if err != nil {
		return st, err
	}
	st.Status = "active"
	st.Algorithm = "ECDSAP256SHA256"
	st.AlgorithmCode = int64(dns.ECDSAP256SHA256)
	st.DigestType = int64(dns.SHA256)
	st.DigestAlgorithm = "SHA-256"
	st.SignatureValidUntil = time.Now().UTC().Add(30 * 24 * time.Hour).Format(time.RFC3339)
	for _, k := range keys {
		if !k.Active {
			continue
		}
		if k.Role == "KSK" {
			st.KeyTag = int64(k.KeyTag)
			st.Digest = k.Digest
			st.DsRecord = k.DSRecord
			st.PublicKey = k.PublicKey
			st.KskCreatedAt = k.CreatedAt.Format(time.RFC3339)
		} else if k.Role == "ZSK" {
			st.ZskCreatedAt = k.CreatedAt.Format(time.RFC3339)
		}
	}
	return st, nil
}

func (m *Manager) EnableDNSSEC(ctx context.Context, zoneID string) (dnsluxo.DnssecStatus, error) {
	z, err := m.store.GetZone(ctx, zoneID)
	if err != nil {
		return dnsluxo.DnssecStatus{}, err
	}
	keys, _ := m.store.ListDNSSECKeys(ctx, z.ID)
	hasKSK, hasZSK := false, false
	for _, k := range keys {
		if k.Active && k.Role == "KSK" {
			hasKSK = true
		}
		if k.Active && k.Role == "ZSK" {
			hasZSK = true
		}
	}
	if !hasKSK {
		if err := m.createAndStoreDNSSECKey(ctx, z.ID, z.Name, "KSK"); err != nil {
			return dnsluxo.DnssecStatus{}, err
		}
	}
	if !hasZSK {
		if err := m.createAndStoreDNSSECKey(ctx, z.ID, z.Name, "ZSK"); err != nil {
			return dnsluxo.DnssecStatus{}, err
		}
	}
	z.DNSSECEnabled = true
	if err := m.store.SaveZone(ctx, z); err != nil {
		return dnsluxo.DnssecStatus{}, err
	}
	_, _ = m.PublishZone(ctx, z.ID, "Enabled DNSSEC signing", true)
	m.emitAudit(ctx, z.ID, "dnssec.enabled", "zone", z.ID, "Enabled DNSSEC for "+z.Name, nil)
	return m.GetDNSSEC(ctx, z.ID)
}

func (m *Manager) DisableDNSSEC(ctx context.Context, zoneID string) (dnsluxo.DnssecStatus, error) {
	z, err := m.store.GetZone(ctx, zoneID)
	if err != nil {
		return dnsluxo.DnssecStatus{}, err
	}
	z.DNSSECEnabled = false
	if err := m.store.SaveZone(ctx, z); err != nil {
		return dnsluxo.DnssecStatus{}, err
	}
	_ = m.store.DeleteZoneDNSSECKeys(ctx, z.ID)
	_, _ = m.PublishZone(ctx, z.ID, "Disabled DNSSEC signing", true)
	m.emitAudit(ctx, z.ID, "dnssec.disabled", "zone", z.ID, "Disabled DNSSEC for "+z.Name, nil)
	return m.GetDNSSEC(ctx, z.ID)
}

func (m *Manager) RolloverDNSSEC(ctx context.Context, zoneID string) (dnsluxo.DnssecStatus, error) {
	z, err := m.store.GetZone(ctx, zoneID)
	if err != nil {
		return dnsluxo.DnssecStatus{}, err
	}
	keys, _ := m.store.ListDNSSECKeys(ctx, z.ID)
	for _, k := range keys {
		if k.Role == "ZSK" && k.Active {
			k.Active = false
			_ = m.store.SaveDNSSECKey(ctx, &k)
		}
	}
	if err := m.createAndStoreDNSSECKey(ctx, z.ID, z.Name, "ZSK"); err != nil {
		return dnsluxo.DnssecStatus{}, err
	}
	_, _ = m.PublishZone(ctx, z.ID, "Rotated DNSSEC ZSK", true)
	m.emitAudit(ctx, z.ID, "dnssec.rotated", "zone", z.ID, "Rotated ZSK for "+z.Name, nil)
	return m.GetDNSSEC(ctx, z.ID)
}

func (m *Manager) createAndStoreDNSSECKey(ctx context.Context, zoneID, zoneName, role string) error {
	mat, err := dnszone.GenerateDNSSECKey(zoneName, role)
	if err != nil {
		return err
	}
	sealed, err := m.sealer.Seal(mat.PrivateKeyPEM, []byte("dnssec:"+zoneID+":"+role))
	if err != nil {
		return err
	}
	return m.store.SaveDNSSECKey(ctx, &state.DNSSECKeyEntity{
		ZoneID:           zoneID,
		Role:             mat.Role,
		Algorithm:        mat.Algorithm,
		Flags:            mat.Flags,
		KeyTag:           mat.KeyTag,
		PublicKey:        mat.PublicKey,
		DNSKEYRR:         mat.DNSKEYRR,
		PrivateKeySealed: sealed,
		DSRecord:         mat.DSRecord,
		Digest:           mat.Digest,
		DigestType:       mat.DigestType,
		Active:           true,
	})
}

// --- Revisions, Rollback, Audit, Analytics ---

func (m *Manager) ListRevisions(ctx context.Context, zoneID string, limit *int64) ([]dnsluxo.ZoneRevision, error) {
	lim := 50
	if limit != nil && *limit > 0 {
		lim = int(*limit)
	}
	revs, err := m.store.ListRevisions(ctx, zoneID, lim)
	if err != nil {
		return nil, err
	}
	out := make([]dnsluxo.ZoneRevision, 0, len(revs))
	for _, r := range revs {
		out = append(out, dnsluxo.ZoneRevision{
			Id:           r.ID,
			ZoneId:       r.ZoneID,
			OldSerial:    int64(r.OldSerial),
			NewSerial:    int64(r.NewSerial),
			Summary:      r.Summary,
			Actor:        r.Actor,
			AddedLines:   nonNilSlice(r.AddedRRs),
			DeletedLines: nonNilSlice(r.DeletedRRs),
			CreatedAt:    r.CreatedAt.Format(time.RFC3339),
		})
	}
	return out, nil
}

func (m *Manager) RollbackRevision(ctx context.Context, zoneID, revisionID string) (dnsluxo.ZoneDetail, error) {
	rev, err := m.store.GetRevision(ctx, revisionID)
	if err != nil {
		return dnsluxo.ZoneDetail{}, err
	}
	if rev.ZoneID != zoneID {
		return dnsluxo.ZoneDetail{}, errors.New("revision does not belong to zone")
	}
	var snapshot []state.DNSRecordEntity
	if err := json.Unmarshal([]byte(rev.RecordsJSON), &snapshot); err != nil {
		return dnsluxo.ZoneDetail{}, fmt.Errorf("decode revision snapshot: %w", err)
	}
	if err := m.store.ReplaceZoneRecords(ctx, zoneID, snapshot); err != nil {
		return dnsluxo.ZoneDetail{}, err
	}
	_, err = m.PublishZone(ctx, zoneID, fmt.Sprintf("Rolled back to serial %d", rev.NewSerial), false)
	if err != nil {
		return dnsluxo.ZoneDetail{}, err
	}
	return m.GetZone(ctx, zoneID)
}

func (m *Manager) ListAuditLogs(ctx context.Context, zoneID *string, limit *int64) ([]dnsluxo.AuditLogEntry, error) {
	lim := 100
	if limit != nil && *limit > 0 {
		lim = int(*limit)
	}
	rows, err := m.store.ListAuditLogs(ctx, derefStr(zoneID), lim)
	if err != nil {
		return nil, err
	}
	out := make([]dnsluxo.AuditLogEntry, 0, len(rows))
	for _, a := range rows {
		out = append(out, dnsluxo.AuditLogEntry{
			Id:           a.ID,
			Action:       a.Action,
			ResourceType: a.ResourceType,
			ResourceId:   a.ResourceID,
			Actor:        a.Actor,
			Summary:      a.Summary,
			DetailJson:   a.DetailJSON,
			CreatedAt:    a.CreatedAt.Format(time.RFC3339),
		})
	}
	return out, nil
}

func (m *Manager) GetAnalytics(ctx context.Context, zoneID *string, rangeStr *string) (dnsluxo.AnalyticsReport, error) {
	zoneName := ""
	if zID := strings.TrimSpace(derefStr(zoneID)); zID != "" {
		if z, err := m.store.GetZone(ctx, zID); err == nil {
			zoneName = z.Name
		}
	}
	rng := strings.TrimSpace(derefStr(rangeStr))
	if rng == "" {
		rng = "24h"
	}
	dur := 24 * time.Hour
	switch rng {
	case "1h":
		dur = time.Hour
	case "6h":
		dur = 6 * time.Hour
	case "7d":
		dur = 7 * 24 * time.Hour
	}

	// Trigger an on-demand fresh scrape from healthy nodes so analytics reflects immediate traffic!
	m.pollNodesAndAnalytics(ctx)

	samples, err := m.store.ListAnalyticsSamples(ctx, zoneName, time.Now().UTC().Add(-dur))
	if err != nil {
		return dnsluxo.AnalyticsReport{}, err
	}

	rep := dnsluxo.AnalyticsReport{
		ZoneName:   zoneName,
		RangeLabel: rng,
		Series:     make([]dnsluxo.AnalyticsPoint, 0, len(samples)),
		Qtypes:     []dnsluxo.AnalyticsBucket{},
		Rcodes:     []dnsluxo.AnalyticsBucket{},
	}
	qtTotals := make(map[string]int64)
	rcTotals := make(map[string]int64)
	var totalNX, totalSF int64
	var qpsSum float64

	for _, s := range samples {
		rep.TotalQueries += s.Queries
		rep.UdpQueries += s.UDP
		rep.TcpQueries += s.TCP
		rep.TlsQueries += s.TLS
		rep.Ipv4Queries += s.IPv4
		rep.Ipv6Queries += s.IPv6
		totalNX += s.NXDOMAIN
		totalSF += s.SERVFAIL
		qpsSum += s.QPS
		rep.Series = append(rep.Series, dnsluxo.AnalyticsPoint{
			Timestamp: s.Timestamp.Format(time.RFC3339),
			Queries:   s.Queries,
			Qps:       s.QPS,
			Nxdomain:  s.NXDOMAIN,
			Servfail:  s.SERVFAIL,
			Udp:       s.UDP,
			Tcp:       s.TCP,
			Tls:       s.TLS,
		})
		var qm map[string]int64
		if json.Unmarshal([]byte(s.QTypesJSON), &qm) == nil {
			for k, v := range qm {
				qtTotals[k] += v
			}
		}
		var rm map[string]int64
		if json.Unmarshal([]byte(s.RCodesJSON), &rm) == nil {
			for k, v := range rm {
				rcTotals[k] += v
			}
		}
	}
	if len(samples) > 0 {
		rep.AvgQps = qpsSum / float64(len(samples))
	}
	if rep.TotalQueries > 0 {
		rep.NxdomainRate = float64(totalNX) * 100.0 / float64(rep.TotalQueries)
		rep.ServfailRate = float64(totalSF) * 100.0 / float64(rep.TotalQueries)
	}
	rep.Qtypes = sortedBuckets(qtTotals)
	rep.Rcodes = sortedBuckets(rcTotals)
	return rep, nil
}

func (m *Manager) ListQueryLogs(_ context.Context, zoneName *string, limit *int64) (dnsluxo.QueryLogReport, error) {
	if m.dnstapCol == nil {
		return dnsluxo.QueryLogReport{
			Enabled:    false,
			Entries:    []dnsluxo.QueryLogEntry{},
			TopDomains: []dnsluxo.AnalyticsBucket{},
			TopClients: []dnsluxo.AnalyticsBucket{},
		}, nil
	}
	lim := 50
	if limit != nil && *limit > 0 {
		lim = int(*limit)
	}
	recent, topDom, topCli, total := m.dnstapCol.Snapshot(derefStr(zoneName), lim)
	entries := make([]dnsluxo.QueryLogEntry, 0, len(recent))
	for _, ev := range recent {
		entries = append(entries, dnsluxo.QueryLogEntry{
			Timestamp:     ev.Timestamp.Format(time.RFC3339),
			Identity:      ev.Identity,
			MessageType:   ev.MessageType,
			Protocol:      ev.Protocol,
			ClientIp:      ev.ClientIP,
			Qname:         ev.QName,
			Qtype:         ev.QType,
			Rcode:         ev.RCode,
			ResponseBytes: int64(ev.ResponseBytes),
		})
	}
	td := make([]dnsluxo.AnalyticsBucket, 0, len(topDom))
	for _, b := range topDom {
		td = append(td, dnsluxo.AnalyticsBucket{Label: b.Label, Count: b.Count})
	}
	tc := make([]dnsluxo.AnalyticsBucket, 0, len(topCli))
	for _, b := range topCli {
		tc = append(tc, dnsluxo.AnalyticsBucket{Label: b.Label, Count: b.Count})
	}
	return dnsluxo.QueryLogReport{
		Enabled:       true,
		ListenAddr:    m.dnstapCol.Addr(),
		TotalBuffered: int64(total),
		Entries:       entries,
		TopDomains:    td,
		TopClients:    tc,
	}, nil
}

// --- Mappers ---

func (m *Manager) buildZoneDetail(ctx context.Context, z state.ZoneEntity) dnsluxo.ZoneDetail {
	recs, _ := m.store.ListAllZoneRecords(ctx, z.ID)
	var proxied int64
	for _, r := range recs {
		if r.Proxied {
			proxied++
		}
	}
	var nodeStatuses []dnsluxo.ZoneNodeSync
	if z.NodeStatusesJSON != "" {
		_ = json.Unmarshal([]byte(z.NodeStatusesJSON), &nodeStatuses)
	}
	return dnsluxo.ZoneDetail{
		Id:               z.ID,
		Name:             z.Name,
		Pattern:          z.Pattern,
		Paused:           z.Paused,
		Serial:           int64(z.Serial),
		PrimaryNs:        z.PrimaryNS,
		AdminEmail:       z.AdminEmail,
		SoaRefresh:       int64(z.SOARefresh),
		SoaRetry:         int64(z.SOARetry),
		SoaExpire:        int64(z.SOAExpire),
		SoaMinimum:       int64(z.SOAMinimum),
		DefaultTtl:       int64(z.DefaultTTL),
		FlattenMode:      z.FlattenMode,
		ProxyIpv4Pool:    nonNilSlice(z.ProxyIPv4Pool),
		ProxyIpv6Pool:    nonNilSlice(z.ProxyIPv6Pool),
		ProxyCnameTarget: z.ProxyCNAMETarget,
		CatalogEnabled:   z.CatalogEnabled,
		CatalogGroup:     z.CatalogGroup,
		DnssecEnabled:    z.DNSSECEnabled,
		Nameservers:      nonNilSlice(z.Nameservers),
		RecordCount:      int64(len(recs)),
		ProxiedCount:     proxied,
		SyncStatus:       z.SyncStatus,
		NodeStatuses:     nonNilZoneNodeSync(nodeStatuses),
		UpdatedAt:        z.UpdatedAt.Format(time.RFC3339),
	}
}

func nodeEntityToLuxo(n state.NodeEntity) dnsluxo.NodeInfo {
	checked := ""
	if !n.LastCheckedAt.IsZero() {
		checked = n.LastCheckedAt.Format(time.RFC3339)
	}
	return dnsluxo.NodeInfo{
		Id:               n.ID,
		Name:             n.Name,
		Transport:        n.Transport,
		ControlAddr:      n.ControlAddr,
		DnsAddr:          n.DNSAddr,
		MetricsUrl:       n.MetricsURL,
		SyncMode:         n.SyncMode,
		DefaultPattern:   n.DefaultPattern,
		TsigKeyName:      n.TSIGKeyName,
		TsigAlgorithm:    n.TSIGAlgorithm,
		ZonesDir:         n.ZonesDir,
		ZonefileTemplate: n.ZonefileTemplate,
		HasClientCert:    n.ClientCertPEM != "" && n.ClientKeySealed != "",
		Healthy:          n.Healthy,
		NsdVersion:       n.NSDVersion,
		Verbosity:        int64(n.Verbosity),
		Ratelimit:        int64(n.Ratelimit),
		ZoneCount:        int64(n.ZoneCount),
		LastError:        n.LastError,
		LastCheckedAt:    checked,
		UpdatedAt:        n.UpdatedAt.Format(time.RFC3339),
	}
}

func recordEntityToLuxo(z dnszone.ZoneConfig, r state.DNSRecordEntity) dnsluxo.DnsRecord {
	var prio *int64
	if r.Priority != nil {
		p := int64(*r.Priority)
		prio = &p
	}
	effective := r.Content
	if r.Proxied && dnszone.IsProxiable(r.RecordType) && !z.Paused {
		var pool []string
		pool = append(pool, z.ProxyIPv4Pool...)
		pool = append(pool, z.ProxyIPv6Pool...)
		if len(pool) > 0 {
			effective = "Proxied → " + strings.Join(pool, ", ")
		} else if z.ProxyCNAMETarget != "" {
			effective = "Proxied → " + z.ProxyCNAMETarget
		}
	} else if r.RecordType == "CNAME" && len(r.FlattenedIPs) > 0 {
		effective = "Flattened → " + strings.Join(r.FlattenedIPs, ", ")
	}
	return dnsluxo.DnsRecord{
		Id:              r.ID,
		ZoneId:          r.ZoneID,
		Name:            r.Name,
		Fqdn:            strings.TrimSuffix(dnszone.NormalizeFQDN(r.Name, z.Name), "."),
		RecordType:      r.RecordType,
		Content:         r.Content,
		Ttl:             int64(r.TTL),
		Proxied:         r.Proxied,
		Proxiable:       dnszone.IsProxiable(r.RecordType),
		Priority:        prio,
		DataJson:        r.DataJSON,
		Comment:         r.Comment,
		Tags:            nonNilSlice(r.Tags),
		Disabled:        r.Disabled,
		FlattenedIps:    nonNilSlice(r.FlattenedIPs),
		EffectiveTarget: effective,
		UpdatedAt:       r.UpdatedAt.Format(time.RFC3339),
	}
}

func splitNodesByMode(nodes []syncer.NodeEndpoint, defaultMode string) (primaryNodes, zfNodes []syncer.NodeEndpoint) {
	for _, n := range nodes {
		mode := strings.ToLower(strings.TrimSpace(n.SyncMode))
		if mode == "" {
			mode = defaultMode
		}
		if mode == "zonefile" {
			zfNodes = append(zfNodes, n)
		} else {
			primaryNodes = append(primaryNodes, n)
		}
	}
	return
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func nonNilSlice(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func nonNilZoneNodeSync(s []dnsluxo.ZoneNodeSync) []dnsluxo.ZoneNodeSync {
	if s == nil {
		return []dnsluxo.ZoneNodeSync{}
	}
	return s
}

func cleanTags(tags []string) []string {
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		t = strings.TrimSpace(t)
		if t != "" && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

func sortedBuckets(m map[string]int64) []dnsluxo.AnalyticsBucket {
	out := make([]dnsluxo.AnalyticsBucket, 0, len(m))
	for k, v := range m {
		if v > 0 {
			out = append(out, dnsluxo.AnalyticsBucket{Label: k, Count: v})
		}
	}
	slices.SortFunc(out, func(a, b dnsluxo.AnalyticsBucket) int {
		if a.Count != b.Count {
			if a.Count > b.Count {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Label, b.Label)
	})
	return out
}
