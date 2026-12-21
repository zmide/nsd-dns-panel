package management

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/zmide/nsd-dns-panel/pkg/dnskernel"
	"github.com/zmide/nsd-dns-panel/pkg/state"
	dnsluxo "github.com/zmide/nsd-dns-panel/service/dns/luxo"
)

// NodeBootstrapConfig describes a declarative or environment-provided NSD node
// that is idempotently registered and probed on startup.
type NodeBootstrapConfig struct {
	ID               string `json:"id,omitempty"`
	Name             string `json:"name,omitempty"`
	Transport        string `json:"transport,omitempty"`
	ControlAddr      string `json:"control_addr,omitempty"`
	DNSAddr          string `json:"dns_addr,omitempty"`
	MetricsURL       string `json:"metrics_url,omitempty"`
	SyncMode         string `json:"sync_mode,omitempty"`
	DefaultPattern   string `json:"default_pattern,omitempty"`
	CertDir          string `json:"cert_dir,omitempty"`
	ServerCertFile   string `json:"server_cert_file,omitempty"`
	ServerCertPEM    string `json:"server_cert_pem,omitempty"`
	ClientCertFile   string `json:"client_cert_file,omitempty"`
	ClientCertPEM    string `json:"client_cert_pem,omitempty"`
	ClientKeyFile    string `json:"client_key_file,omitempty"`
	ClientKeyPEM     string `json:"client_key_pem,omitempty"`
	TSIGKeyName      string `json:"tsig_key_name,omitempty"`
	TSIGAlgorithm    string `json:"tsig_algorithm,omitempty"`
	TSIGSecret       string `json:"tsig_secret,omitempty"`
	TSIGSecretFile   string `json:"tsig_secret_file,omitempty"`
	ZonesDir         string `json:"zones_dir,omitempty"`
	ZonefileTemplate string `json:"zonefile_template,omitempty"`
}

func (c *NodeBootstrapConfig) expand(r *dnskernel.Replacer) {
	if r == nil {
		return
	}
	rep := func(s string) string { return strings.TrimSpace(r.ReplaceAll(s)) }
	c.ID = rep(c.ID)
	c.Name = rep(c.Name)
	c.Transport = rep(c.Transport)
	c.ControlAddr = rep(c.ControlAddr)
	c.DNSAddr = rep(c.DNSAddr)
	c.MetricsURL = rep(c.MetricsURL)
	c.SyncMode = rep(c.SyncMode)
	c.DefaultPattern = rep(c.DefaultPattern)
	c.CertDir = rep(c.CertDir)
	c.ServerCertFile = rep(c.ServerCertFile)
	c.ServerCertPEM = strings.TrimSpace(r.ReplaceAll(c.ServerCertPEM))
	c.ClientCertFile = rep(c.ClientCertFile)
	c.ClientCertPEM = strings.TrimSpace(r.ReplaceAll(c.ClientCertPEM))
	c.ClientKeyFile = rep(c.ClientKeyFile)
	c.ClientKeyPEM = strings.TrimSpace(r.ReplaceAll(c.ClientKeyPEM))
	c.TSIGKeyName = rep(c.TSIGKeyName)
	c.TSIGAlgorithm = rep(c.TSIGAlgorithm)
	c.TSIGSecret = rep(c.TSIGSecret)
	c.TSIGSecretFile = rep(c.TSIGSecretFile)
	c.ZonesDir = rep(c.ZonesDir)
	c.ZonefileTemplate = rep(c.ZonefileTemplate)
}

// LoadBootstrapNodesFromEnv reads NSD node definitions from environment variables.
//
// Supported forms:
//  1. Single node via NSD_NODE_* variables (triggered when NSD_NODE_CONTROL_ADDR or
//     its convenience alias NSD_CONTROL_ADDR is non-empty).
//  2. Multiple nodes via NSD_NODES_JSON (JSON array of NodeBootstrapConfig).
func LoadBootstrapNodesFromEnv(lookup func(string) (string, bool)) ([]NodeBootstrapConfig, error) {
	if lookup == nil {
		lookup = os.LookupEnv
	}
	get := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := lookup(k); ok && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}
	getRaw := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := lookup(k); ok && strings.TrimSpace(v) != "" {
				return v
			}
		}
		return ""
	}

	var out []NodeBootstrapConfig

	if rawJSON := get("NSD_NODES_JSON"); rawJSON != "" {
		var parsed []NodeBootstrapConfig
		if err := json.Unmarshal([]byte(rawJSON), &parsed); err != nil {
			return nil, fmt.Errorf("parse NSD_NODES_JSON: %w", err)
		}
		out = append(out, parsed...)
	}

	if ctrlAddr := get("NSD_NODE_CONTROL_ADDR", "NSD_CONTROL_ADDR"); ctrlAddr != "" {
		single := NodeBootstrapConfig{
			ID:               get("NSD_NODE_ID"),
			Name:             get("NSD_NODE_NAME"),
			Transport:        get("NSD_NODE_TRANSPORT", "NSD_TRANSPORT"),
			ControlAddr:      ctrlAddr,
			DNSAddr:          get("NSD_NODE_DNS_ADDR"),
			MetricsURL:       get("NSD_NODE_METRICS_URL", "NSD_METRICS_URL"),
			SyncMode:         get("NSD_NODE_SYNC_MODE", "NSD_SYNC_MODE"),
			DefaultPattern:   get("NSD_NODE_DEFAULT_PATTERN"),
			CertDir:          get("NSD_NODE_CERT_DIR", "NSD_CERT_DIR"),
			ServerCertFile:   get("NSD_NODE_SERVER_CERT_FILE"),
			ServerCertPEM:    getRaw("NSD_NODE_SERVER_CERT_PEM"),
			ClientCertFile:   get("NSD_NODE_CLIENT_CERT_FILE"),
			ClientCertPEM:    getRaw("NSD_NODE_CLIENT_CERT_PEM"),
			ClientKeyFile:    get("NSD_NODE_CLIENT_KEY_FILE"),
			ClientKeyPEM:     getRaw("NSD_NODE_CLIENT_KEY_PEM"),
			TSIGKeyName:      get("NSD_NODE_TSIG_KEY_NAME"),
			TSIGAlgorithm:    get("NSD_NODE_TSIG_ALGORITHM"),
			TSIGSecret:       get("NSD_NODE_TSIG_SECRET"),
			TSIGSecretFile:   get("NSD_NODE_TSIG_SECRET_FILE"),
			ZonesDir:         get("NSD_NODE_ZONES_DIR"),
			ZonefileTemplate: get("NSD_NODE_ZONEFILE_TEMPLATE"),
		}
		if single.Name == "" {
			single.Name = "nsd-local"
		}
		if single.ID == "" {
			single.ID = "env-default"
		}
		out = mergeBootstrapNodes(out, []NodeBootstrapConfig{single})
	}

	return out, nil
}

func mergeBootstrapNodes(primary, fallback []NodeBootstrapConfig) []NodeBootstrapConfig {
	out := make([]NodeBootstrapConfig, 0, len(primary)+len(fallback))
	seenID := make(map[string]struct{}, len(primary))
	seenName := make(map[string]struct{}, len(primary))
	seenAddr := make(map[string]struct{}, len(primary))

	record := func(n NodeBootstrapConfig) {
		if id := strings.TrimSpace(n.ID); id != "" {
			seenID[id] = struct{}{}
		}
		if name := strings.ToLower(strings.TrimSpace(n.Name)); name != "" {
			seenName[name] = struct{}{}
		}
		if addr := strings.TrimSpace(n.ControlAddr); addr != "" {
			seenAddr[addr] = struct{}{}
		}
	}

	for _, n := range primary {
		out = append(out, n)
		record(n)
	}
	for _, n := range fallback {
		id := strings.TrimSpace(n.ID)
		name := strings.ToLower(strings.TrimSpace(n.Name))
		addr := strings.TrimSpace(n.ControlAddr)
		if id != "" {
			if _, ok := seenID[id]; ok {
				continue
			}
		}
		if name != "" {
			if _, ok := seenName[name]; ok {
				continue
			}
		}
		if addr != "" {
			if _, ok := seenAddr[addr]; ok {
				continue
			}
		}
		out = append(out, n)
		record(n)
	}
	return out
}

// BootstrapNodes idempotently creates or updates NSD nodes from declarative/env specs,
// loading TLS certificates and TSIG secrets and immediately probing each node.
func (m *Manager) BootstrapNodes(ctx context.Context, specs []NodeBootstrapConfig) error {
	if len(specs) == 0 {
		return nil
	}
	existing, err := m.store.ListNodes(ctx)
	if err != nil {
		return fmt.Errorf("bootstrap nodes: list existing: %w", err)
	}

	findExisting := func(spec NodeBootstrapConfig) *state.NodeEntity {
		id := strings.TrimSpace(spec.ID)
		name := strings.TrimSpace(spec.Name)
		addr := strings.TrimSpace(spec.ControlAddr)
		for i := range existing {
			if id != "" && existing[i].ID == id {
				return &existing[i]
			}
		}
		for i := range existing {
			if name != "" && strings.EqualFold(existing[i].Name, name) {
				return &existing[i]
			}
		}
		for i := range existing {
			if addr != "" && existing[i].ControlAddr == addr {
				return &existing[i]
			}
		}
		return nil
	}

	var errs []error
	bootCtx := WithActor(ctx, "system:bootstrap")

	for idx, spec := range specs {
		ctrlAddr := strings.TrimSpace(spec.ControlAddr)
		if ctrlAddr == "" {
			continue
		}
		name := strings.TrimSpace(spec.Name)
		if name == "" {
			if idx == 0 {
				name = "nsd-local"
			} else {
				name = fmt.Sprintf("nsd-%d", idx+1)
			}
		}
		tr := strings.ToLower(strings.TrimSpace(spec.Transport))
		if tr == "" {
			if strings.HasPrefix(ctrlAddr, "/") || strings.HasPrefix(ctrlAddr, "unix://") {
				tr = "unix"
			} else {
				tr = "tls"
			}
		}

		nodeID := strings.TrimSpace(spec.ID)
		if prev := findExisting(spec); prev != nil {
			nodeID = prev.ID
		} else if nodeID == "" {
			nodeID = "env-" + sanitizeNodeSlug(name)
		}

		var srvCert, cliCert, cliKey string
		if tr == "tls" {
			var cerr error
			if srvCert, cerr = resolvePEMMaterial(spec.ServerCertPEM, spec.ServerCertFile, spec.CertDir, "nsd_server.pem"); cerr != nil {
				errs = append(errs, fmt.Errorf("node %q server cert: %w", name, cerr))
				continue
			}
			if cliCert, cerr = resolvePEMMaterial(spec.ClientCertPEM, spec.ClientCertFile, spec.CertDir, "nsd_control.pem"); cerr != nil {
				errs = append(errs, fmt.Errorf("node %q client cert: %w", name, cerr))
				continue
			}
			if cliKey, cerr = resolvePEMMaterial(spec.ClientKeyPEM, spec.ClientKeyFile, spec.CertDir, "nsd_control.key"); cerr != nil {
				errs = append(errs, fmt.Errorf("node %q client key: %w", name, cerr))
				continue
			}
		}

		tsigSecret, serr := resolveSecretMaterial(spec.TSIGSecret, spec.TSIGSecretFile)
		if serr != nil {
			errs = append(errs, fmt.Errorf("node %q tsig secret: %w", name, serr))
			continue
		}

		in := dnsluxo.SaveNodeInput{
			Id:               strPtr(nodeID),
			Name:             name,
			Transport:        tr,
			ControlAddr:      ctrlAddr,
			DnsAddr:          optStrPtr(spec.DNSAddr),
			MetricsUrl:       optStrPtr(spec.MetricsURL),
			SyncMode:         strings.TrimSpace(spec.SyncMode),
			DefaultPattern:   optStrPtr(spec.DefaultPattern),
			ServerCertPem:    optStrPtr(srvCert),
			ClientCertPem:    optStrPtr(cliCert),
			ClientKeyPem:     optStrPtr(cliKey),
			TsigKeyName:      optStrPtr(spec.TSIGKeyName),
			TsigAlgorithm:    optStrPtr(spec.TSIGAlgorithm),
			TsigSecret:       optStrPtr(tsigSecret),
			ZonesDir:         optStrPtr(spec.ZonesDir),
			ZonefileTemplate: optStrPtr(spec.ZonefileTemplate),
		}

		saved, err := m.SaveNode(bootCtx, in)
		if err != nil {
			errs = append(errs, fmt.Errorf("node %q save: %w", name, err))
			continue
		}

		// Keep local snapshot in sync so subsequent specs in the same batch match cleanly.
		if updated, err := m.store.GetNode(ctx, saved.Id); err == nil {
			replaced := false
			for i := range existing {
				if existing[i].ID == updated.ID {
					existing[i] = *updated
					replaced = true
					break
				}
			}
			if !replaced {
				existing = append(existing, *updated)
			}
		}

		if m.logger != nil {
			if saved.Healthy {
				m.logger.Info("bootstrapped NSD node",
					"id", saved.Id,
					"name", saved.Name,
					"control_addr", saved.ControlAddr,
					"transport", saved.Transport,
					"nsd_version", saved.NsdVersion,
					"zones", saved.ZoneCount,
				)
			} else {
				m.logger.Warn("bootstrapped NSD node (initial health probe failed; will retry in background)",
					"id", saved.Id,
					"name", saved.Name,
					"control_addr", saved.ControlAddr,
					"transport", saved.Transport,
					"error", saved.LastError,
				)
			}
		}
	}

	return errors.Join(errs...)
}

func resolvePEMMaterial(inline, filePath, certDir, defaultFile string) (string, error) {
	if s := strings.TrimSpace(inline); s != "" {
		return normalizeInlinePEM(s), nil
	}
	target := strings.TrimSpace(filePath)
	if target == "" && strings.TrimSpace(certDir) != "" {
		target = filepath.Join(strings.TrimSpace(certDir), defaultFile)
	}
	if target == "" {
		return "", nil
	}
	b, err := os.ReadFile(target)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", target, err)
	}
	return strings.TrimSpace(string(b)), nil
}

func resolveSecretMaterial(inline, filePath string) (string, error) {
	if s := strings.TrimSpace(inline); s != "" {
		return s, nil
	}
	target := strings.TrimSpace(filePath)
	if target == "" {
		return "", nil
	}
	b, err := os.ReadFile(target)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", target, err)
	}
	return strings.TrimSpace(string(b)), nil
}

func normalizeInlinePEM(s string) string {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, "\n") && strings.Contains(s, `\n`) {
		s = strings.ReplaceAll(s, `\r\n`, "\n")
		s = strings.ReplaceAll(s, `\n`, "\n")
	}
	return strings.TrimSpace(s)
}

func sanitizeNodeSlug(name string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "default"
	}
	return out
}

func strPtr(s string) *string { return &s }

func optStrPtr(s string) *string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}
