package nsdctl

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/semaphore"
)

// Client is a concurrency-safe native Go client for NSD's NSDCT1 protocol.
// Every command uses a short-lived connection (matching remote.c:clean_point)
// bounded by a per-client semaphore below NSD's rc->max_active = 10 limit.
type Client struct {
	transport      Transport
	addr           string
	tlsConfig      *tls.Config
	connectTimeout time.Duration
	commandTimeout time.Duration
	sem            *semaphore.Weighted
}

// NewClient validates cfg and creates a ready-to-use NSD control client.
func NewClient(cfg Config) (*Client, error) {
	addr := strings.TrimSpace(cfg.Addr)
	if addr == "" {
		return nil, errors.New("nsdctl: control address is required")
	}

	tr := cfg.Transport
	if tr == "" {
		if strings.HasPrefix(addr, "/") {
			tr = TransportUnix
		} else {
			tr = TransportTLS
		}
	}

	var tlsCfg *tls.Config
	switch tr {
	case TransportTLS:
		addr = normalizeTLSAddr(addr)
		var err error
		tlsCfg, err = BuildTLSConfig(cfg.ServerCertPEM, cfg.ClientCertPEM, cfg.ClientKeyPEM)
		if err != nil {
			return nil, err
		}
	case TransportUnix:
		addr = strings.TrimPrefix(addr, "unix://")
		if !strings.HasPrefix(addr, "/") {
			return nil, fmt.Errorf("nsdctl: unix socket path must be absolute, got %q", addr)
		}
	default:
		return nil, fmt.Errorf("nsdctl: unsupported transport %q", tr)
	}

	connTimeout := cfg.ConnectTimeout
	if connTimeout <= 0 {
		connTimeout = DefaultConnectTimeout
	}
	cmdTimeout := cfg.CommandTimeout
	if cmdTimeout <= 0 {
		cmdTimeout = DefaultCommandTimeout
	}
	maxConc := cfg.MaxConcurrency
	if maxConc <= 0 {
		maxConc = DefaultMaxConcurrency
	}
	if maxConc > NSDServerMaxActive {
		maxConc = NSDServerMaxActive
	}

	return &Client{
		transport:      tr,
		addr:           addr,
		tlsConfig:      tlsCfg,
		connectTimeout: connTimeout,
		commandTimeout: cmdTimeout,
		sem:            semaphore.NewWeighted(maxConc),
	}, nil
}

func normalizeTLSAddr(addr string) string {
	addr = strings.TrimPrefix(addr, "tls://")
	// Accept NSD's ip@port syntax too.
	if host, port, ok := strings.Cut(addr, "@"); ok {
		return net.JoinHostPort(host, port)
	}
	if _, _, err := net.SplitHostPort(addr); err == nil {
		return addr
	}
	return net.JoinHostPort(strings.Trim(addr, "[]"), strconv.Itoa(DefaultPort))
}

func (c *Client) dial(ctx context.Context) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: c.connectTimeout}
	if c.transport == TransportUnix {
		return dialer.DialContext(ctx, "unix", c.addr)
	}
	tlsDialer := &tls.Dialer{
		NetDialer: dialer,
		Config:    c.tlsConfig.Clone(),
	}
	return tlsDialer.DialContext(ctx, "tcp", c.addr)
}

func (c *Client) effectiveContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); hasDeadline {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, c.commandTimeout)
}

func buildCommandLine(args []string) (string, error) {
	if len(args) == 0 {
		return "", errors.New("nsdctl: empty command")
	}
	cleaned := make([]string, 0, len(args))
	for _, a := range args {
		if strings.ContainsAny(a, "\r\n\x00") {
			return "", fmt.Errorf("nsdctl: command argument contains forbidden control character: %q", a)
		}
		if a == "" {
			continue
		}
		cleaned = append(cleaned, a)
	}
	if len(cleaned) == 0 {
		return "", errors.New("nsdctl: empty command")
	}
	line := strings.Join(cleaned, " ")
	if len(line) > MaxCommandLineBytes {
		return "", fmt.Errorf("nsdctl: command length %d exceeds NSD limit %d bytes", len(line), MaxCommandLineBytes)
	}
	return line, nil
}

// Exec executes a single NSDCT1 command on a fresh connection and returns the raw response.
func (c *Client) Exec(ctx context.Context, args ...string) (string, error) {
	line, err := buildCommandLine(args)
	if err != nil {
		return "", err
	}
	ctx, cancel := c.effectiveContext(ctx)
	defer cancel()

	if err := c.sem.Acquire(ctx, 1); err != nil {
		return "", fmt.Errorf("nsdctl: acquire connection slot: %w", err)
	}
	defer c.sem.Release(1)

	conn, err := c.dial(ctx)
	if err != nil {
		return "", fmt.Errorf("nsdctl: dial %s (%s): %w", c.addr, c.transport, err)
	}
	defer conn.Close()

	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	// Single Write ensures remote.c's single SSL_read(magic, 7) never gets a short read.
	payload := make([]byte, 0, len(ProtocolPrefix)+len(line)+1)
	payload = append(payload, ProtocolPrefix...)
	payload = append(payload, line...)
	payload = append(payload, '\n')

	if err := writeAll(conn, payload); err != nil {
		return "", fmt.Errorf("nsdctl: write command %q: %w", args[0], err)
	}

	resp, err := io.ReadAll(conn)
	if err != nil {
		return "", fmt.Errorf("nsdctl: read response for %q: %w", args[0], err)
	}
	return string(resp), nil
}

// ExecStream executes streaming bulk commands (`addzones` or `delzones`).
// Because NSD writes per-line feedback synchronously inside its read loop
// (remote.c:do_addzones/do_delzones), this method drains responses concurrently
// in a separate goroutine to avoid TCP buffer deadlocks on large batches.
func (c *Client) ExecStream(ctx context.Context, command string, lines []string) (string, error) {
	cmdLine, err := buildCommandLine([]string{command})
	if err != nil {
		return "", err
	}
	for i, l := range lines {
		if strings.ContainsAny(l, "\r\n\x00\x04") {
			return "", fmt.Errorf("nsdctl: stream line %d contains forbidden control character", i)
		}
		if len(l) > MaxStreamLineBytes {
			return "", fmt.Errorf("nsdctl: stream line %d length %d exceeds %d bytes", i, len(l), MaxStreamLineBytes)
		}
	}

	ctx, cancel := c.effectiveContext(ctx)
	defer cancel()

	if err := c.sem.Acquire(ctx, 1); err != nil {
		return "", fmt.Errorf("nsdctl: acquire connection slot: %w", err)
	}
	defer c.sem.Release(1)

	conn, err := c.dial(ctx)
	if err != nil {
		return "", fmt.Errorf("nsdctl: dial %s (%s): %w", c.addr, c.transport, err)
	}
	defer conn.Close()

	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	type readRes struct {
		data []byte
		err  error
	}
	readCh := make(chan readRes, 1)
	go func() {
		data, rerr := io.ReadAll(conn)
		readCh <- readRes{data: data, err: rerr}
	}()

	// Send initial command frame in a single write.
	header := []byte(ProtocolPrefix + cmdLine + "\n")
	if err := writeAll(conn, header); err != nil {
		_ = conn.Close()
		<-readCh
		return "", fmt.Errorf("nsdctl: write stream header: %w", err)
	}

	bw := bufio.NewWriterSize(conn, 16*1024)
	for _, l := range lines {
		if _, err := bw.WriteString(l); err != nil {
			_ = conn.Close()
			<-readCh
			return "", fmt.Errorf("nsdctl: write stream line: %w", err)
		}
		if err := bw.WriteByte('\n'); err != nil {
			_ = conn.Close()
			<-readCh
			return "", fmt.Errorf("nsdctl: write newline: %w", err)
		}
	}
	// Send NSDCT1 EOT marker: 0x04 0x0a (nsd-control.c:470).
	if _, err := bw.Write([]byte{0x04, 0x0a}); err != nil {
		_ = conn.Close()
		<-readCh
		return "", fmt.Errorf("nsdctl: write EOT marker: %w", err)
	}
	if err := bw.Flush(); err != nil {
		_ = conn.Close()
		<-readCh
		return "", fmt.Errorf("nsdctl: flush stream: %w", err)
	}

	res := <-readCh
	if res.err != nil {
		return "", fmt.Errorf("nsdctl: read stream response: %w", res.err)
	}
	return string(res.data), nil
}

func writeAll(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	return nil
}

// isErrorOutput checks all known error/warning response patterns emitted by remote.c,
// including non-standard prefixes ("Error:", "warning ", "invalid cookie secret", etc.).
func isErrorOutput(out string) bool {
	trimmed := strings.TrimSpace(out)
	if trimmed == "" {
		return false
	}
	for _, rawLine := range strings.Split(trimmed, "\n") {
		line := strings.ToLower(strings.TrimSpace(rawLine))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "error") ||
			strings.HasPrefix(line, "warning ") ||
			strings.HasPrefix(line, "invalid ") ||
			strings.HasPrefix(line, "unable to ") ||
			strings.Contains(line, "cookie-secret-file empty") ||
			strings.Contains(line, "does not exist, nothing to be deleted") {
			return true
		}
	}
	return false
}

func expectOK(cmd, out string) error {
	trimmed := strings.TrimSpace(out)
	if trimmed == "" {
		return &ControlError{Command: cmd, Output: "empty response from NSD"}
	}
	if isErrorOutput(trimmed) {
		return &ControlError{Command: cmd, Output: trimmed}
	}
	lines := strings.Split(trimmed, "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	if last == "ok" || strings.HasPrefix(last, "ok,") {
		return nil
	}
	// Accept idempotent addzone: "zone <name> already exists\nok"
	if bytes.Contains([]byte(trimmed), []byte("\nok")) {
		return nil
	}
	return &ControlError{Command: cmd, Output: trimmed}
}
