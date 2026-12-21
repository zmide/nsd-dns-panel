package management_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zmide/nsd-dns-panel/internal/nsdsim"
	"github.com/zmide/nsd-dns-panel/modules/auth/basic"
	"github.com/zmide/nsd-dns-panel/modules/auth/noop"
	"github.com/zmide/nsd-dns-panel/modules/management"
	"github.com/zmide/nsd-dns-panel/modules/secrets/file"
	"github.com/zmide/nsd-dns-panel/modules/state/sqlite"
	"github.com/zmide/nsd-dns-panel/modules/sync/primary"
	"github.com/zmide/nsd-dns-panel/pkg/dnskernel"
	"github.com/zmide/nsd-dns-panel/pkg/dnszone"
	dnsluxo "github.com/zmide/nsd-dns-panel/service/dns/luxo"
)

func TestLoadBootstrapNodesFromEnv(t *testing.T) {
	t.Run("single node with NSD_CONTROL_ADDR alias", func(t *testing.T) {
		env := map[string]string{
			"NSD_CONTROL_ADDR":     "10.0.0.5:8952",
			"NSD_NODE_NAME":        "edge-hk",
			"NSD_NODE_DNS_ADDR":    "10.0.0.5:53",
			"NSD_NODE_METRICS_URL": "http://10.0.0.5:9100/metrics",
			"NSD_NODE_CERT_DIR":    "/etc/nsd/certs",
		}
		nodes, err := management.LoadBootstrapNodesFromEnv(func(k string) (string, bool) {
			v, ok := env[k]
			return v, ok
		})
		if err != nil {
			t.Fatalf("LoadBootstrapNodesFromEnv: %v", err)
		}
		if len(nodes) != 1 {
			t.Fatalf("expected 1 node, got %d", len(nodes))
		}
		n := nodes[0]
		if n.ID != "env-default" || n.Name != "edge-hk" || n.ControlAddr != "10.0.0.5:8952" || n.DNSAddr != "10.0.0.5:53" || n.CertDir != "/etc/nsd/certs" {
			t.Fatalf("unexpected parsed node: %+v", n)
		}
	})

	t.Run("multi-node JSON plus single node dedup", func(t *testing.T) {
		env := map[string]string{
			"NSD_NODES_JSON":        `[{"id":"n1","name":"edge-1","control_addr":"10.0.0.1:8952"},{"id":"n2","name":"edge-2","control_addr":"10.0.0.2:8952"}]`,
			"NSD_NODE_CONTROL_ADDR": "10.0.0.1:8952",
			"NSD_NODE_NAME":         "dup-addr",
		}
		nodes, err := management.LoadBootstrapNodesFromEnv(func(k string) (string, bool) {
			v, ok := env[k]
			return v, ok
		})
		if err != nil {
			t.Fatalf("LoadBootstrapNodesFromEnv: %v", err)
		}
		if len(nodes) != 2 {
			t.Fatalf("expected 2 deduplicated nodes, got %d (%+v)", len(nodes), nodes)
		}
	})

	t.Run("invalid JSON fails", func(t *testing.T) {
		_, err := management.LoadBootstrapNodesFromEnv(func(k string) (string, bool) {
			if k == "NSD_NODES_JSON" {
				return `{bad`, true
			}
			return "", false
		})
		if err == nil {
			t.Fatalf("expected error for invalid NSD_NODES_JSON")
		}
	})
}

func TestBootstrapNodesFromEnvEndToEndAndIdempotency(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "panel.db")
	keyPath := filepath.Join(tmp, "secret.key")
	certDir := filepath.Join(tmp, "certs")
	if err := os.MkdirAll(certDir, 0o700); err != nil {
		t.Fatal(err)
	}

	tsigSecret := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	tsigFile := filepath.Join(tmp, "tsig.secret")
	if err := os.WriteFile(tsigFile, []byte(tsigSecret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	pri := &primary.Driver{Listen: "127.0.0.1:0"}
	if err := pri.Start(ctx); err != nil {
		t.Fatalf("primary.Start: %v", err)
	}
	defer pri.Stop(ctx)

	sim, err := nsdsim.Start(nsdsim.Config{
		PrimaryAddr: pri.PrimaryListenAddr(),
		MetricsAddr: "127.0.0.1:0",
		TSIGKeyName: "panel-sync",
		TSIGSecret:  tsigSecret,
	})
	if err != nil {
		t.Fatalf("nsdsim.Start: %v", err)
	}
	defer sim.Stop(ctx)

	certs := sim.Certs()
	if err := os.WriteFile(filepath.Join(certDir, "nsd_server.pem"), certs.ServerCertPEM, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(certDir, "nsd_control.pem"), certs.ClientCertPEM, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(certDir, "nsd_control.key"), certs.ClientKeyPEM, 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("NSD_NODE_NAME", "local-nsd")
	t.Setenv("NSD_NODE_CONTROL_ADDR", sim.ControlAddr())
	t.Setenv("NSD_NODE_DNS_ADDR", sim.DNSAddr())
	t.Setenv("NSD_NODE_METRICS_URL", "http://"+sim.MetricsAddr()+"/metrics")
	t.Setenv("NSD_NODE_CERT_DIR", certDir)
	t.Setenv("NSD_NODE_SYNC_MODE", "primary")
	t.Setenv("NSD_NODE_DEFAULT_PATTERN", "secondary")
	t.Setenv("NSD_NODE_TSIG_KEY_NAME", "panel-sync")
	t.Setenv("NSD_NODE_TSIG_ALGORITHM", "hmac-sha256")
	t.Setenv("NSD_NODE_TSIG_SECRET_FILE", tsigFile)

	// Boot 1: panel starts with empty DB and automatically connects to NSD via env vars!
	app1 := &management.App{
		WorkDir:   tmp,
		Version:   "test",
		Auth:      &noop.Noop{Subject: "tester"},
		State:     &sqlite.SQLiteStore{Path: dbPath},
		Sealer:    &file.FileSealer{Path: keyPath},
		Sync:      pri,
		DisableUI: true,
	}
	rt1, err := dnskernel.New(dnskernel.WithApp("management", app1))
	if err != nil {
		t.Fatal(err)
	}
	if err := rt1.Start(ctx); err != nil {
		t.Fatalf("rt1.Start: %v", err)
	}

	nodes1, err := app1.Manager().ListNodes(ctx)
	if err != nil {
		t.Fatalf("ListNodes: %v", err)
	}
	if len(nodes1) != 1 {
		t.Fatalf("expected 1 bootstrapped node, got %d", len(nodes1))
	}
	if !nodes1[0].Healthy || !nodes1[0].HasClientCert || nodes1[0].Name != "local-nsd" {
		t.Fatalf("expected healthy env-bootstrapped node with cert, got %+v", nodes1[0])
	}
	firstID := nodes1[0].Id

	// Verify zone + record immediately syncs to the env-configured NSD node via TSIG!
	zone, err := app1.Manager().CreateZone(ctx, dnsluxo.CreateZoneInput{Name: "envboot.example.test"})
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	if _, err := app1.Manager().CreateRecord(ctx, dnsluxo.SaveRecordInput{
		ZoneId:     zone.Id,
		Name:       "www",
		RecordType: "A",
		Content:    "203.0.113.55",
		Ttl:        300,
	}); err != nil {
		t.Fatalf("CreateRecord: %v", err)
	}
	res := dnszone.Lookup(ctx, sim.DNSAddr(), "www.envboot.example.test", "A")
	if res.Error != "" || len(res.Answers) != 1 || res.Answers[0].Value != "203.0.113.55" {
		t.Fatalf("live DNS lookup after env bootstrap failed: %+v", res)
	}

	if err := rt1.Stop(ctx); err != nil {
		t.Fatalf("rt1.Stop: %v", err)
	}

	// Boot 2: restart against same SQLite DB using escaped single-line inline PEM env vars!
	t.Setenv("NSD_NODE_CERT_DIR", "")
	t.Setenv("NSD_NODE_SERVER_CERT_PEM", strings.ReplaceAll(strings.TrimSpace(string(certs.ServerCertPEM)), "\n", `\n`))
	t.Setenv("NSD_NODE_CLIENT_CERT_PEM", strings.ReplaceAll(strings.TrimSpace(string(certs.ClientCertPEM)), "\n", `\n`))
	t.Setenv("NSD_NODE_CLIENT_KEY_PEM", strings.ReplaceAll(strings.TrimSpace(string(certs.ClientKeyPEM)), "\n", `\n`))

	pri2 := &primary.Driver{Listen: "127.0.0.1:0"}
	app2 := &management.App{
		WorkDir:   tmp,
		Version:   "test",
		Auth:      &noop.Noop{Subject: "tester"},
		State:     &sqlite.SQLiteStore{Path: dbPath},
		Sealer:    &file.FileSealer{Path: keyPath},
		Sync:      pri2,
		DisableUI: true,
	}
	rt2, err := dnskernel.New(dnskernel.WithApp("management", app2))
	if err != nil {
		t.Fatal(err)
	}
	if err := rt2.Start(ctx); err != nil {
		t.Fatalf("rt2.Start: %v", err)
	}
	defer rt2.Stop(ctx)

	nodes2, err := app2.Manager().ListNodes(ctx)
	if err != nil {
		t.Fatalf("ListNodes after restart: %v", err)
	}
	if len(nodes2) != 1 {
		t.Fatalf("expected idempotent 1 node after restart, got %d", len(nodes2))
	}
	if nodes2[0].Id != firstID || !nodes2[0].Healthy {
		t.Fatalf("expected same node ID %q and healthy=true, got %+v", firstID, nodes2[0])
	}
}

func TestHTTPBasicAuthChallengeAndHealthz(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()

	app := &management.App{
		WorkDir:         tmp,
		Version:         "test",
		Auth:            &basic.Basic{Username: "admin", Password: "secret-password"},
		State:           &sqlite.SQLiteStore{Path: filepath.Join(tmp, "auth.db")},
		Sealer:          &file.FileSealer{Path: filepath.Join(tmp, "secret.key")},
		Sync:            &primary.Driver{Listen: "127.0.0.1:0"},
		DisableUI:       true,
		DisableEnvNodes: true,
	}
	rt, err := dnskernel.New(dnskernel.WithApp("management", app))
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Start(ctx); err != nil {
		t.Fatalf("rt.Start: %v", err)
	}
	defer rt.Stop(ctx)

	srv := httptest.NewServer(app.Handler())
	defer srv.Close()

	// 1. /healthz must remain accessible without auth for Docker HEALTHCHECK.
	resp, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /healthz, got %d", resp.StatusCode)
	}

	// 2. GET / without credentials must return 401 with WWW-Authenticate: Basic.
	resp, err = http.Get(srv.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated /, got %d", resp.StatusCode)
	}
	if got := resp.Header.Get("WWW-Authenticate"); !strings.HasPrefix(got, "Basic ") {
		t.Fatalf("expected WWW-Authenticate Basic header on /, got %q", got)
	}

	// 3. POST /luvia without credentials must return 401 with WWW-Authenticate: Basic.
	payload, _ := json.Marshal(map[string]any{"$api": "getSystemInfo", "$select": "version"})
	resp, err = http.Post(srv.URL+"/luvia", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("POST /luvia unauth: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated /luvia, got %d", resp.StatusCode)
	}
	if got := resp.Header.Get("WWW-Authenticate"); !strings.HasPrefix(got, "Basic ") {
		t.Fatalf("expected WWW-Authenticate Basic header on /luvia, got %q", got)
	}

	// 4. GET / and POST /luvia with valid Basic credentials must return 200.
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/", nil)
	req.SetBasicAuth("admin", "secret-password")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET / with auth: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on authenticated /, got %d", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodPost, srv.URL+"/luvia", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth("admin", "secret-password")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /luvia with auth: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on authenticated /luvia, got %d", resp.StatusCode)
	}
}
