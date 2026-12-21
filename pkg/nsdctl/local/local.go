package local

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// Tooling wraps optional local NSD utilities (nsd-checkconf, nsd-checkzone, nsd-control start)
// for co-located or sidecar deployments where NSD binaries exist on the same host.
type Tooling struct {
	CheckConfBin  string // defaults to "nsd-checkconf"
	CheckZoneBin  string // defaults to "nsd-checkzone"
	NSDControlBin string // defaults to "nsd-control"
}

// CheckResult captures stdout/stderr and validity from a local NSD utility check.
type CheckResult struct {
	OK     bool   `json:"ok"`
	Output string `json:"output"`
}

func binOrDefault(v, fallback string) string {
	if strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return fallback
}

// CheckConf runs `nsd-checkconf <configPath>` to validate nsd.conf syntax and semantics.
func (t Tooling) CheckConf(ctx context.Context, configPath string) (*CheckResult, error) {
	if strings.TrimSpace(configPath) == "" {
		return nil, errors.New("nsdctl/local: config path is required")
	}
	return runTool(ctx, binOrDefault(t.CheckConfBin, "nsd-checkconf"), configPath)
}

// CheckZone runs `nsd-checkzone <zoneName> <zoneFile>` using NSD's exact zparser engine.
func (t Tooling) CheckZone(ctx context.Context, zoneName, zoneFile string) (*CheckResult, error) {
	if strings.TrimSpace(zoneName) == "" || strings.TrimSpace(zoneFile) == "" {
		return nil, errors.New("nsdctl/local: zoneName and zoneFile are required")
	}
	return runTool(ctx, binOrDefault(t.CheckZoneBin, "nsd-checkzone"), zoneName, zoneFile)
}

// StartServer invokes `nsd-control [-c configPath] start` (which execs nsd(8) locally).
func (t Tooling) StartServer(ctx context.Context, configPath string) (*CheckResult, error) {
	args := []string{}
	if p := strings.TrimSpace(configPath); p != "" {
		args = append(args, "-c", p)
	}
	args = append(args, "start")
	return runTool(ctx, binOrDefault(t.NSDControlBin, "nsd-control"), args...)
}

func runTool(ctx context.Context, bin string, args ...string) (*CheckResult, error) {
	path, err := exec.LookPath(bin)
	if err != nil {
		return nil, fmt.Errorf("nsdctl/local: binary %q not found in PATH: %w", bin, err)
	}
	cmd := exec.CommandContext(ctx, path, args...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err = cmd.Run()
	out := strings.TrimSpace(buf.String())
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return &CheckResult{OK: false, Output: out}, nil
		}
		return nil, fmt.Errorf("nsdctl/local: exec %s: %w", bin, err)
	}
	return &CheckResult{OK: true, Output: out}, nil
}
