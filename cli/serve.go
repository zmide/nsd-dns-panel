package cli

import (
	"context"
	"encoding/json"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/zmide/nsd-dns-panel/pkg/dnskernel"
)

func newServeCmd() *cobra.Command {
	var cfgPath, adapter, listen, dataDir, primaryListen, dnstapListen string
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Start the nsd-dns management server, Hidden Primary, and Web UI",
		RunE: func(_ *cobra.Command, _ []string) error {
			var rt *dnskernel.Runtime
			var err error
			if cfgPath != "" {
				raw, readErr := os.ReadFile(cfgPath)
				if readErr != nil {
					return readErr
				}
				rt, err = dnskernel.Load(raw, dnskernel.WithAdapter(detectAdapter(cfgPath, adapter)))
			} else {
				addr := listen
				if addr == "" {
					if envAddr := os.Getenv("NSD_DNS_ADDR"); envAddr != "" {
						addr = envAddr
					} else {
						addr = "127.0.0.1:8092"
					}
				}
				dir := dataDir
				if dir == "" {
					if envDir := os.Getenv("NSD_DNS_DATA_DIR"); envDir != "" {
						dir = envDir
					} else {
						dir = "./data"
					}
				}
				priAddr := primaryListen
				if priAddr == "" {
					priAddr = "127.0.0.1:5354"
				}
				rawCfg, _ := json.Marshal(map[string]any{
					"logging": map[string]any{"level": "info", "format": "text"},
					"apps": map[string]any{
						"management": map[string]any{
							"listen":        addr,
							"work_dir":      dir,
							"version":       Version,
							"dnstap_listen": dnstapListen,
							"ui":            map[string]any{"enabled": true},
							"auth":     map[string]any{"driver": "noop"},
							"sync":     map[string]any{"driver": "primary", "listen": priAddr},
							"hooks":    []map[string]any{{"driver": "audit"}},
						},
					},
				})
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
	cmd.Flags().StringVarP(&cfgPath, "config", "c", "", "path to YAML or JSON config file")
	cmd.Flags().StringVar(&adapter, "adapter", "", "config adapter (yaml|json)")
	cmd.Flags().StringVar(&listen, "listen", "", "HTTP listen address (default 127.0.0.1:8092)")
	cmd.Flags().StringVar(&dataDir, "data-dir", "", "data directory for SQLite and secret key")
	cmd.Flags().StringVar(&primaryListen, "primary-listen", "", "Hidden Primary DNS listen addr (default 127.0.0.1:5354)")
	cmd.Flags().StringVar(&dnstapListen, "dnstap-listen", "", "Optional dnstap Frame Streams listen addr (Unix socket path or host:port)")
	return cmd
}
