package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/zmide/nsd-dns-panel/pkg/dnskernel"
)

type serveOptions struct {
	Listen        string
	DataDir       string
	PrimaryListen string
	DnstapListen  string
	Version       string
}

func newServeCmd() *cobra.Command {
	var cfgPath, adapter, listen, dataDir, primaryListen, dnstapListen string
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Start the nsd-dns management server, Hidden Primary, and Web UI",
		RunE: func(_ *cobra.Command, _ []string) error {
			if cfgPath == "" {
				cfgPath = strings.TrimSpace(os.Getenv("NSD_DNS_CONFIG"))
			}

			var rt *dnskernel.Runtime
			var err error
			if cfgPath != "" {
				raw, readErr := os.ReadFile(cfgPath)
				if readErr != nil {
					return readErr
				}
				rt, err = dnskernel.Load(raw, dnskernel.WithAdapter(detectAdapter(cfgPath, adapter)))
			} else {
				cfgMap, buildErr := buildServeConfigFromEnv(serveOptions{
					Listen:        listen,
					DataDir:       dataDir,
					PrimaryListen: primaryListen,
					DnstapListen:  dnstapListen,
					Version:       Version,
				}, os.LookupEnv)
				if buildErr != nil {
					return buildErr
				}
				rawCfg, marshalErr := json.Marshal(cfgMap)
				if marshalErr != nil {
					return marshalErr
				}
				rt, err = dnskernel.Load(rawCfg)
			}
			if err != nil {
				return err
			}

			ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()
			return rt.Run(ctx)
		},
	}
	cmd.Flags().StringVarP(&cfgPath, "config", "c", "", "path to YAML or JSON config file (or NSD_DNS_CONFIG)")
	cmd.Flags().StringVar(&adapter, "adapter", "", "config adapter (yaml|json)")
	cmd.Flags().StringVar(&listen, "listen", "", "HTTP listen address (default 127.0.0.1:8092, or NSD_DNS_ADDR)")
	cmd.Flags().StringVar(&dataDir, "data-dir", "", "data directory for SQLite and secret key (or NSD_DNS_DATA_DIR)")
	cmd.Flags().StringVar(&primaryListen, "primary-listen", "", "Hidden Primary DNS listen addr (default 127.0.0.1:5354, or NSD_DNS_PRIMARY_LISTEN)")
	cmd.Flags().StringVar(&dnstapListen, "dnstap-listen", "", "Optional dnstap Frame Streams listen addr (or NSD_DNS_DNSTAP_LISTEN)")
	return cmd
}

func buildServeConfigFromEnv(opts serveOptions, lookup func(string) (string, bool)) (map[string]any, error) {
	if lookup == nil {
		lookup = os.LookupEnv
	}
	env := func(key, fallback string) string {
		if v, ok := lookup(key); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
		return fallback
	}
	firstNonEmpty := func(vals ...string) string {
		for _, v := range vals {
			if strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}

	addr := firstNonEmpty(opts.Listen, env("NSD_DNS_ADDR", ""), "127.0.0.1:8092")
	dir := firstNonEmpty(opts.DataDir, env("NSD_DNS_DATA_DIR", ""), "./data")
	dnstap := firstNonEmpty(opts.DnstapListen, env("NSD_DNS_DNSTAP_LISTEN", ""))
	ver := firstNonEmpty(opts.Version, "dev")

	logLevel := env("NSD_DNS_LOG_LEVEL", "info")
	logFormat := env("NSD_DNS_LOG_FORMAT", "text")

	syncDriver := strings.ToLower(env("NSD_DNS_SYNC_DRIVER", "primary"))
	var syncCfg map[string]any
	switch syncDriver {
	case "primary":
		priAddr := firstNonEmpty(opts.PrimaryListen, env("NSD_DNS_PRIMARY_LISTEN", ""), "127.0.0.1:5354")
		syncCfg = map[string]any{
			"driver":                "primary",
			"listen":                priAddr,
			"catalog_zone":          env("NSD_DNS_CATALOG_ZONE", ""),
			"catalog_group_default": env("NSD_DNS_CATALOG_GROUP_DEFAULT", "secondary"),
		}
	case "zonefile":
		syncCfg = map[string]any{
			"driver":            "zonefile",
			"zones_dir":         env("NSD_DNS_ZONES_DIR", ""),
			"zonefile_template": env("NSD_DNS_ZONEFILE_TEMPLATE", "%s.zone"),
		}
	default:
		return nil, fmt.Errorf("unsupported NSD_DNS_SYNC_DRIVER %q (expected primary or zonefile)", syncDriver)
	}

	authCfg, err := buildAuthConfigFromEnv(lookup)
	if err != nil {
		return nil, err
	}

	mgmt := map[string]any{
		"listen":        addr,
		"work_dir":      dir,
		"version":       ver,
		"dnstap_listen": dnstap,
		"ui":            map[string]any{"enabled": true},
		"auth":          authCfg,
		"sync":          syncCfg,
		"hooks":         []map[string]any{{"driver": "audit"}},
	}

	if secretKey := env("NSD_DNS_SECRET_KEY", ""); secretKey != "" {
		mgmt["secrets"] = map[string]any{
			"driver": "env",
			"var":    "NSD_DNS_SECRET_KEY",
		}
	}

	if resolversRaw := env("NSD_DNS_FLATTEN_RESOLVERS", ""); resolversRaw != "" || env("NSD_DNS_FLATTEN_INTERVAL", "") != "" {
		flat := map[string]any{}
		if resolversRaw != "" {
			var resolvers []string
			for _, part := range strings.Split(resolversRaw, ",") {
				if p := strings.TrimSpace(part); p != "" {
					resolvers = append(resolvers, p)
				}
			}
			if len(resolvers) > 0 {
				flat["resolvers"] = resolvers
			}
		}
		if ivStr := env("NSD_DNS_FLATTEN_INTERVAL", ""); ivStr != "" {
			iv, convErr := strconv.Atoi(ivStr)
			if convErr != nil || iv <= 0 {
				return nil, fmt.Errorf("invalid NSD_DNS_FLATTEN_INTERVAL %q", ivStr)
			}
			flat["interval_seconds"] = iv
		}
		if len(flat) > 0 {
			mgmt["flattening"] = flat
		}
	}

	return map[string]any{
		"logging": map[string]any{
			"level":  logLevel,
			"format": logFormat,
		},
		"apps": map[string]any{
			"management": mgmt,
		},
	}, nil
}

func buildAuthConfigFromEnv(lookup func(string) (string, bool)) (map[string]any, error) {
	env := func(key, fallback string) string {
		if v, ok := lookup(key); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
		return fallback
	}

	driver := strings.ToLower(env("NSD_DNS_AUTH_DRIVER", ""))
	password := env("NSD_DNS_AUTH_PASSWORD", "")
	apiToken := env("NSD_DNS_API_TOKEN", "")

	if driver == "" {
		switch {
		case password != "":
			driver = "basic"
		case apiToken != "":
			driver = "token"
		default:
			driver = "noop"
		}
	}

	switch driver {
	case "noop":
		return map[string]any{"driver": "noop"}, nil
	case "basic":
		if password == "" {
			return nil, fmt.Errorf("NSD_DNS_AUTH_DRIVER=basic requires NSD_DNS_AUTH_PASSWORD")
		}
		return map[string]any{
			"driver":   "basic",
			"username": env("NSD_DNS_AUTH_USERNAME", "admin"),
			"password": password,
		}, nil
	case "token":
		if apiToken == "" {
			return nil, fmt.Errorf("NSD_DNS_AUTH_DRIVER=token requires NSD_DNS_API_TOKEN")
		}
		return map[string]any{
			"driver": "token",
			"tokens": []map[string]any{
				{
					"subject": env("NSD_DNS_API_TOKEN_SUBJECT", "api"),
					"token":   apiToken,
				},
			},
		}, nil
	case "header":
		return map[string]any{
			"driver": "header",
			"header": env("NSD_DNS_AUTH_HEADER", "X-Forwarded-User"),
		}, nil
	default:
		return nil, fmt.Errorf("unsupported NSD_DNS_AUTH_DRIVER %q (expected noop, basic, token, or header)", driver)
	}
}
