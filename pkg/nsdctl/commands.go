package nsdctl

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// Status runs `status` and returns NSD version, verbosity, and ratelimit.
func (c *Client) Status(ctx context.Context) (*ServerStatus, error) {
	out, err := c.Exec(ctx, "status")
	if err != nil {
		return nil, err
	}
	if isErrorOutput(out) {
		return nil, &ControlError{Command: "status", Output: strings.TrimSpace(out)}
	}
	return ParseStatus(out), nil
}

// ServerPID runs `serverpid`.
func (c *Client) ServerPID(ctx context.Context) (int, error) {
	out, err := c.Exec(ctx, "serverpid")
	if err != nil {
		return 0, err
	}
	trimmed := strings.TrimSpace(out)
	if isErrorOutput(trimmed) {
		return 0, &ControlError{Command: "serverpid", Output: trimmed}
	}
	pid, err := strconv.Atoi(trimmed)
	if err != nil {
		return 0, fmt.Errorf("nsdctl: parse serverpid %q: %w", trimmed, err)
	}
	return pid, nil
}

// Stats runs `stats` (NOTE: resets NSD counters!).
func (c *Client) Stats(ctx context.Context) (*StatsReport, error) {
	out, err := c.Exec(ctx, "stats")
	if err != nil {
		return nil, err
	}
	if isErrorOutput(out) {
		return nil, &ControlError{Command: "stats", Output: strings.TrimSpace(out)}
	}
	return ParseStats(out), nil
}

// StatsNoReset runs `stats_noreset` (safe for dashboard polling; does not clear counters).
func (c *Client) StatsNoReset(ctx context.Context) (*StatsReport, error) {
	out, err := c.Exec(ctx, "stats_noreset")
	if err != nil {
		return nil, err
	}
	if isErrorOutput(out) {
		return nil, &ControlError{Command: "stats_noreset", Output: strings.TrimSpace(out)}
	}
	return ParseStats(out), nil
}

// ZoneStatus runs `zonestatus` (all zones if zone == "") or `zonestatus <zone>`.
func (c *Client) ZoneStatus(ctx context.Context, zone string) ([]ZoneStatus, error) {
	args := []string{"zonestatus"}
	if z := strings.TrimSpace(zone); z != "" {
		args = append(args, z)
	}
	out, err := c.Exec(ctx, args...)
	if err != nil {
		return nil, err
	}
	if isErrorOutput(out) {
		return nil, &ControlError{Command: "zonestatus", Output: strings.TrimSpace(out)}
	}
	return ParseZoneStatus(out), nil
}

// AddZone runs `addzone <zone> <pattern>`.
func (c *Client) AddZone(ctx context.Context, zone, pattern string) error {
	out, err := c.Exec(ctx, "addzone", strings.TrimSpace(zone), strings.TrimSpace(pattern))
	if err != nil {
		return err
	}
	return expectOK("addzone", out)
}

// DelZone runs `delzone <zone>`.
func (c *Client) DelZone(ctx context.Context, zone string) error {
	out, err := c.Exec(ctx, "delzone", strings.TrimSpace(zone))
	if err != nil {
		return err
	}
	return expectOK("delzone", out)
}

// ChangeZone runs `changezone <zone> <pattern>`.
func (c *Client) ChangeZone(ctx context.Context, zone, pattern string) error {
	out, err := c.Exec(ctx, "changezone", strings.TrimSpace(zone), strings.TrimSpace(pattern))
	if err != nil {
		return err
	}
	return expectOK("changezone", out)
}

// AddZones runs streaming `addzones` with concurrent response draining.
func (c *Client) AddZones(ctx context.Context, zones []ZoneSpec) (*BatchResult, error) {
	lines := make([]string, 0, len(zones))
	for _, z := range zones {
		lines = append(lines, strings.TrimSpace(z.Zone)+" "+strings.TrimSpace(z.Pattern))
	}
	out, err := c.ExecStream(ctx, "addzones", lines)
	if err != nil {
		return nil, err
	}
	return ParseBatchResult(out, "added:"), nil
}

// DelZones runs streaming `delzones` with concurrent response draining.
func (c *Client) DelZones(ctx context.Context, zones []string) (*BatchResult, error) {
	lines := make([]string, 0, len(zones))
	for _, z := range zones {
		lines = append(lines, strings.TrimSpace(z))
	}
	out, err := c.ExecStream(ctx, "delzones", lines)
	if err != nil {
		return nil, err
	}
	return ParseBatchResult(out, "removed:"), nil
}

// Reload runs `reload [<zone>]`.
func (c *Client) Reload(ctx context.Context, zone string) error {
	args := []string{"reload"}
	if z := strings.TrimSpace(zone); z != "" {
		args = append(args, z)
	}
	out, err := c.Exec(ctx, args...)
	if err != nil {
		return err
	}
	return expectOK("reload", out)
}

// Write runs `write [<zone>]`.
func (c *Client) Write(ctx context.Context, zone string) error {
	args := []string{"write"}
	if z := strings.TrimSpace(zone); z != "" {
		args = append(args, z)
	}
	out, err := c.Exec(ctx, args...)
	if err != nil {
		return err
	}
	return expectOK("write", out)
}

// Notify runs `notify [<zone>]`.
func (c *Client) Notify(ctx context.Context, zone string) error {
	args := []string{"notify"}
	if z := strings.TrimSpace(zone); z != "" {
		args = append(args, z)
	}
	out, err := c.Exec(ctx, args...)
	if err != nil {
		return err
	}
	return expectOK("notify", out)
}

// Transfer runs `transfer [<zone>]`.
func (c *Client) Transfer(ctx context.Context, zone string) error {
	args := []string{"transfer"}
	if z := strings.TrimSpace(zone); z != "" {
		args = append(args, z)
	}
	out, err := c.Exec(ctx, args...)
	if err != nil {
		return err
	}
	return expectOK("transfer", out)
}

// ForceTransfer runs `force_transfer [<zone>]`.
func (c *Client) ForceTransfer(ctx context.Context, zone string) error {
	args := []string{"force_transfer"}
	if z := strings.TrimSpace(zone); z != "" {
		args = append(args, z)
	}
	out, err := c.Exec(ctx, args...)
	if err != nil {
		return err
	}
	return expectOK("force_transfer", out)
}

// Reconfig runs `reconfig` (same as `repattern`).
func (c *Client) Reconfig(ctx context.Context) (string, error) {
	out, err := c.Exec(ctx, "reconfig")
	if err != nil {
		return "", err
	}
	if err := expectOK("reconfig", out); err != nil {
		return out, err
	}
	return out, nil
}

// Repattern runs `repattern`.
func (c *Client) Repattern(ctx context.Context) (string, error) {
	out, err := c.Exec(ctx, "repattern")
	if err != nil {
		return "", err
	}
	if err := expectOK("repattern", out); err != nil {
		return out, err
	}
	return out, nil
}

// LogReopen runs `log_reopen`.
func (c *Client) LogReopen(ctx context.Context) error {
	out, err := c.Exec(ctx, "log_reopen")
	if err != nil {
		return err
	}
	return expectOK("log_reopen", out)
}

// Stop runs `stop`.
func (c *Client) Stop(ctx context.Context) error {
	out, err := c.Exec(ctx, "stop")
	if err != nil {
		return err
	}
	return expectOK("stop", out)
}

// Verbosity reads the current logging verbosity (`verbosity`).
func (c *Client) Verbosity(ctx context.Context) (int, error) {
	out, err := c.Exec(ctx, "verbosity")
	if err != nil {
		return 0, err
	}
	trimmed := strings.TrimSpace(out)
	if isErrorOutput(trimmed) {
		return 0, &ControlError{Command: "verbosity", Output: trimmed}
	}
	fields := strings.Fields(trimmed)
	if len(fields) >= 2 && fields[0] == "verbosity" {
		v, err := strconv.Atoi(fields[1])
		if err != nil {
			return 0, fmt.Errorf("nsdctl: parse verbosity %q: %w", trimmed, err)
		}
		return v, nil
	}
	return 0, fmt.Errorf("nsdctl: unexpected verbosity output %q", trimmed)
}

// SetVerbosity runs `verbosity <level>`.
func (c *Client) SetVerbosity(ctx context.Context, level int) error {
	out, err := c.Exec(ctx, "verbosity", strconv.Itoa(level))
	if err != nil {
		return err
	}
	return expectOK("verbosity", out)
}

// PrintTSIG runs `print_tsig [<key_name>]`.
func (c *Client) PrintTSIG(ctx context.Context, keyName string) ([]TSIGKey, error) {
	args := []string{"print_tsig"}
	if k := strings.TrimSpace(keyName); k != "" {
		args = append(args, k)
	}
	out, err := c.Exec(ctx, args...)
	if err != nil {
		return nil, err
	}
	if isErrorOutput(out) {
		return nil, &ControlError{Command: "print_tsig", Output: strings.TrimSpace(out)}
	}
	return ParseTSIGKeys(out), nil
}

// AddTSIG runs `add_tsig <name> <secret> [algo]` (in-memory in NSD).
func (c *Client) AddTSIG(ctx context.Context, name, secret, algo string) error {
	args := []string{"add_tsig", strings.TrimSpace(name), strings.TrimSpace(secret)}
	if a := strings.TrimSpace(algo); a != "" {
		args = append(args, a)
	}
	out, err := c.Exec(ctx, args...)
	if err != nil {
		return err
	}
	return expectOK("add_tsig", out)
}

// UpdateTSIG runs `update_tsig <name> <secret>` (in-memory in NSD).
func (c *Client) UpdateTSIG(ctx context.Context, name, secret string) error {
	out, err := c.Exec(ctx, "update_tsig", strings.TrimSpace(name), strings.TrimSpace(secret))
	if err != nil {
		return err
	}
	return expectOK("update_tsig", out)
}

// AssocTSIG runs `assoc_tsig <zone> <key_name>`.
func (c *Client) AssocTSIG(ctx context.Context, zone, keyName string) error {
	out, err := c.Exec(ctx, "assoc_tsig", strings.TrimSpace(zone), strings.TrimSpace(keyName))
	if err != nil {
		return err
	}
	return expectOK("assoc_tsig", out)
}

// DelTSIG runs `del_tsig <key_name>`.
func (c *Client) DelTSIG(ctx context.Context, keyName string) error {
	out, err := c.Exec(ctx, "del_tsig", strings.TrimSpace(keyName))
	if err != nil {
		return err
	}
	return expectOK("del_tsig", out)
}

// PrintCookieSecrets runs `print_cookie_secrets`.
func (c *Client) PrintCookieSecrets(ctx context.Context) (*CookieSecretState, error) {
	out, err := c.Exec(ctx, "print_cookie_secrets")
	if err != nil {
		return nil, err
	}
	if isErrorOutput(out) {
		return nil, &ControlError{Command: "print_cookie_secrets", Output: strings.TrimSpace(out)}
	}
	return ParseCookieSecrets(out), nil
}

// AddCookieSecret runs `add_cookie_secret <32-hex-chars>`.
func (c *Client) AddCookieSecret(ctx context.Context, hexSecret string) error {
	out, err := c.Exec(ctx, "add_cookie_secret", strings.TrimSpace(hexSecret))
	if err != nil {
		return err
	}
	return expectOK("add_cookie_secret", out)
}

// ActivateCookieSecret runs `activate_cookie_secret`.
func (c *Client) ActivateCookieSecret(ctx context.Context) error {
	out, err := c.Exec(ctx, "activate_cookie_secret")
	if err != nil {
		return err
	}
	return expectOK("activate_cookie_secret", out)
}

// DropCookieSecret runs `drop_cookie_secret`.
func (c *Client) DropCookieSecret(ctx context.Context) error {
	out, err := c.Exec(ctx, "drop_cookie_secret")
	if err != nil {
		return err
	}
	return expectOK("drop_cookie_secret", out)
}
