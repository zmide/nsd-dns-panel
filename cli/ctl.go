package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/zmide/nsd-dns-panel/pkg/nsdctl"
)

func newCtlCmd() *cobra.Command {
	var addr, serverCert, clientCert, clientKey string
	cmd := &cobra.Command{
		Use:   "ctl <command> [args...]",
		Short: "Execute an NSDCT1 remote-control command directly against an NSD daemon",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := nsdctl.Config{Addr: addr}
			if serverCert != "" {
				b, err := os.ReadFile(serverCert)
				if err != nil {
					return err
				}
				cfg.ServerCertPEM = b
			}
			if clientCert != "" {
				b, err := os.ReadFile(clientCert)
				if err != nil {
					return err
				}
				cfg.ClientCertPEM = b
			}
			if clientKey != "" {
				b, err := os.ReadFile(clientKey)
				if err != nil {
					return err
				}
				cfg.ClientKeyPEM = b
			}
			client, err := nsdctl.NewClient(cfg)
			if err != nil {
				return err
			}
			out, err := client.Exec(cmd.Context(), args...)
			if err != nil {
				return err
			}
			fmt.Print(out)
			return nil
		},
	}
	cmd.Flags().StringVarP(&addr, "server", "s", "127.0.0.1:8952", "NSD control address (host:port or /path/to/nsd.sock)")
	cmd.Flags().StringVar(&serverCert, "server-cert", "", "path to nsd_server.pem")
	cmd.Flags().StringVar(&clientCert, "client-cert", "", "path to nsd_control.pem")
	cmd.Flags().StringVar(&clientKey, "client-key", "", "path to nsd_control.key")
	return cmd
}
