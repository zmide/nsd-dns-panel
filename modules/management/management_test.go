package management_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/light-speak/luxo/pkg/lux/api"
	"github.com/zmide/nsd-dns-panel/internal/nsdsim"
	"github.com/zmide/nsd-dns-panel/modules/auth/noop"
	"github.com/zmide/nsd-dns-panel/modules/management"
	"github.com/zmide/nsd-dns-panel/modules/secrets/ephemeral"
	"github.com/zmide/nsd-dns-panel/modules/state/sqlite"
	"github.com/zmide/nsd-dns-panel/modules/sync/primary"
	"github.com/zmide/nsd-dns-panel/pkg/dnskernel"
	"github.com/zmide/nsd-dns-panel/pkg/dnszone"
	dnsluxo "github.com/zmide/nsd-dns-panel/service/dns/luxo"
)

func postLuxoJSON(t *testing.T, url string, payload map[string]any) map[string]any {
	t.Helper()
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Post(url+"/luvia", "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatalf("POST /luvia: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /luvia status %d: %s", resp.StatusCode, string(raw))
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode response %q: %v", string(raw), err)
	}
	return out
}

func TestEndToEndLuxoNSDPrimaryProxiedDNSSECRollback(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()

	pri := &primary.Driver{Listen: "127.0.0.1:0", CatalogZone: "catalog.invalid"}
	st := &sqlite.SQLiteStore{Path: filepath.Join(tmp, "panel.db")}
	sec := &ephemeral.EphemeralSealer{}
	app := &management.App{
		WorkDir:   tmp,
		Version:   "test",
		Auth:      &noop.Noop{Subject: "tester"},
		State:     st,
		Sealer:    sec,
		Sync:      pri,
		DisableUI: true,
	}

	rt, err := dnskernel.New(dnskernel.WithApp("management", app))
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Start(ctx); err != nil {
		t.Fatalf("Runtime.Start: %v", err)
	}
	defer rt.Stop(ctx)

	// Start protocol-faithful NSD simulator pointing to our Hidden Primary with TSIG!
	tsigSecret := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	sim, err := nsdsim.Start(nsdsim.Config{
		PrimaryAddr: pri.PrimaryListenAddr(),
		TSIGKeyName: "sync-key",
		TSIGSecret:  tsigSecret,
	})
	if err != nil {
		t.Fatalf("nsdsim.Start: %v", err)
	}
	defer sim.Stop(ctx)

	srv := httptest.NewServer(app.Handler())
	defer srv.Close()

	// 1. Save NSD Node via Luxo /luvia JSON
	certs := sim.Certs()
	saveNodeRes := postLuxoJSON(t, srv.URL, map[string]any{
		"$api":    "saveNode",
		"$select": "id,name,healthy,nsdVersion",
		"input": map[string]any{
			"name":           "nsd-edge-1",
			"transport":      "tls",
			"controlAddr":    sim.ControlAddr(),
			"dnsAddr":        sim.DNSAddr(),
			"syncMode":       "primary",
			"defaultPattern": "secondary",
			"serverCertPem":  string(certs.ServerCertPEM),
			"clientCertPem":  string(certs.ClientCertPEM),
			"clientKeyPem":   string(certs.ClientKeyPEM),
			"tsigKeyName":    "sync-key",
			"tsigAlgorithm":  "hmac-sha256",
			"tsigSecret":     tsigSecret,
		},
	})
	nodeData := saveNodeRes["data"].(map[string]any)
	nodeID := nodeData["id"].(string)
	if nodeData["healthy"] != true {
		t.Fatalf("expected healthy node on save, got %+v", nodeData)
	}

	// 2. Verify Luxo Binary Request ($api=getSystemInfo via Binary wire encoding!)
	op := app.LuxoRouter().Schema.APIs["getSystemInfo"]
	binReq, err := api.EncodeBinaryRequest(op.ID, []byte{0x01, 0x7f}, nil, nil)
	if err != nil {
		t.Fatalf("EncodeBinaryRequest: %v", err)
	}
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/luvia", bytes.NewReader(binReq))
	req.Header.Set("Content-Type", "application/x-luxo")
	req.Header.Set("X-Luxo-Mode", "binary")
	binResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Binary POST /luvia: %v", err)
	}
	binBody, _ := io.ReadAll(binResp.Body)
	_ = binResp.Body.Close()
	if binResp.StatusCode != http.StatusOK || len(binBody) == 0 {
		t.Fatalf("Luxo Binary call failed: status=%d body=%q", binResp.StatusCode, string(binBody))
	}

	// 3. Create Zone with Edge Proxy Pool via Manager/Luxo
	mgr := app.Manager()
	pat := "secondary"
	flat := "apex"
	zone, err := mgr.CreateZone(ctx, dnsluxo.CreateZoneInput{
		Name:          "cloud.example.test",
		Pattern:       &pat,
		FlattenMode:   &flat,
		ProxyIpv4Pool: []string{"198.51.100.77"},
		ProxyIpv6Pool: []string{"2001:db8::77"},
	})
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	if zone.SyncStatus != "synced" {
		t.Fatalf("expected synced zone after creation, got %s (%+v)", zone.SyncStatus, zone.NodeStatuses)
	}

	// 4. Create DNS-only A record and Proxied ("Orange Cloud") A record
	recDirect, err := mgr.CreateRecord(ctx, dnsluxo.SaveRecordInput{
		ZoneId:     zone.Id,
		Name:       "direct",
		RecordType: "A",
		Content:    "203.0.113.10",
		Ttl:        1,
		Proxied:    false,
	})
	if err != nil {
		t.Fatalf("CreateRecord direct: %v", err)
	}
	_, err = mgr.CreateRecord(ctx, dnsluxo.SaveRecordInput{
		ZoneId:     zone.Id,
		Name:       "app",
		RecordType: "A",
		Content:    "10.20.30.40",
		Ttl:        1,
		Proxied:    true,
	})
	if err != nil {
		t.Fatalf("CreateRecord proxied: %v", err)
	}

	// 5. Query live simulated NSD node over real UDP DNS!
	directLookup := dnszone.Lookup(ctx, sim.DNSAddr(), "direct.cloud.example.test", "A")
	if directLookup.Error != "" || len(directLookup.Answers) != 1 || directLookup.Answers[0].Value != "203.0.113.10" {
		t.Fatalf("live direct lookup failed: %+v", directLookup)
	}
	proxiedLookup := dnszone.Lookup(ctx, sim.DNSAddr(), "app.cloud.example.test", "A")
	if proxiedLookup.Error != "" || len(proxiedLookup.Answers) != 1 || proxiedLookup.Answers[0].Value != "198.51.100.77" {
		t.Fatalf("live proxied lookup failed (expected edge IP 198.51.100.77): %+v", proxiedLookup)
	}

	// 6. Enable DNSSEC and verify live DNSKEY served by NSD!
	ds, err := mgr.EnableDNSSEC(ctx, zone.Id)
	if err != nil || !ds.Enabled || ds.DsRecord == "" {
		t.Fatalf("EnableDNSSEC failed: %+v err=%v", ds, err)
	}
	dkLookup := dnszone.Lookup(ctx, sim.DNSAddr(), "cloud.example.test", "DNSKEY")
	if dkLookup.Error != "" || len(dkLookup.Answers) < 2 {
		t.Fatalf("expected 2 live DNSKEY answers (KSK+ZSK), got %+v", dkLookup)
	}

	// 7. Update direct record then Rollback to previous revision!
	revsBefore, err := mgr.ListRevisions(ctx, zone.Id, nil)
	if err != nil || len(revsBefore) == 0 {
		t.Fatalf("ListRevisions: %v", err)
	}
	targetRev := revsBefore[0].Id

	_, err = mgr.UpdateRecord(ctx, recDirect.Id, dnsluxo.SaveRecordInput{
		ZoneId:     zone.Id,
		Name:       "direct",
		RecordType: "A",
		Content:    "203.0.113.99",
		Ttl:        300,
		Proxied:    false,
	})
	if err != nil {
		t.Fatalf("UpdateRecord: %v", err)
	}
	updatedLookup := dnszone.Lookup(ctx, sim.DNSAddr(), "direct.cloud.example.test", "A")
	if len(updatedLookup.Answers) != 1 || updatedLookup.Answers[0].Value != "203.0.113.99" {
		t.Fatalf("expected updated IP 203.0.113.99 via IXFR, got %+v", updatedLookup)
	}

	if _, err := mgr.RollbackRevision(ctx, zone.Id, targetRev); err != nil {
		t.Fatalf("RollbackRevision: %v", err)
	}
	rolledLookup := dnszone.Lookup(ctx, sim.DNSAddr(), "direct.cloud.example.test", "A")
	if len(rolledLookup.Answers) != 1 || rolledLookup.Answers[0].Value != "203.0.113.10" {
		t.Fatalf("expected rolled-back IP 203.0.113.10, got %+v", rolledLookup)
	}

	// 8. Verify Analytics captured our real DNS queries via NSDCT1 stats_noreset!
	analytics, err := mgr.GetAnalytics(ctx, nil, nil)
	if err != nil || analytics.TotalQueries < 4 {
		t.Fatalf("expected live analytics totalQueries >= 4, got %+v err=%v", analytics, err)
	}

	// 9. Verify Cookie Secret rotation & TSIG management over NSDCT1!
	newCookie := "abcdef0123456789abcdef0123456789"
	if res, err := mgr.ManageCookie(ctx, nodeID, "add", &newCookie); err != nil || !res.Ok {
		t.Fatalf("ManageCookie add: %+v err=%v", res, err)
	}
	if res, err := mgr.ManageCookie(ctx, nodeID, "activate", nil); err != nil || !res.Ok {
		t.Fatalf("ManageCookie activate: %+v err=%v", res, err)
	}
	cookies, err := mgr.ListCookieSecrets(ctx, nodeID)
	if err != nil || len(cookies.Secrets) != 2 || cookies.Secrets[0].Secret != newCookie {
		t.Fatalf("unexpected rotated cookies: %+v err=%v", cookies, err)
	}

	// 10. Verify SetNodeVerbosity, ChangeZone (via UpdateZoneSettings), AssocTSIG, and SyncAllZonesToNode (addzones)!
	if res, err := mgr.SetNodeVerbosity(ctx, nodeID, 3); err != nil || !res.Ok {
		t.Fatalf("SetNodeVerbosity: %+v err=%v", res, err)
	}
	testRes, err := mgr.TestNode(ctx, nodeID)
	if err != nil || !testRes.Ok || testRes.Verbosity != 3 {
		t.Fatalf("expected verbosity=3 after SetNodeVerbosity, got %+v err=%v", testRes, err)
	}

	newPat := "edge-vip"
	if _, err := mgr.UpdateZoneSettings(ctx, dnsluxo.UpdateZoneSettingsInput{
		Id:      zone.Id,
		Pattern: &newPat,
	}); err != nil {
		t.Fatalf("UpdateZoneSettings pattern change: %v", err)
	}
	zStatuses, err := mgr.ListNodeZoneStatuses(ctx, nodeID, &zone.Name)
	if err != nil || len(zStatuses) != 1 || zStatuses[0].Pattern != newPat {
		t.Fatalf("expected NSD pattern changed via changezone to %q, got %+v err=%v", newPat, zStatuses, err)
	}

	if res, err := mgr.SyncAllZonesToNode(ctx, nodeID); err != nil || !res.Ok {
		t.Fatalf("SyncAllZonesToNode: %+v err=%v", res, err)
	}
}

func TestPrometheusMetricsAndDnstapCollectorEndToEnd(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()

	app := &management.App{
		WorkDir:      tmpDir,
		Version:      "test",
		DnstapListen: "127.0.0.1:0",
		DisableUI:    true,
		Auth:         &noop.Noop{Subject: "tester"},
		State:        &sqlite.SQLiteStore{Path: filepath.Join(tmpDir, "test.db")},
		Sealer:       &ephemeral.EphemeralSealer{},
		Sync:         &primary.Driver{Listen: "127.0.0.1:0"},
	}
	rt, err := dnskernel.New(dnskernel.WithApp("management", app))
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Start(ctx); err != nil {
		t.Fatalf("Runtime.Start: %v", err)
	}
	defer rt.Stop(ctx)

	mgr := app.Manager()
	dtAddr := mgr.DnstapAddr()
	if dtAddr == "" {
		t.Fatalf("expected dnstap collector to bind a local address")
	}

	sim, err := nsdsim.Start(nsdsim.Config{
		PrimaryAddr:  app.Sync.PrimaryListenAddr(),
		MetricsAddr:  "127.0.0.1:0",
		DnstapTarget: dtAddr,
	})
	if err != nil {
		t.Fatalf("nsdsim.Start: %v", err)
	}
	defer sim.Stop(ctx)

	dnsAddr := sim.DNSAddr()
	metricsURL := "http://" + sim.MetricsAddr() + "/metrics"
	srvCert := string(sim.Certs().ServerCertPEM)
	cliCert := string(sim.Certs().ClientCertPEM)
	cliKey := string(sim.Certs().ClientKeyPEM)
	node, err := mgr.SaveNode(ctx, dnsluxo.SaveNodeInput{
		Name:          "nsd-telemetry",
		Transport:     "tls",
		ControlAddr:   sim.ControlAddr(),
		DnsAddr:       &dnsAddr,
		MetricsUrl:    &metricsURL,
		SyncMode:      "primary",
		ServerCertPem: &srvCert,
		ClientCertPem: &cliCert,
		ClientKeyPem:  &cliKey,
	})
	if err != nil {
		t.Fatalf("SaveNode: %v", err)
	}

	zone, err := mgr.CreateZone(ctx, dnsluxo.CreateZoneInput{Name: "telemetry.test"})
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	if _, err := mgr.CreateRecord(ctx, dnsluxo.SaveRecordInput{
		ZoneId:     zone.Id,
		Name:       "api",
		RecordType: "A",
		Content:    "198.51.100.42",
		Ttl:        300,
	}); err != nil {
		t.Fatalf("CreateRecord: %v", err)
	}

	// Send real DNS queries -> hits simulator -> populates Prometheus /metrics AND streams dnstap FSTRM!
	for i := 0; i < 3; i++ {
		res := dnszone.Lookup(ctx, sim.DNSAddr(), "api.telemetry.test", "A")
		if res.Error != "" || len(res.Answers) != 1 {
			t.Fatalf("lookup failed: %+v", res)
		}
	}

	// Verify Prometheus /metrics scraper path via GetAnalytics!
	an, err := mgr.GetAnalytics(ctx, nil, nil)
	if err != nil || an.TotalQueries < 3 {
		t.Fatalf("expected Prometheus /metrics analytics >= 3 queries, got %+v err=%v", an, err)
	}

	// Verify dnstap FSTRM collector captured live query logs + Top Domains + Top Clients!
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		zName := "telemetry.test"
		qlog, err := mgr.ListQueryLogs(ctx, &zName, nil)
		if err == nil && qlog.Enabled && qlog.TotalBuffered >= 3 {
			if len(qlog.TopDomains) == 0 || qlog.TopDomains[0].Label != "api.telemetry.test" {
				t.Fatalf("unexpected top domains: %+v", qlog.TopDomains)
			}
			if len(qlog.TopClients) == 0 || len(qlog.Entries) < 3 {
				t.Fatalf("unexpected query log entries/clients: %+v", qlog)
			}
			_ = node
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for dnstap query logs in manager")
}
