package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/zmide/nsd-dns-panel/internal/nsdsim"
)

func newSimNSDCmd() *cobra.Command {
	var controlAddr, dnsAddr, primaryAddr, metricsAddr, dnstapTarget, certDir, tsigName, tsigSecret, zonesDir string
	cmd := &cobra.Command{
		Use:   "sim-nsd",
		Short: "Run a local TLS 1.3 NSDCT1 + authoritative DNS NSD protocol simulator for testing/demo",
		RunE: func(_ *cobra.Command, _ []string) error {
			certs, err := nsdsim.GenerateCerts()
			if err != nil {
				return err
			}
			if certDir != "" {
				if err := os.MkdirAll(certDir, 0o700); err != nil {
					return err
				}
				_ = os.WriteFile(filepath.Join(certDir, "nsd_server.pem"), certs.ServerCertPEM, 0o644)
				_ = os.WriteFile(filepath.Join(certDir, "nsd_server.key"), certs.ServerKeyPEM, 0o600)
				_ = os.WriteFile(filepath.Join(certDir, "nsd_control.pem"), certs.ClientCertPEM, 0o644)
				_ = os.WriteFile(filepath.Join(certDir, "nsd_control.key"), certs.ClientKeyPEM, 0o600)
			}
			sim, err := nsdsim.Start(nsdsim.Config{
				ControlAddr:  controlAddr,
				DNSAddr:      dnsAddr,
				PrimaryAddr:  primaryAddr,
				MetricsAddr:  metricsAddr,
				DnstapTarget: dnstapTarget,
				TSIGKeyName:  tsigName,
				TSIGSecret:   tsigSecret,
				ZonesDir:     zonesDir,
				Certs:        certs,
			})
			if err != nil {
				return err
			}
			fmt.Printf("NSD simulator listening:\n  NSDCT1 mTLS: %s\n  Auth DNS:    %s\n  Primary XFR: %s\n  Metrics:     %s\n  dnstap:      %s\n  Cert Dir:    %s\n",
				sim.ControlAddr(), sim.DNSAddr(), primaryAddr, sim.MetricsAddr(), dnstapTarget, certDir)

			ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()
			<-ctx.Done()
			sim.Stop(context.Background())
			return nil
		},
	}
	cmd.Flags().StringVar(&controlAddr, "control-addr", "127.0.0.1:18952", "NSDCT1 mTLS listen address")
	cmd.Flags().StringVar(&dnsAddr, "dns-addr", "127.0.0.1:15353", "Authoritative UDP/TCP DNS listen address")
	cmd.Flags().StringVar(&primaryAddr, "primary-addr", "127.0.0.1:5354", "Upstream Hidden Primary address for AXFR/IXFR")
	cmd.Flags().StringVar(&metricsAddr, "metrics-addr", "", "Optional Prometheus /metrics HTTP listen address")
	cmd.Flags().StringVar(&dnstapTarget, "dnstap-target", "", "Optional dnstap collector target (Unix socket path or host:port)")
	cmd.Flags().StringVar(&certDir, "cert-dir", "./data/sim-certs", "Directory to export generated mTLS PEM files")
	cmd.Flags().StringVar(&tsigName, "tsig-name", "", "Optional TSIG key name for AXFR/IXFR authentication")
	cmd.Flags().StringVar(&tsigSecret, "tsig-secret", "", "Optional TSIG base64 secret")
	cmd.Flags().StringVar(&zonesDir, "zones-dir", "", "Optional directory for zonefile reload mode")
	return cmd
}
