package metrics

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/zmide/nsd-dns-panel/pkg/nsdctl"
)

// Client scrapes NSD's built-in Prometheus metrics endpoint (metrics.c, --enable-metrics)
// and translates the exposition into a standard *nsdctl.StatsReport.
type Client struct {
	HTTPClient *http.Client
}

// DefaultClient is a ready-to-use scraper with a 5-second timeout.
var DefaultClient = &Client{
	HTTPClient: &http.Client{Timeout: 5 * time.Second},
}

// Scrape fetches an NSD Prometheus /metrics URL using DefaultClient.
func Scrape(ctx context.Context, rawURL string) (*nsdctl.StatsReport, error) {
	return DefaultClient.Scrape(ctx, rawURL)
}

// Scrape fetches and parses NSD Prometheus text exposition (version 0.0.4).
func (c *Client) Scrape(ctx context.Context, rawURL string) (*nsdctl.StatsReport, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return nil, fmt.Errorf("nsdctl/metrics: metrics URL is required")
	}
	if !strings.HasPrefix(rawURL, "http://") && !strings.HasPrefix(rawURL, "https://") {
		rawURL = "http://" + rawURL
	}
	hc := c.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 5 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("nsdctl/metrics: build request: %w", err)
	}
	req.Header.Set("Accept", "text/plain; version=0.0.4, */*;q=0.1")

	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("nsdctl/metrics: GET %s: %w", rawURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNoContent {
		return nil, fmt.Errorf("nsdctl/metrics: NSD returned 204 No Content (statistics disabled at compile time)")
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("nsdctl/metrics: HTTP %d from %s: %s", resp.StatusCode, rawURL, strings.TrimSpace(string(body)))
	}
	return Parse(resp.Body)
}

// Parse parses NSD's Prometheus exposition text (metrics.c) into *nsdctl.StatsReport.
func Parse(r io.Reader) (*nsdctl.StatsReport, error) {
	rep := &nsdctl.StatsReport{
		Raw:   make(map[string]string),
		Total: newStatBlock(),
		Zones: make(map[string]*nsdctl.StatBlock),
	}

	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	var serverTotal uint64
	hasServerTotal := false

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, labels, valStr, ok := parseSampleLine(line)
		if !ok {
			continue
		}
		rep.Raw[line] = valStr

		// Per-zone metrics: prefix `nsd_zonestats_` with `zone="..."` label (metrics.c:557).
		if strings.HasPrefix(name, "nsd_zonestats_") {
			zone := labels["zone"]
			if zone == "" {
				continue
			}
			val, err := parseUintMetric(valStr)
			if err != nil {
				continue
			}
			zb, exists := rep.Zones[zone]
			if !exists {
				b := newStatBlock()
				zb = &b
				rep.Zones[zone] = zb
			}
			suffix := strings.TrimPrefix(name, "nsd_zonestats_")
			if suffix == "queries_total" {
				zb.TotalQueries = val
			} else {
				applyBlockMetric(zb, suffix, labels, val)
			}
			continue
		}

		if !strings.HasPrefix(name, "nsd_") {
			continue
		}
		suffix := strings.TrimPrefix(name, "nsd_")

		switch suffix {
		case "time_up_seconds_total":
			rep.UptimeSec, _ = strconv.ParseFloat(valStr, 64)
			continue
		case "time_elapsed_seconds":
			rep.ElapsedSec, _ = strconv.ParseFloat(valStr, 64)
			continue
		}

		val, err := parseUintMetric(valStr)
		if err != nil {
			continue
		}

		switch suffix {
		case "queries_total":
			if srvStr, ok := labels["server"]; ok {
				if idx, err := strconv.Atoi(srvStr); err == nil && idx >= 0 {
					for len(rep.ServerQueries) <= idx {
						rep.ServerQueries = append(rep.ServerQueries, 0)
					}
					rep.ServerQueries[idx] = val
					serverTotal += val
					hasServerTotal = true
				}
			} else {
				rep.Total.TotalQueries = val
			}
		case "size_db_on_disk_bytes":
			rep.SizeDBDisk = val
		case "size_db_in_mem_bytes":
			rep.SizeDBMem = val
		case "size_xfrd_in_mem_bytes":
			rep.SizeXfrdMem = val
		case "size_config_on_disk_bytes":
			rep.SizeCfgDisk = val
		case "size_config_in_mem_bytes":
			rep.SizeCfgMem = val
		case "zones_primary":
			rep.ZonePrimary = val
		case "zones_secondary":
			rep.ZoneSecondary = val
		default:
			applyBlockMetric(&rep.Total, suffix, labels, val)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("nsdctl/metrics: scan body: %w", err)
	}

	if rep.Total.TotalQueries == 0 {
		if hasServerTotal {
			rep.Total.TotalQueries = serverTotal
		} else {
			rep.Total.TotalQueries = rep.Total.UDP + rep.Total.UDP6 + rep.Total.TCP + rep.Total.TCP6 + rep.Total.TLS + rep.Total.TLS6
		}
	}
	return rep, nil
}

func newStatBlock() nsdctl.StatBlock {
	return nsdctl.StatBlock{
		QTypes:   make(map[string]uint64),
		Opcodes:  make(map[string]uint64),
		QClasses: make(map[string]uint64),
		RCodes:   make(map[string]uint64),
	}
}

func applyBlockMetric(b *nsdctl.StatBlock, suffix string, labels map[string]string, val uint64) {
	switch suffix {
	case "queries_by_type_total":
		if k := labels["type"]; k != "" {
			b.QTypes[k] = val
		}
	case "queries_by_class_total":
		if k := labels["class"]; k != "" {
			b.QClasses[k] = val
		}
	case "queries_by_opcode_total":
		if k := labels["opcode"]; k != "" {
			b.Opcodes[k] = val
		}
	case "queries_by_rcode_total":
		if k := labels["rcode"]; k != "" {
			b.RCodes[k] = val
		}
	case "queries_by_transport_total":
		switch labels["transport"] {
		case "udp":
			b.UDP = val
		case "udp6":
			b.UDP6 = val
		}
	case "connections_total":
		switch labels["transport"] {
		case "tcp":
			b.TCP = val
		case "tcp6":
			b.TCP6 = val
		case "tls":
			b.TLS = val
		case "tls6":
			b.TLS6 = val
		}
	case "queries_with_edns_total":
		b.EDNS = val
	case "queries_with_edns_failed_total":
		b.EDNSErr = val
	case "xfr_requests_served_total":
		switch labels["xfrtype"] {
		case "AXFR":
			b.RAXFR = val
		case "IXFR":
			b.RIXFR = val
		}
	case "queries_dropped_total":
		b.Dropped = val
	case "queries_rx_failed_total":
		b.RxErr = val
	case "answers_tx_failed_total":
		b.TxErr = val
	case "answers_without_aa_total":
		b.AnswerWoAA = val
	case "answers_truncated_total":
		b.Truncated = val
	}
}

func parseUintMetric(s string) (uint64, error) {
	if u, err := strconv.ParseUint(s, 10, 64); err == nil {
		return u, nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 0 {
		return 0, fmt.Errorf("invalid uint metric %q", s)
	}
	return uint64(f), nil
}

// parseSampleLine parses `metric_name{k="v",k2="v2"} 123 [ts]` or `metric_name 123`.
func parseSampleLine(line string) (name string, labels map[string]string, val string, ok bool) {
	labels = make(map[string]string)
	braceOpen := strings.IndexByte(line, '{')
	spaceIdx := strings.IndexAny(line, " \t")
	if braceOpen > 0 && (spaceIdx < 0 || braceOpen < spaceIdx) {
		name = strings.TrimSpace(line[:braceOpen])
		braceClose := findLabelClose(line, braceOpen+1)
		if braceClose < 0 {
			return "", nil, "", false
		}
		parseLabels(line[braceOpen+1:braceClose], labels)
		rest := strings.TrimSpace(line[braceClose+1:])
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			return "", nil, "", false
		}
		return name, labels, fields[0], true
	}
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return "", nil, "", false
	}
	return fields[0], labels, fields[1], true
}

func findLabelClose(s string, start int) int {
	inQuote := false
	escaped := false
	for i := start; i < len(s); i++ {
		ch := s[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && inQuote {
			escaped = true
			continue
		}
		if ch == '"' {
			inQuote = !inQuote
			continue
		}
		if ch == '}' && !inQuote {
			return i
		}
	}
	return -1
}

func parseLabels(raw string, out map[string]string) {
	i := 0
	for i < len(raw) {
		for i < len(raw) && (raw[i] == ',' || raw[i] == ' ' || raw[i] == '\t') {
			i++
		}
		if i >= len(raw) {
			break
		}
		eq := strings.IndexByte(raw[i:], '=')
		if eq < 0 {
			break
		}
		key := strings.TrimSpace(raw[i : i+eq])
		i += eq + 1
		if i >= len(raw) || raw[i] != '"' {
			break
		}
		i++ // skip opening quote
		var vb strings.Builder
		for i < len(raw) {
			ch := raw[i]
			i++
			if ch == '\\' && i < len(raw) {
				next := raw[i]
				i++
				switch next {
				case 'n':
					vb.WriteByte('\n')
				default:
					vb.WriteByte(next)
				}
				continue
			}
			if ch == '"' {
				break
			}
			vb.WriteByte(ch)
		}
		if key != "" {
			out[key] = vb.String()
		}
	}
}
