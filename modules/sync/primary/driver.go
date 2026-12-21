package primary

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
	"github.com/zmide/nsd-dns-panel/pkg/dnskernel"
	"github.com/zmide/nsd-dns-panel/pkg/dnszone"
	"github.com/zmide/nsd-dns-panel/pkg/nsdctl"
	"github.com/zmide/nsd-dns-panel/pkg/syncer"
)

func init() {
	dnskernel.RegisterModule(&Driver{})
}

type zoneDelta struct {
	oldSOA  *dns.SOA
	newSOA  *dns.SOA
	deleted []dns.RR
	added   []dns.RR
}

type servedZone struct {
	fqdn    string
	soa     *dns.SOA
	rrs     []dns.RR // full AXFR RRset (SOA first, remaining sorted)
	history []zoneDelta
}

// Driver implements syncer.Driver as a Go Hidden Primary serving SOA, AXFR,
// RFC 1995 IXFR, TSIG, RFC 9432 Catalog Zone v2, DNS NOTIFY, and NSDCT1 control.
type Driver struct {
	Listen              string `json:"listen,omitempty"`
	CatalogZone         string `json:"catalog_zone,omitempty"`
	CatalogGroupDefault string `json:"catalog_group_default,omitempty"`

	logger *slog.Logger

	mu          sync.RWMutex
	zones       map[string]*servedZone
	tsigSecrets map[string]string // fqdn key name -> base64 secret
	catSerial   uint32

	udpSrv   *dns.Server
	tcpSrv   *dns.Server
	udpPC    net.PacketConn
	tcpLn    net.Listener
	boundTCP string
}

func (*Driver) ModuleInfo() dnskernel.ModuleInfo {
	return dnskernel.ModuleInfo{ID: "sync.primary", New: func() dnskernel.Module { return new(Driver) }}
}

func (d *Driver) Name() string            { return "primary" }
func (d *Driver) CatalogZoneName() string { return dnszone.NormalizeZoneName(d.CatalogZone) }

func (d *Driver) PrimaryListenAddr() string {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.boundTCP != "" {
		return d.boundTCP
	}
	return d.Listen
}

func (d *Driver) Provision(ctx dnskernel.Context) error {
	d.logger = ctx.Logger()
	r := ctx.Replacer()
	d.Listen = strings.TrimSpace(r.ReplaceAll(d.Listen))
	d.CatalogZone = dnszone.NormalizeZoneName(r.ReplaceAll(d.CatalogZone))
	d.CatalogGroupDefault = strings.TrimSpace(r.ReplaceAll(d.CatalogGroupDefault))
	if d.Listen == "" {
		d.Listen = "127.0.0.1:5354"
	}
	if d.CatalogGroupDefault == "" {
		d.CatalogGroupDefault = "secondary"
	}
	d.zones = make(map[string]*servedZone)
	d.tsigSecrets = make(map[string]string)
	return nil
}

func (d *Driver) Start(_ context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.tcpSrv != nil {
		return nil
	}
	if d.zones == nil {
		d.zones = make(map[string]*servedZone)
	}
	if d.tsigSecrets == nil {
		d.tsigSecrets = make(map[string]string)
	}
	if d.Listen == "" {
		d.Listen = "127.0.0.1:5354"
	}

	tcpLn, err := net.Listen("tcp", d.Listen)
	if err != nil {
		return fmt.Errorf("sync.primary: listen tcp %s: %w", d.Listen, err)
	}
	boundAddr := tcpLn.Addr().String()
	udpPC, err := net.ListenPacket("udp", boundAddr)
	if err != nil {
		_ = tcpLn.Close()
		return fmt.Errorf("sync.primary: listen udp %s: %w", boundAddr, err)
	}

	d.tcpLn = tcpLn
	d.udpPC = udpPC
	d.boundTCP = boundAddr

	handler := dns.HandlerFunc(d.handleDNS)
	tcpReady := make(chan struct{})
	udpReady := make(chan struct{})
	tcpSrv := &dns.Server{
		Listener:          tcpLn,
		Handler:           handler,
		TsigProvider:      &tsigMapProvider{d: d},
		NotifyStartedFunc: func() { close(tcpReady) },
	}
	udpSrv := &dns.Server{
		PacketConn:        udpPC,
		Handler:           handler,
		TsigProvider:      &tsigMapProvider{d: d},
		NotifyStartedFunc: func() { close(udpReady) },
	}
	d.tcpSrv = tcpSrv
	d.udpSrv = udpSrv

	go func(s *dns.Server) { _ = s.ActivateAndServe() }(tcpSrv)
	go func(s *dns.Server) { _ = s.ActivateAndServe() }(udpSrv)
	<-tcpReady
	<-udpReady

	if d.logger != nil {
		d.logger.Info("hidden primary DNS server started", "addr", boundAddr, "catalog_zone", d.CatalogZone)
	}
	return nil
}

func (d *Driver) Stop(ctx context.Context) error {
	d.mu.Lock()
	tcpSrv, udpSrv := d.tcpSrv, d.udpSrv
	d.tcpSrv, d.udpSrv = nil, nil
	d.mu.Unlock()
	var errs []error
	if tcpSrv != nil {
		errs = append(errs, tcpSrv.ShutdownContext(ctx))
	}
	if udpSrv != nil {
		errs = append(errs, udpSrv.ShutdownContext(ctx))
	}
	return errors.Join(errs...)
}

func (d *Driver) Cleanup() error {
	return d.Stop(context.Background())
}

// RegisterTSIG updates the runtime TSIG key map used to authenticate AXFR/IXFR requests.
func (d *Driver) RegisterTSIG(keyName, secret string) {
	if strings.TrimSpace(keyName) == "" || strings.TrimSpace(secret) == "" {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.tsigSecrets == nil {
		d.tsigSecrets = make(map[string]string)
	}
	d.tsigSecrets[dns.Fqdn(strings.ToLower(strings.TrimSpace(keyName)))] = strings.TrimSpace(secret)
}

// SetZone loads a compiled zone snapshot into the Hidden Primary (computing IXFR history).
func (d *Driver) SetZone(pub syncer.PublishedZone) {
	fqdn := dns.Fqdn(dnszone.NormalizeZoneName(pub.Zone.Name))
	soa := dnszone.FindSOA(pub.CompiledRRs)
	if soa == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.zones == nil {
		d.zones = make(map[string]*servedZone)
	}
	prev := d.zones[fqdn]
	sz := &servedZone{
		fqdn: fqdn,
		soa:  soa,
		rrs:  append([]dns.RR(nil), pub.CompiledRRs...),
	}
	if prev != nil && prev.soa != nil && prev.soa.Serial < soa.Serial {
		del, add := pub.DeletedRRs, pub.AddedRRs
		if len(del) == 0 && len(add) == 0 {
			del, add = dnszone.ComputeDiff(prev.rrs, pub.CompiledRRs)
		}
		hist := append([]zoneDelta(nil), prev.history...)
		hist = append(hist, zoneDelta{
			oldSOA:  prev.soa,
			newSOA:  soa,
			deleted: del,
			added:   add,
		})
		if len(hist) > 20 {
			hist = hist[len(hist)-20:]
		}
		sz.history = hist
	}
	d.zones[fqdn] = sz
}

func (d *Driver) handleDNS(w dns.ResponseWriter, r *dns.Msg) {
	if len(r.Question) == 0 {
		m := new(dns.Msg)
		m.SetRcode(r, dns.RcodeFormatError)
		_ = w.WriteMsg(m)
		return
	}
	if r.IsTsig() != nil && w.TsigStatus() != nil {
		m := new(dns.Msg)
		m.SetRcode(r, dns.RcodeNotAuth)
		_ = w.WriteMsg(m)
		return
	}

	q := r.Question[0]
	zoneName := strings.ToLower(q.Name)

	switch q.Qtype {
	case dns.TypeAXFR:
		d.serveAXFR(w, r, zoneName)
	case dns.TypeIXFR:
		d.serveIXFR(w, r, zoneName)
	default:
		d.serveQuery(w, r, q)
	}
}

func (d *Driver) serveQuery(w dns.ResponseWriter, r *dns.Msg, q dns.Question) {
	m := new(dns.Msg)
	m.SetReply(r)
	m.Authoritative = true

	d.mu.RLock()
	sz := d.findZoneLocked(strings.ToLower(q.Name))
	var answers []dns.RR
	var soa *dns.SOA
	if sz != nil {
		soa = sz.soa
		for _, rr := range sz.rrs {
			if strings.EqualFold(rr.Header().Name, q.Name) &&
				(q.Qtype == dns.TypeANY || rr.Header().Rrtype == q.Qtype || rr.Header().Rrtype == dns.TypeCNAME) {
				answers = append(answers, rr)
			}
		}
	}
	d.mu.RUnlock()

	if sz == nil {
		m.SetRcode(r, dns.RcodeRefused)
	} else if len(answers) > 0 {
		m.Answer = answers
	} else if soa != nil {
		m.Ns = []dns.RR{soa}
	}
	d.attachTSIGReply(r, m)
	_ = w.WriteMsg(m)
}

func (d *Driver) findZoneLocked(qname string) *servedZone {
	cur := qname
	for {
		if sz, ok := d.zones[cur]; ok {
			return sz
		}
		idx := strings.IndexByte(cur, '.')
		if idx < 0 || idx == len(cur)-1 {
			return nil
		}
		cur = cur[idx+1:]
	}
}

func (d *Driver) serveAXFR(w dns.ResponseWriter, r *dns.Msg, zoneName string) {
	d.mu.RLock()
	sz := d.zones[zoneName]
	if sz == nil || sz.soa == nil {
		d.mu.RUnlock()
		m := new(dns.Msg)
		m.SetRcode(r, dns.RcodeRefused)
		_ = w.WriteMsg(m)
		return
	}
	// AXFR wire order: [SOA, non-SOA RRs..., SOA]
	rrs := make([]dns.RR, 0, len(sz.rrs)+1)
	rrs = append(rrs, sz.soa)
	for _, rr := range sz.rrs {
		if rr.Header().Rrtype == dns.TypeSOA {
			continue
		}
		rrs = append(rrs, rr)
	}
	rrs = append(rrs, sz.soa)
	d.mu.RUnlock()

	d.streamTransfer(w, r, rrs)
}

func (d *Driver) serveIXFR(w dns.ResponseWriter, r *dns.Msg, zoneName string) {
	var clientSerial uint32
	for _, ns := range r.Ns {
		if soa, ok := ns.(*dns.SOA); ok {
			clientSerial = soa.Serial
			break
		}
	}

	d.mu.RLock()
	sz := d.zones[zoneName]
	if sz == nil || sz.soa == nil {
		d.mu.RUnlock()
		m := new(dns.Msg)
		m.SetRcode(r, dns.RcodeRefused)
		_ = w.WriteMsg(m)
		return
	}
	if clientSerial == sz.soa.Serial {
		soa := sz.soa
		d.mu.RUnlock()
		m := new(dns.Msg)
		m.SetReply(r)
		m.Authoritative = true
		m.Answer = []dns.RR{soa}
		d.attachTSIGReply(r, m)
		_ = w.WriteMsg(m)
		return
	}

	// Attempt RFC 1995 incremental chain from clientSerial -> current serial.
	startIdx := -1
	for i, h := range sz.history {
		if h.oldSOA.Serial == clientSerial {
			startIdx = i
			break
		}
	}
	if startIdx >= 0 {
		rrs := make([]dns.RR, 0, 32)
		rrs = append(rrs, sz.soa)
		for _, h := range sz.history[startIdx:] {
			rrs = append(rrs, h.oldSOA)
			rrs = append(rrs, h.deleted...)
			rrs = append(rrs, h.newSOA)
			rrs = append(rrs, h.added...)
		}
		rrs = append(rrs, sz.soa)
		d.mu.RUnlock()
		d.streamTransfer(w, r, rrs)
		return
	}
	d.mu.RUnlock()

	// Fallback to AXFR when client serial predates retained IXFR history.
	d.serveAXFR(w, r, zoneName)
}

func (d *Driver) streamTransfer(w dns.ResponseWriter, r *dns.Msg, rrs []dns.RR) {
	ch := make(chan *dns.Envelope)
	tr := new(dns.Transfer)
	if tsig := r.IsTsig(); tsig != nil {
		d.mu.RLock()
		sec := d.tsigSecrets[strings.ToLower(tsig.Hdr.Name)]
		d.mu.RUnlock()
		if sec != "" {
			tr.TsigSecret = map[string]string{tsig.Hdr.Name: sec}
		}
	}
	go func() {
		const chunk = 64
		for i := 0; i < len(rrs); i += chunk {
			end := min(i+chunk, len(rrs))
			ch <- &dns.Envelope{RR: rrs[i:end]}
		}
		close(ch)
	}()
	_ = tr.Out(w, r, ch)
}

func (d *Driver) attachTSIGReply(r, m *dns.Msg) {
	if tsig := r.IsTsig(); tsig != nil {
		m.SetTsig(tsig.Hdr.Name, tsig.Algorithm, 300, time.Now().Unix())
	}
}

type tsigMapProvider struct {
	d *Driver
}

func (p *tsigMapProvider) Generate(msg []byte, t *dns.TSIG) ([]byte, error) {
	p.d.mu.RLock()
	sec := p.d.tsigSecrets[strings.ToLower(t.Hdr.Name)]
	p.d.mu.RUnlock()
	if sec == "" {
		return nil, dns.ErrSecret
	}
	rawSecret, err := base64.StdEncoding.DecodeString(sec)
	if err != nil {
		return nil, err
	}
	var h func() hash.Hash
	switch dns.CanonicalName(t.Algorithm) {
	case dns.HmacSHA1:
		h = sha1.New
	case dns.HmacSHA256:
		h = sha256.New
	case dns.HmacSHA384:
		h = sha512.New384
	case dns.HmacSHA512:
		h = sha512.New
	default:
		return nil, dns.ErrKeyAlg
	}
	mac := hmac.New(h, rawSecret)
	mac.Write(msg)
	return mac.Sum(nil), nil
}

func (p *tsigMapProvider) Verify(msg []byte, t *dns.TSIG) error {
	expected, err := p.Generate(msg, t)
	if err != nil {
		return err
	}
	got, err := hex.DecodeString(t.MAC)
	if err != nil || !hmac.Equal(got, expected) {
		return dns.ErrSig
	}
	return nil
}

// PublishZone updates the Hidden Primary snapshot, ensures the zone is registered on each NSD node,
// sends DNS NOTIFY + NSDCT1 transfer/force_transfer, and returns per-node sync status.
func (d *Driver) PublishZone(ctx context.Context, pub syncer.PublishedZone, nodes []syncer.NodeEndpoint, force bool) []syncer.NodeSyncOutcome {
	d.SetZone(pub)
	for _, n := range nodes {
		d.RegisterTSIG(n.TSIGKeyName, n.TSIGSecret)
	}

	outcomes := make([]syncer.NodeSyncOutcome, len(nodes))
	var wg sync.WaitGroup
	for i, node := range nodes {
		wg.Add(1)
		go func(idx int, ep syncer.NodeEndpoint) {
			defer wg.Done()
			outcomes[idx] = d.syncToNode(ctx, pub, ep, force)
		}(i, node)
	}
	wg.Wait()
	return outcomes
}

func (d *Driver) syncToNode(ctx context.Context, pub syncer.PublishedZone, node syncer.NodeEndpoint, force bool) syncer.NodeSyncOutcome {
	out := syncer.NodeSyncOutcome{NodeID: node.ID, NodeName: node.Name}
	client, err := newControlClient(node)
	if err != nil {
		out.State = "error"
		out.Error = err.Error()
		return out
	}

	pattern := strings.TrimSpace(pub.Pattern)
	if pattern == "" {
		pattern = strings.TrimSpace(node.DefaultPattern)
	}
	if pattern == "" {
		pattern = "secondary"
	}

	// Ensure zone exists on NSD (AddZone is idempotent if zone already exists).
	if err := client.AddZone(ctx, pub.Zone.Name, pattern); err != nil {
		// If zone already exists statically in nsd.conf or another pattern, continue to transfer.
		if !strings.Contains(strings.ToLower(err.Error()), "already exists") {
			out.State = "error"
			out.Error = err.Error()
			return out
		}
	}

	// Send DNS NOTIFY (best effort) if node DNSAddr is configured.
	if strings.TrimSpace(node.DNSAddr) != "" {
		_ = sendNotify(ctx, node, pub.Zone.Name)
	}

	// Trigger transfer via NSDCT1 (force_transfer for AXFR or transfer for IXFR).
	if force {
		if err := client.ForceTransfer(ctx, pub.Zone.Name); err != nil {
			out.State = "error"
			out.Error = err.Error()
			return out
		}
	} else {
		if err := client.Transfer(ctx, pub.Zone.Name); err != nil {
			// If NSD says zone is primary, try reload as graceful fallback.
			if strings.Contains(strings.ToLower(err.Error()), "not secondary") {
				_ = client.Reload(ctx, pub.Zone.Name)
			} else {
				out.State = "error"
				out.Error = err.Error()
				return out
			}
		}
	}

	// Poll briefly for NSD async xfrd completion.
	for attempt := 0; attempt < 6; attempt++ {
		st := d.VerifyNodeZone(ctx, pub.Zone.Name, pub.NewSerial, node)
		if st.Synced || st.Error != "" {
			return st
		}
		select {
		case <-ctx.Done():
			return st
		case <-time.After(150 * time.Millisecond):
		}
	}
	return d.VerifyNodeZone(ctx, pub.Zone.Name, pub.NewSerial, node)
}

func (d *Driver) DeleteZone(ctx context.Context, zoneName string, nodes []syncer.NodeEndpoint) []syncer.NodeSyncOutcome {
	fqdn := dns.Fqdn(dnszone.NormalizeZoneName(zoneName))
	d.mu.Lock()
	delete(d.zones, fqdn)
	d.mu.Unlock()

	outcomes := make([]syncer.NodeSyncOutcome, len(nodes))
	for i, node := range nodes {
		out := syncer.NodeSyncOutcome{NodeID: node.ID, NodeName: node.Name}
		client, err := newControlClient(node)
		if err != nil {
			out.State = "error"
			out.Error = err.Error()
		} else if err := client.DelZone(ctx, zoneName); err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "not present") {
				out.State = "deleted"
				out.Synced = true
			} else {
				out.State = "error"
				out.Error = err.Error()
			}
		} else {
			out.State = "deleted"
			out.Synced = true
		}
		outcomes[i] = out
	}
	return outcomes
}

func (d *Driver) VerifyNodeZone(ctx context.Context, zoneName string, expectedSerial uint32, node syncer.NodeEndpoint) syncer.NodeSyncOutcome {
	out := syncer.NodeSyncOutcome{NodeID: node.ID, NodeName: node.Name}
	client, err := newControlClient(node)
	if err != nil {
		out.State = "error"
		out.Error = err.Error()
		return out
	}
	statuses, err := client.ZoneStatus(ctx, zoneName)
	if err != nil {
		out.State = "error"
		out.Error = err.Error()
		return out
	}
	if len(statuses) == 0 {
		out.State = "missing"
		return out
	}
	zs := statuses[0]
	out.State = zs.State
	out.ServedSerial = zs.ServedSerial
	out.CommitSerial = zs.CommitSerial
	if zs.Role == "primary" && zs.ServedSerial == 0 && strings.TrimSpace(node.DNSAddr) != "" {
		// NSD zonestatus does not report serial for primary zones (remote.c:1129); verify via live SOA query.
		res := dnszone.Lookup(ctx, node.DNSAddr, zoneName, "SOA")
		if res.Error == "" && len(res.Answers) > 0 {
			if rr, err := dns.NewRR(dns.Fqdn(zoneName) + " 60 IN SOA " + res.Answers[0].Value); err == nil {
				if soa, ok := rr.(*dns.SOA); ok {
					out.ServedSerial = soa.Serial
				}
			}
		}
	}
	out.Synced = (expectedSerial == 0) || (out.ServedSerial >= expectedSerial)
	return out
}

func (d *Driver) UpdateCatalog(ctx context.Context, members []dnszone.CatalogMember, nodes []syncer.NodeEndpoint) error {
	if d.CatalogZone == "" {
		return nil
	}
	d.mu.Lock()
	d.catSerial = dnszone.NextSerial(d.catSerial, time.Now().UTC())
	serial := d.catSerial
	d.mu.Unlock()

	rrs, err := dnszone.BuildCatalogZone(d.CatalogZone, serial, members)
	if err != nil {
		return err
	}
	d.SetZone(syncer.PublishedZone{
		Zone:        dnszone.ZoneConfig{Name: d.CatalogZone, Serial: serial},
		NewSerial:   serial,
		CompiledRRs: rrs,
	})
	for _, n := range nodes {
		if strings.TrimSpace(n.DNSAddr) != "" {
			_ = sendNotify(ctx, n, d.CatalogZone)
		}
		if client, err := newControlClient(n); err == nil {
			_ = client.Transfer(ctx, d.CatalogZone)
		}
	}
	return nil
}

func newControlClient(node syncer.NodeEndpoint) (*nsdctl.Client, error) {
	return nsdctl.NewClient(nsdctl.Config{
		Transport:     nsdctl.Transport(node.Transport),
		Addr:          node.ControlAddr,
		ServerCertPEM: node.ServerCertPEM,
		ClientCertPEM: node.ClientCertPEM,
		ClientKeyPEM:  node.ClientKeyPEM,
	})
}

func sendNotify(ctx context.Context, node syncer.NodeEndpoint, zoneName string) error {
	m := new(dns.Msg)
	m.SetNotify(dns.Fqdn(dnszone.NormalizeZoneName(zoneName)))
	c := &dns.Client{Net: "udp", Timeout: 3 * time.Second}
	if strings.TrimSpace(node.TSIGKeyName) != "" && strings.TrimSpace(node.TSIGSecret) != "" {
		alg := normalizeTSIGAlgorithm(node.TSIGAlgorithm)
		keyFQDN := dns.Fqdn(strings.ToLower(strings.TrimSpace(node.TSIGKeyName)))
		c.TsigSecret = map[string]string{keyFQDN: strings.TrimSpace(node.TSIGSecret)}
		m.SetTsig(keyFQDN, alg, 300, time.Now().Unix())
	}
	addr := strings.TrimSpace(node.DNSAddr)
	if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(strings.Trim(addr, "[]"), "53")
	}
	_, _, err := c.ExchangeContext(ctx, m, addr)
	return err
}

func normalizeTSIGAlgorithm(algo string) string {
	switch strings.ToLower(strings.TrimSpace(algo)) {
	case "", "sha256", "hmac-sha256", "hmac-sha256.":
		return dns.HmacSHA256
	case "sha512", "hmac-sha512", "hmac-sha512.":
		return dns.HmacSHA512
	case "sha384", "hmac-sha384", "hmac-sha384.":
		return dns.HmacSHA384
	case "sha1", "hmac-sha1", "hmac-sha1.":
		return dns.HmacSHA1
	default:
		return dns.Fqdn(strings.ToLower(strings.TrimSpace(algo)))
	}
}
