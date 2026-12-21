package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/zmide/nsd-dns-panel/pkg/dnskernel"
)

// Version is set via -ldflags at build time.
var Version = "dev"

func NewRootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:           "nsd-dns",
		Short:         "Cloudflare-style authoritative DNS management platform for NSD",
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	root.AddCommand(
		newServeCmd(),
		newCtlCmd(),
		newSimNSDCmd(),
		newValidateConfigCmd(),
		newAdaptCmd(),
		newListModulesCmd(),
		newVersionCmd(),
	)
	return root
}

func Main() {
	if err := NewRootCommand().Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func detectAdapter(cfgPath, adapter string) string {
	if strings.TrimSpace(adapter) != "" {
		return adapter
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(cfgPath), "."))
	if ext == "yaml" || ext == "yml" {
		return "yaml"
	}
	return "json"
}

func newValidateConfigCmd() *cobra.Command {
	var cfgPath, adapter string
	cmd := &cobra.Command{
		Use:   "validate-config",
		Short: "Validate configuration without starting listeners",
		RunE: func(cmd *cobra.Command, _ []string) error {
			raw, err := os.ReadFile(cfgPath)
			if err != nil {
				return err
			}
			rt, err := dnskernel.Load(raw, dnskernel.WithAdapter(detectAdapter(cfgPath, adapter)))
			if err != nil {
				return err
			}
			if err := rt.Provision(cmd.Context()); err != nil {
				return err
			}
			if err := rt.Validate(); err != nil {
				return err
			}
			_ = rt.Stop(cmd.Context())
			fmt.Println("Configuration is valid.")
			return nil
		},
	}
	cmd.Flags().StringVarP(&cfgPath, "config", "c", "config.example.yaml", "path to config file")
	cmd.Flags().StringVar(&adapter, "adapter", "", "config adapter (yaml|json)")
	return cmd
}

func newAdaptCmd() *cobra.Command {
	var cfgPath, adapter string
	cmd := &cobra.Command{
		Use:   "adapt",
		Short: "Convert a YAML configuration into canonical JSON",
		RunE: func(_ *cobra.Command, _ []string) error {
			raw, err := os.ReadFile(cfgPath)
			if err != nil {
				return err
			}
			out, _, err := dnskernel.AdaptConfig(detectAdapter(cfgPath, adapter), raw, nil)
			if err != nil {
				return err
			}
			var pretty any
			if err := json.Unmarshal(out, &pretty); err == nil {
				enc := json.NewEncoder(os.Stdout)
				enc.SetIndent("", "  ")
				return enc.Encode(pretty)
			}
			_, err = os.Stdout.Write(out)
			return err
		},
	}
	cmd.Flags().StringVarP(&cfgPath, "config", "c", "config.example.yaml", "path to config file")
	cmd.Flags().StringVar(&adapter, "adapter", "", "config adapter")
	return cmd
}

func newListModulesCmd() *cobra.Command {
	var ns string
	cmd := &cobra.Command{
		Use:   "list-modules",
		Short: "List all registered nsd-dns modules",
		Run: func(_ *cobra.Command, _ []string) {
			for _, m := range dnskernel.DefaultRegistry().List(ns) {
				fmt.Println(m.ID)
			}
		},
	}
	cmd.Flags().StringVar(&ns, "namespace", "", "filter by module namespace")
	return cmd
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print version",
		Run: func(_ *cobra.Command, _ []string) {
			fmt.Println(Version)
		},
	}
}
