package cli

import (
	"context"
	"encoding/json"
	"testing"

	_ "github.com/zmide/nsd-dns-panel/modules/standard"
	"github.com/zmide/nsd-dns-panel/pkg/dnskernel"
)

func mapLookup(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

func TestBuildServeConfigFromEnv(t *testing.T) {
	t.Run("defaults to noop auth and primary sync", func(t *testing.T) {
		cfg, err := buildServeConfigFromEnv(serveOptions{Version: "v1.0.0"}, mapLookup(nil))
		if err != nil {
			t.Fatalf("buildServeConfigFromEnv: %v", err)
		}
		raw, _ := json.Marshal(cfg)
		rt, err := dnskernel.Load(raw)
		if err != nil {
			t.Fatalf("dnskernel.Load: %v", err)
		}
		if err := rt.Provision(context.Background()); err != nil {
			t.Fatalf("Provision: %v", err)
		}
		if err := rt.Validate(); err != nil {
			t.Fatalf("Validate: %v", err)
		}
		_ = rt.Stop(context.Background())
	})

	t.Run("auto-selects basic auth and full env options", func(t *testing.T) {
		t.Setenv("NSD_DNS_SECRET_KEY", "test-master-secret")
		env := map[string]string{
			"NSD_DNS_ADDR":                  "0.0.0.0:8092",
			"NSD_DNS_DATA_DIR":              t.TempDir(),
			"NSD_DNS_LOG_LEVEL":             "debug",
			"NSD_DNS_LOG_FORMAT":            "json",
			"NSD_DNS_PRIMARY_LISTEN":        "0.0.0.0:5354",
			"NSD_DNS_CATALOG_ZONE":          "catalog.invalid",
			"NSD_DNS_CATALOG_GROUP_DEFAULT": "edge",
			"NSD_DNS_DNSTAP_LISTEN":         "127.0.0.1:6000",
			"NSD_DNS_AUTH_USERNAME":         "ops",
			"NSD_DNS_AUTH_PASSWORD":         "s3cr3t",
			"NSD_DNS_SECRET_KEY":            "test-master-secret",
			"NSD_DNS_FLATTEN_RESOLVERS":     "1.1.1.1:53, 8.8.8.8:53",
			"NSD_DNS_FLATTEN_INTERVAL":      "45",
		}
		cfg, err := buildServeConfigFromEnv(serveOptions{Version: "v1.2.3"}, mapLookup(env))
		if err != nil {
			t.Fatalf("buildServeConfigFromEnv: %v", err)
		}
		apps := cfg["apps"].(map[string]any)
		mgmt := apps["management"].(map[string]any)
		authCfg := mgmt["auth"].(map[string]any)
		if authCfg["driver"] != "basic" || authCfg["username"] != "ops" || authCfg["password"] != "s3cr3t" {
			t.Fatalf("unexpected auth config: %+v", authCfg)
		}
		syncCfg := mgmt["sync"].(map[string]any)
		if syncCfg["driver"] != "primary" || syncCfg["listen"] != "0.0.0.0:5354" || syncCfg["catalog_zone"] != "catalog.invalid" {
			t.Fatalf("unexpected sync config: %+v", syncCfg)
		}

		raw, _ := json.Marshal(cfg)
		rt, err := dnskernel.Load(raw)
		if err != nil {
			t.Fatalf("dnskernel.Load: %v", err)
		}
		if err := rt.Provision(context.Background()); err != nil {
			t.Fatalf("Provision: %v", err)
		}
		if err := rt.Validate(); err != nil {
			t.Fatalf("Validate: %v", err)
		}
		_ = rt.Stop(context.Background())
	})

	t.Run("auto-selects token auth and zonefile sync", func(t *testing.T) {
		env := map[string]string{
			"NSD_DNS_SYNC_DRIVER":       "zonefile",
			"NSD_DNS_ZONES_DIR":         t.TempDir(),
			"NSD_DNS_ZONEFILE_TEMPLATE": "%s.db",
			"NSD_DNS_API_TOKEN":         "tok-12345",
		}
		cfg, err := buildServeConfigFromEnv(serveOptions{}, mapLookup(env))
		if err != nil {
			t.Fatalf("buildServeConfigFromEnv: %v", err)
		}
		raw, _ := json.Marshal(cfg)
		rt, err := dnskernel.Load(raw)
		if err != nil {
			t.Fatalf("dnskernel.Load: %v", err)
		}
		if err := rt.Provision(context.Background()); err != nil {
			t.Fatalf("Provision: %v", err)
		}
		if err := rt.Validate(); err != nil {
			t.Fatalf("Validate: %v", err)
		}
		_ = rt.Stop(context.Background())
	})

	t.Run("rejects basic auth without password", func(t *testing.T) {
		_, err := buildServeConfigFromEnv(serveOptions{}, mapLookup(map[string]string{
			"NSD_DNS_AUTH_DRIVER": "basic",
		}))
		if err == nil {
			t.Fatalf("expected error when NSD_DNS_AUTH_DRIVER=basic without password")
		}
	})
}
