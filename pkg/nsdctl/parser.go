package nsdctl

import (
	"regexp"
	"strconv"
	"strings"
)

// ParseStatus parses the output of `status`.
func ParseStatus(raw string) *ServerStatus {
	st := &ServerStatus{Raw: raw}
	for _, line := range strings.Split(raw, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		switch k {
		case "version":
			st.Version = v
		case "verbosity":
			st.Verbosity, _ = strconv.Atoi(v)
		case "ratelimit":
			st.Ratelimit, _ = strconv.Atoi(v)
		}
	}
	return st
}

var (
	reCatalogInfo = regexp.MustCompile(`^(consumer|producer)(?:\s+\(serial:\s*(\d+),\s*#\s*members:\s*(\d+)\))?`)
	reSerialSince = regexp.MustCompile(`^"?(\d+)\s+since\s+([^"]+)"?$`)
	reTSIGLine    = regexp.MustCompile(`^key:\s+name:\s+"([^"]+)"\s+secret:\s+"([^"]*)"\s+algorithm:\s+(\S+)`)
)

// ParseZoneStatus parses the indented output of `zonestatus [<zone>]`.
func ParseZoneStatus(raw string) []ZoneStatus {
	var out []ZoneStatus
	var cur *ZoneStatus
	flush := func() {
		if cur != nil {
			if cur.Role == "" {
				if cur.State == "primary" {
					cur.Role = "primary"
				} else {
					cur.Role = "secondary"
				}
			}
			out = append(out, *cur)
			cur = nil
		}
	}

	for _, line := range strings.Split(raw, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if strings.HasPrefix(line, "zone:") {
			flush()
			cur = &ZoneStatus{
				Zone: strings.TrimSpace(strings.TrimPrefix(line, "zone:")),
			}
			continue
		}
		if cur == nil {
			continue
		}
		k, v, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		unquoted := strings.Trim(v, `"`)
		switch k {
		case "pattern":
			cur.Pattern = unquoted
		case "state":
			cur.State = unquoted
			if unquoted == "primary" {
				cur.Role = "primary"
			} else {
				cur.Role = "secondary"
			}
		case "served-serial":
			cur.ServedSerial, cur.ServedSince = parseSOAValue(v)
		case "commit-serial":
			cur.CommitSerial, cur.CommitSince = parseSOAValue(v)
		case "notified-serial":
			cur.NotifiedSerial, cur.NotifiedSince = parseSOAValue(v)
		case "wait":
			cur.Wait = unquoted
		case "transfer":
			cur.Transfer = unquoted
		case "notify":
			cur.Notify = unquoted
		case "catalog":
			if m := reCatalogInfo.FindStringSubmatch(v); len(m) > 0 {
				cur.CatalogRole = m[1]
				if m[2] != "" {
					if s, err := strconv.ParseUint(m[2], 10, 32); err == nil {
						cur.CatalogSerial = uint32(s)
					}
				}
				if m[3] != "" {
					cur.CatalogMembers, _ = strconv.Atoi(m[3])
				}
			}
		case "catalog-invalid":
			cur.CatalogInvalid = unquoted
		case "catalog-member-id":
			cur.CatalogMemberID = unquoted
		}
	}
	flush()
	return out
}

func parseSOAValue(v string) (uint32, string) {
	v = strings.TrimSpace(v)
	if v == "" || v == "none" {
		return 0, ""
	}
	if m := reSerialSince.FindStringSubmatch(v); len(m) == 3 {
		s, _ := strconv.ParseUint(m[1], 10, 32)
		return uint32(s), strings.TrimSpace(m[2])
	}
	s, _ := strconv.ParseUint(strings.Trim(v, `"`), 10, 32)
	return uint32(s), ""
}

func newStatBlock() *StatBlock {
	return &StatBlock{
		QTypes:   make(map[string]uint64),
		Opcodes:  make(map[string]uint64),
		QClasses: make(map[string]uint64),
		RCodes:   make(map[string]uint64),
	}
}

// ParseStats parses `stats` / `stats_noreset` key=value output, including per-zone `zonestats`.
func ParseStats(raw string) *StatsReport {
	rep := &StatsReport{
		Raw:   make(map[string]string),
		Total: *newStatBlock(),
		Zones: make(map[string]*StatBlock),
	}

	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		rep.Raw[k] = v

		if strings.HasPrefix(k, "server") && strings.HasSuffix(k, ".queries") {
			idxStr := strings.TrimSuffix(strings.TrimPrefix(k, "server"), ".queries")
			if idx, err := strconv.Atoi(idxStr); err == nil && idx >= 0 {
				val, _ := strconv.ParseUint(v, 10, 64)
				for len(rep.ServerQueries) <= idx {
					rep.ServerQueries = append(rep.ServerQueries, 0)
				}
				rep.ServerQueries[idx] = val
				continue
			}
		}

		switch k {
		case "time.boot":
			rep.UptimeSec, _ = strconv.ParseFloat(v, 64)
			continue
		case "time.elapsed":
			rep.ElapsedSec, _ = strconv.ParseFloat(v, 64)
			continue
		case "size.db.disk":
			rep.SizeDBDisk, _ = strconv.ParseUint(v, 10, 64)
			continue
		case "size.db.mem":
			rep.SizeDBMem, _ = strconv.ParseUint(v, 10, 64)
			continue
		case "size.xfrd.mem":
			rep.SizeXfrdMem, _ = strconv.ParseUint(v, 10, 64)
			continue
		case "size.config.disk":
			rep.SizeCfgDisk, _ = strconv.ParseUint(v, 10, 64)
			continue
		case "size.config.mem":
			rep.SizeCfgMem, _ = strconv.ParseUint(v, 10, 64)
			continue
		case "zone.primary", "zone.master":
			rep.ZonePrimary, _ = strconv.ParseUint(v, 10, 64)
			continue
		case "zone.secondary", "zone.slave":
			rep.ZoneSecondary, _ = strconv.ParseUint(v, 10, 64)
			continue
		}

		val, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			continue
		}
		if strings.HasPrefix(k, "num.") {
			applyStatMetric(&rep.Total, k, val)
			continue
		}
		// Per-zone stats format (remote.c:3209): "<zonestatname>.num.<metric>=<val>"
		if idx := strings.Index(k, ".num."); idx > 0 {
			zoneKey := k[:idx]
			metric := k[idx+1:]
			zb, exists := rep.Zones[zoneKey]
			if !exists {
				zb = newStatBlock()
				rep.Zones[zoneKey] = zb
			}
			applyStatMetric(zb, metric, val)
		}
	}
	return rep
}

func applyStatMetric(b *StatBlock, metric string, val uint64) {
	switch {
	case metric == "num.queries":
		b.TotalQueries = val
	case strings.HasPrefix(metric, "num.type."):
		b.QTypes[strings.TrimPrefix(metric, "num.type.")] = val
	case strings.HasPrefix(metric, "num.opcode."):
		b.Opcodes[strings.TrimPrefix(metric, "num.opcode.")] = val
	case strings.HasPrefix(metric, "num.class."):
		b.QClasses[strings.TrimPrefix(metric, "num.class.")] = val
	case strings.HasPrefix(metric, "num.rcode."):
		b.RCodes[strings.TrimPrefix(metric, "num.rcode.")] = val
	case metric == "num.edns":
		b.EDNS = val
	case metric == "num.ednserr":
		b.EDNSErr = val
	case metric == "num.udp":
		b.UDP = val
	case metric == "num.udp6":
		b.UDP6 = val
	case metric == "num.tcp":
		b.TCP = val
	case metric == "num.tcp6":
		b.TCP6 = val
	case metric == "num.tls":
		b.TLS = val
	case metric == "num.tls6":
		b.TLS6 = val
	case metric == "num.answer_wo_aa":
		b.AnswerWoAA = val
	case metric == "num.rxerr":
		b.RxErr = val
	case metric == "num.txerr":
		b.TxErr = val
	case metric == "num.raxfr":
		b.RAXFR = val
	case metric == "num.rixfr":
		b.RIXFR = val
	case metric == "num.truncated":
		b.Truncated = val
	case metric == "num.dropped":
		b.Dropped = val
	}
}

// ParseTSIGKeys parses `print_tsig` output lines.
func ParseTSIGKeys(raw string) []TSIGKey {
	var keys []TSIGKey
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if m := reTSIGLine.FindStringSubmatch(line); len(m) == 4 {
			keys = append(keys, TSIGKey{
				Name:      m[1],
				Secret:    m[2],
				Algorithm: m[3],
			})
		}
	}
	return keys
}

// ParseCookieSecrets parses `print_cookie_secrets` output.
func ParseCookieSecrets(raw string) *CookieSecretState {
	st := &CookieSecretState{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"`)
		if k == "source" {
			st.Source = v
			continue
		}
		st.Secrets = append(st.Secrets, CookieSecret{
			Status: k,
			Secret: v,
		})
	}
	return st
}

// ParseBatchResult parses the per-line echo output of `addzones` / `delzones`.
func ParseBatchResult(raw, successPrefix string) *BatchResult {
	res := &BatchResult{Raw: raw}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		switch {
		case strings.HasPrefix(line, successPrefix):
			res.Succeeded = append(res.Succeeded, strings.TrimSpace(strings.TrimPrefix(line, successPrefix)))
		case strings.HasPrefix(line, "added ") && strings.HasSuffix(line, " zones"):
			n := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(line, "added "), " zones"))
			res.ReportedCount, _ = strconv.Atoi(n)
		case strings.HasPrefix(line, "deleted ") && strings.HasSuffix(line, " zones"):
			n := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(line, "deleted "), " zones"))
			res.ReportedCount, _ = strconv.Atoi(n)
		default:
			if isErrorOutput(line) {
				res.Errors = append(res.Errors, line)
			}
		}
	}
	return res
}
