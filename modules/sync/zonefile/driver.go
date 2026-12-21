package zonefile

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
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

// Driver implements syncer.Driver by atomically writing pre-validated BIND zonefiles
// (with strict mtime bump to avoid NSD dbaccess.c:276 same-mtime skip) and triggering
// NSDCT1 addzone/reload/notify.
type Driver struct {
	ZonesDir         string `json:"zones_dir,omitempty"`
	ZonefileTemplate string `json:"zonefile_template,omitempty"`

	mu         sync.Mutex
	lastMtimes map[string]time.Time
}

func (*Driver) ModuleInfo() dnskernel.ModuleInfo {
	return dnskernel.ModuleInfo{ID: "sync.zonefile", New: func() dnskernel.Module { return new(Driver) }}
}

func (d *Driver) Name() string              { return "zonefile" }
func (d *Driver) PrimaryListenAddr() string { return "" }
func (d *Driver) CatalogZoneName() string   { return "" }
func (d *Driver) Start(context.Context) error { return nil }
func (d *Driver) Stop(context.Context) error  { return nil }

func (d *Driver) Provision(ctx dnskernel.Context) error {
	r := ctx.Replacer()
	d.ZonesDir = strings.TrimSpace(r.ReplaceAll(d.ZonesDir))
	d.ZonefileTemplate = strings.TrimSpace(r.ReplaceAll(d.ZonefileTemplate))
	if d.ZonefileTemplate == "" {
		d.ZonefileTemplate = "%s.zone"
	}
	d.lastMtimes = make(map[string]time.Time)
	return nil
}

// ExpandZonefileTemplate mirrors NSD options.c:config_make_zonefile (%s, %1-%3, %z/%y/%x).
func ExpandZonefileTemplate(zonesDir, tpl, zoneName string) string {
	z := dnszone.NormalizeZoneName(zoneName)
	if tpl == "" {
		tpl = "%s.zone"
	}
	charAt := func(i int) string {
		if i < len(z) {
			return string(z[i])
		}
		return "."
	}
	labels := strings.Split(z, ".")
	endLabel := func(pos int) string {
		idx := len(labels) - pos
		if idx >= 0 && idx < len(labels) {
			return labels[idx]
		}
		return "."
	}
	out := tpl
	out = strings.ReplaceAll(out, "%1", charAt(0))
	out = strings.ReplaceAll(out, "%2", charAt(1))
	out = strings.ReplaceAll(out, "%3", charAt(2))
	out = strings.ReplaceAll(out, "%z", endLabel(1))
	out = strings.ReplaceAll(out, "%y", endLabel(2))
	out = strings.ReplaceAll(out, "%x", endLabel(3))
	out = strings.ReplaceAll(out, "%s", strings.ReplaceAll(z, "/", "_"))
	if filepath.IsAbs(out) || zonesDir == "" {
		return out
	}
	return filepath.Join(zonesDir, out)
}

func (d *Driver) WriteZonefileAtomic(zonesDir, tpl string, pub syncer.PublishedZone) (string, error) {
	text := dnszone.RenderZonefile(pub.Zone, pub.CompiledRRs, pub.Comments)

	// CRITICAL SAFETY CHECK: Pre-parse rendered zonefile with miekg/dns so we NEVER feed
	// NSD a broken file (dbaccess.c:322 wipes the zone from memory on any parse error!).
	zp := dns.NewZoneParser(strings.NewReader(text), dns.Fqdn(pub.Zone.Name), pub.Zone.Name+".zone")
	rrCount := 0
	for _, ok := zp.Next(); ok; _, ok = zp.Next() {
		rrCount++
	}
	if err := zp.Err(); err != nil {
		return "", fmt.Errorf("zonefile pre-validation failed: %w", err)
	}
	if rrCount == 0 {
		return "", fmt.Errorf("zonefile pre-validation failed: empty zone")
	}

	target := ExpandZonefileTemplate(zonesDir, tpl, pub.Zone.Name)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".nsd-zone-*.tmp")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.WriteString(text); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Chmod(tmpPath, 0o644); err != nil {
		return "", err
	}

	// Ensure mtime strictly advances beyond any prior mtime (avoid dbaccess.c:276 same-mtime skip).
	d.mu.Lock()
	if d.lastMtimes == nil {
		d.lastMtimes = make(map[string]time.Time)
	}
	mtime := time.Now()
	if info, err := os.Stat(target); err == nil && !mtime.After(info.ModTime()) {
		mtime = info.ModTime().Add(time.Second)
	}
	if prev, ok := d.lastMtimes[target]; ok && !mtime.After(prev) {
		mtime = prev.Add(time.Second)
	}
	d.lastMtimes[target] = mtime
	d.mu.Unlock()

	_ = os.Chtimes(tmpPath, mtime, mtime)
	if err := os.Rename(tmpPath, target); err != nil {
		return "", err
	}
	cleanupTmp = false
	return target, nil
}

func (d *Driver) PublishZone(ctx context.Context, pub syncer.PublishedZone, nodes []syncer.NodeEndpoint, _ bool) []syncer.NodeSyncOutcome {
	outcomes := make([]syncer.NodeSyncOutcome, len(nodes))
	for i, node := range nodes {
		out := syncer.NodeSyncOutcome{NodeID: node.ID, NodeName: node.Name}
		zonesDir := strings.TrimSpace(node.ZonesDir)
		if zonesDir == "" {
			zonesDir = d.ZonesDir
		}
		tpl := strings.TrimSpace(node.ZonefileTemplate)
		if tpl == "" {
			tpl = d.ZonefileTemplate
		}
		if zonesDir == "" {
			out.State = "error"
			out.Error = "zones_dir is not configured for zonefile sync mode"
			outcomes[i] = out
			continue
		}
		if _, err := d.WriteZonefileAtomic(zonesDir, tpl, pub); err != nil {
			out.State = "error"
			out.Error = err.Error()
			outcomes[i] = out
			continue
		}
		client, err := nsdctl.NewClient(nsdctl.Config{
			Transport:     nsdctl.Transport(node.Transport),
			Addr:          node.ControlAddr,
			ServerCertPEM: node.ServerCertPEM,
			ClientCertPEM: node.ClientCertPEM,
			ClientKeyPEM:  node.ClientKeyPEM,
		})
		if err != nil {
			out.State = "error"
			out.Error = err.Error()
			outcomes[i] = out
			continue
		}
		pattern := strings.TrimSpace(pub.Pattern)
		if pattern == "" {
			pattern = strings.TrimSpace(node.DefaultPattern)
		}
		if pattern == "" {
			pattern = "primary"
		}
		_ = client.AddZone(ctx, pub.Zone.Name, pattern)
		if err := client.Reload(ctx, pub.Zone.Name); err != nil {
			out.State = "error"
			out.Error = err.Error()
			outcomes[i] = out
			continue
		}
		_ = client.Notify(ctx, pub.Zone.Name)
		outcomes[i] = d.VerifyNodeZone(ctx, pub.Zone.Name, pub.NewSerial, node)
	}
	return outcomes
}

func (d *Driver) DeleteZone(ctx context.Context, zoneName string, nodes []syncer.NodeEndpoint) []syncer.NodeSyncOutcome {
	outcomes := make([]syncer.NodeSyncOutcome, len(nodes))
	for i, node := range nodes {
		out := syncer.NodeSyncOutcome{NodeID: node.ID, NodeName: node.Name}
		client, err := nsdctl.NewClient(nsdctl.Config{
			Transport:     nsdctl.Transport(node.Transport),
			Addr:          node.ControlAddr,
			ServerCertPEM: node.ServerCertPEM,
			ClientCertPEM: node.ClientCertPEM,
			ClientKeyPEM:  node.ClientKeyPEM,
		})
		if err == nil {
			if err := client.DelZone(ctx, zoneName); err != nil && !strings.Contains(strings.ToLower(err.Error()), "not present") {
				out.State = "error"
				out.Error = err.Error()
				outcomes[i] = out
				continue
			}
		}
		zonesDir := strings.TrimSpace(node.ZonesDir)
		if zonesDir == "" {
			zonesDir = d.ZonesDir
		}
		tpl := strings.TrimSpace(node.ZonefileTemplate)
		if tpl == "" {
			tpl = d.ZonefileTemplate
		}
		if zonesDir != "" {
			_ = os.Remove(ExpandZonefileTemplate(zonesDir, tpl, zoneName))
		}
		out.State = "deleted"
		out.Synced = true
		outcomes[i] = out
	}
	return outcomes
}

func (d *Driver) VerifyNodeZone(ctx context.Context, zoneName string, expectedSerial uint32, node syncer.NodeEndpoint) syncer.NodeSyncOutcome {
	out := syncer.NodeSyncOutcome{NodeID: node.ID, NodeName: node.Name, State: "primary"}
	if strings.TrimSpace(node.DNSAddr) != "" {
		res := dnszone.Lookup(ctx, node.DNSAddr, zoneName, "SOA")
		if res.Error == "" && len(res.Answers) > 0 {
			if rr, err := dns.NewRR(dns.Fqdn(zoneName) + " 60 IN SOA " + res.Answers[0].Value); err == nil {
				if soa, ok := rr.(*dns.SOA); ok {
					out.ServedSerial = soa.Serial
					out.Synced = expectedSerial == 0 || soa.Serial >= expectedSerial
					return out
				}
			}
		}
	}
	// If no DNS port configured, fall back to zonestatus existence check.
	client, err := nsdctl.NewClient(nsdctl.Config{
		Transport:     nsdctl.Transport(node.Transport),
		Addr:          node.ControlAddr,
		ServerCertPEM: node.ServerCertPEM,
		ClientCertPEM: node.ClientCertPEM,
		ClientKeyPEM:  node.ClientKeyPEM,
	})
	if err != nil {
		out.State = "error"
		out.Error = err.Error()
		return out
	}
	zs, err := client.ZoneStatus(ctx, zoneName)
	if err != nil {
		out.State = "error"
		out.Error = err.Error()
		return out
	}
	if len(zs) > 0 {
		out.State = zs[0].State
		out.Synced = true
	}
	return out
}

func (d *Driver) UpdateCatalog(context.Context, []dnszone.CatalogMember, []syncer.NodeEndpoint) error {
	return nil
}
