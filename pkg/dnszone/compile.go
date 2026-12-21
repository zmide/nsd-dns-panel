package dnszone

import (
	"encoding/json"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"

	"github.com/miekg/dns"
)

type srvData struct {
	Priority uint16 `json:"priority"`
	Weight   uint16 `json:"weight"`
	Port     uint16 `json:"port"`
	Target   string `json:"target"`
}

type caaData struct {
	Flags uint8  `json:"flags"`
	Tag   string `json:"tag"`
	Value string `json:"value"`
}

type tlsaData struct {
	Usage        uint8  `json:"usage"`
	Selector     uint8  `json:"selector"`
	MatchingType uint8  `json:"matchingType"`
	Certificate  string `json:"certificate"`
}

type sshfpData struct {
	Algorithm   uint8  `json:"algorithm"`
	Type        uint8  `json:"type"`
	Fingerprint string `json:"fingerprint"`
}

type svcbData struct {
	Priority uint16 `json:"priority"`
	Target   string `json:"target"`
	Value    string `json:"value"`
}

type dsData struct {
	KeyTag     uint16 `json:"keyTag"`
	Algorithm  uint8  `json:"algorithm"`
	DigestType uint8  `json:"digestType"`
	Digest     string `json:"digest"`
}

type naptrData struct {
	Order       uint16 `json:"order"`
	Preference  uint16 `json:"preference"`
	Flags       string `json:"flags"`
	Service     string `json:"service"`
	Regexp      string `json:"regexp"`
	Replacement string `json:"replacement"`
}

type uriData struct {
	Priority uint16 `json:"priority"`
	Weight   uint16 `json:"weight"`
	Target   string `json:"target"`
}

// BuildRR compiles one logical Record into one or more standard miekg/dns RRs.
func BuildRR(zoneName string, rec Record, ttl uint32) ([]dns.RR, error) {
	fqdn := NormalizeFQDN(rec.Name, zoneName)
	rt := strings.ToUpper(strings.TrimSpace(rec.Type))
	hdr := dns.RR_Header{
		Name:   fqdn,
		Class:  dns.ClassINET,
		Ttl:    ttl,
		Rrtype: dns.StringToType[rt],
	}
	if hdr.Rrtype == 0 {
		return nil, fmt.Errorf("unknown RR type %q", rec.Type)
	}
	content := strings.TrimSpace(rec.Content)

	switch rt {
	case "A":
		ip := net.ParseIP(content)
		if ip == nil || ip.To4() == nil {
			return nil, fmt.Errorf("invalid IPv4 address %q", content)
		}
		return []dns.RR{&dns.A{Hdr: hdr, A: ip.To4()}}, nil

	case "AAAA":
		ip := net.ParseIP(content)
		if ip == nil || ip.To4() != nil {
			return nil, fmt.Errorf("invalid IPv6 address %q", content)
		}
		return []dns.RR{&dns.AAAA{Hdr: hdr, AAAA: ip.To16()}}, nil

	case "CNAME":
		if content == "" {
			return nil, fmt.Errorf("CNAME target is required")
		}
		target := qualifyTarget(content, zoneName)
		if _, ok := dns.IsDomainName(target); !ok {
			return nil, fmt.Errorf("invalid CNAME target %q", content)
		}
		return []dns.RR{&dns.CNAME{Hdr: hdr, Target: target}}, nil

	case "NS":
		if content == "" {
			return nil, fmt.Errorf("NS target is required")
		}
		target := qualifyTarget(content, zoneName)
		return []dns.RR{&dns.NS{Hdr: hdr, Ns: target}}, nil

	case "PTR":
		if content == "" {
			return nil, fmt.Errorf("PTR target is required")
		}
		target := qualifyTarget(content, zoneName)
		return []dns.RR{&dns.PTR{Hdr: hdr, Ptr: target}}, nil

	case "TXT":
		if content == "" {
			return nil, fmt.Errorf("TXT content is required")
		}
		chunks := splitTXTChunks(unquoteIfWrapped(content))
		return []dns.RR{&dns.TXT{Hdr: hdr, Txt: chunks}}, nil

	case "MX":
		pref := uint16(10)
		mxHost := content
		if rec.Priority != nil {
			if *rec.Priority < 0 || *rec.Priority > 65535 {
				return nil, fmt.Errorf("MX priority out of range: %d", *rec.Priority)
			}
			pref = uint16(*rec.Priority)
		} else if fields := strings.Fields(content); len(fields) == 2 {
			if p, err := strconv.Atoi(fields[0]); err == nil && p >= 0 && p <= 65535 {
				pref = uint16(p)
				mxHost = fields[1]
			}
		}
		if mxHost == "" {
			return nil, fmt.Errorf("MX mail server is required")
		}
		return []dns.RR{&dns.MX{Hdr: hdr, Preference: pref, Mx: qualifyTarget(mxHost, zoneName)}}, nil

	case "SRV":
		if rec.DataJSON != "" {
			var d srvData
			if err := json.Unmarshal([]byte(rec.DataJSON), &d); err == nil && d.Target != "" {
				return []dns.RR{&dns.SRV{
					Hdr:      hdr,
					Priority: d.Priority,
					Weight:   d.Weight,
					Port:     d.Port,
					Target:   qualifyTarget(d.Target, zoneName),
				}}, nil
			}
		}
		line := content
		if rec.Priority != nil && len(strings.Fields(content)) == 3 {
			line = fmt.Sprintf("%d %s", *rec.Priority, content)
		}
		return parseSingleRR(fqdn, ttl, rt, line)

	case "CAA":
		if rec.DataJSON != "" {
			var d caaData
			if err := json.Unmarshal([]byte(rec.DataJSON), &d); err == nil && d.Tag != "" {
				return []dns.RR{&dns.CAA{Hdr: hdr, Flag: d.Flags, Tag: d.Tag, Value: d.Value}}, nil
			}
		}
		return parseSingleRR(fqdn, ttl, rt, content)

	case "TLSA":
		if rec.DataJSON != "" {
			var d tlsaData
			if err := json.Unmarshal([]byte(rec.DataJSON), &d); err == nil && d.Certificate != "" {
				return []dns.RR{&dns.TLSA{
					Hdr:          hdr,
					Usage:        d.Usage,
					Selector:     d.Selector,
					MatchingType: d.MatchingType,
					Certificate:  strings.ReplaceAll(d.Certificate, " ", ""),
				}}, nil
			}
		}
		return parseSingleRR(fqdn, ttl, rt, content)

	case "SSHFP":
		if rec.DataJSON != "" {
			var d sshfpData
			if err := json.Unmarshal([]byte(rec.DataJSON), &d); err == nil && d.Fingerprint != "" {
				return []dns.RR{&dns.SSHFP{
					Hdr:         hdr,
					Algorithm:   d.Algorithm,
					Type:        d.Type,
					FingerPrint: strings.ReplaceAll(d.Fingerprint, " ", ""),
				}}, nil
			}
		}
		return parseSingleRR(fqdn, ttl, rt, content)

	case "HTTPS", "SVCB":
		if rec.DataJSON != "" {
			var d svcbData
			if err := json.Unmarshal([]byte(rec.DataJSON), &d); err == nil && d.Target != "" {
				line := strings.TrimSpace(fmt.Sprintf("%d %s %s", d.Priority, d.Target, d.Value))
				return parseSingleRR(fqdn, ttl, rt, line)
			}
		}
		return parseSingleRR(fqdn, ttl, rt, content)

	case "DS":
		if rec.DataJSON != "" {
			var d dsData
			if err := json.Unmarshal([]byte(rec.DataJSON), &d); err == nil && d.Digest != "" {
				return []dns.RR{&dns.DS{
					Hdr:        hdr,
					KeyTag:     d.KeyTag,
					Algorithm:  d.Algorithm,
					DigestType: d.DigestType,
					Digest:     strings.ReplaceAll(d.Digest, " ", ""),
				}}, nil
			}
		}
		return parseSingleRR(fqdn, ttl, rt, content)

	case "NAPTR":
		if rec.DataJSON != "" {
			var d naptrData
			if err := json.Unmarshal([]byte(rec.DataJSON), &d); err == nil {
				repl := d.Replacement
				if repl == "" {
					repl = "."
				} else if repl != "." {
					repl = qualifyTarget(repl, zoneName)
				}
				return []dns.RR{&dns.NAPTR{
					Hdr:         hdr,
					Order:       d.Order,
					Preference:  d.Preference,
					Flags:       d.Flags,
					Service:     d.Service,
					Regexp:      d.Regexp,
					Replacement: repl,
				}}, nil
			}
		}
		return parseSingleRR(fqdn, ttl, rt, content)

	case "URI":
		if rec.DataJSON != "" {
			var d uriData
			if err := json.Unmarshal([]byte(rec.DataJSON), &d); err == nil && d.Target != "" {
				return []dns.RR{&dns.URI{Hdr: hdr, Priority: d.Priority, Weight: d.Weight, Target: d.Target}}, nil
			}
		}
		return parseSingleRR(fqdn, ttl, rt, content)

	default:
		// CERT, LOC, SMIMEA, etc. parsed natively via miekg/dns RFC 1035 parser.
		return parseSingleRR(fqdn, ttl, rt, content)
	}
}

func parseSingleRR(fqdn string, ttl uint32, rt, rdata string) ([]dns.RR, error) {
	if strings.TrimSpace(rdata) == "" {
		return nil, fmt.Errorf("%s record content is required", rt)
	}
	line := fmt.Sprintf("%s %d IN %s %s", fqdn, ttl, rt, rdata)
	rr, err := dns.NewRR(line)
	if err != nil {
		return nil, fmt.Errorf("invalid %s record %q: %w", rt, rdata, err)
	}
	if rr == nil {
		return nil, fmt.Errorf("empty %s record %q", rt, rdata)
	}
	return []dns.RR{rr}, nil
}

func qualifyTarget(target, zoneName string) string {
	t := strings.TrimSpace(target)
	if t == "@" {
		return dns.Fqdn(NormalizeZoneName(zoneName))
	}
	if t == "." {
		return "."
	}
	return dns.Fqdn(t)
}

func unquoteIfWrapped(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
	}
	return s
}

func splitTXTChunks(s string) []string {
	if len(s) <= 255 {
		return []string{s}
	}
	var out []string
	for len(s) > 255 {
		out = append(out, s[:255])
		s = s[255:]
	}
	if len(s) > 0 {
		out = append(out, s)
	}
	return out
}

// CompileZone turns logical Cloudflare-style zone records into a complete, canonical,
// authoritative RRset ready for AXFR/IXFR or BIND zonefile output.
func CompileZone(zone ZoneConfig, records []Record, dnssec *DNSSECConfig) ([]dns.RR, error) {
	z := zone.WithDefaults()
	if err := ValidateZoneName(z.Name); err != nil {
		return nil, err
	}
	zoneFQDN := dns.Fqdn(z.Name)

	soa := &dns.SOA{
		Hdr: dns.RR_Header{
			Name:   zoneFQDN,
			Rrtype: dns.TypeSOA,
			Class:  dns.ClassINET,
			Ttl:    z.SOAMinimum,
		},
		Ns:      dns.Fqdn(z.PrimaryNS),
		Mbox:    EmailToRNAME(z.AdminEmail, z.Name),
		Serial:  z.Serial,
		Refresh: z.SOARefresh,
		Retry:   z.SOARetry,
		Expire:  z.SOAExpire,
		Minttl:  z.SOAMinimum,
	}

	rrs := []dns.RR{soa}
	hasApexNS := false

	for _, rec := range records {
		if rec.Disabled {
			continue
		}
		rt := strings.ToUpper(strings.TrimSpace(rec.Type))
		fqdn := NormalizeFQDN(rec.Name, z.Name)
		isApex := fqdn == zoneFQDN
		ttl := EffectiveTTL(rec.TTL, z.DefaultTTL, rec.Proxied)

		if rt == "NS" && isApex {
			hasApexNS = true
		}

		// 1. Proxied ("Orange Cloud") compilation: emit configured Edge Proxy Pool IPs/CNAME.
		if rec.Proxied && IsProxiable(rt) && !z.Paused {
			proxyRRs := compileProxiedRRs(z, fqdn, isApex, ttl)
			if len(proxyRRs) > 0 {
				rrs = append(rrs, proxyRRs...)
				continue
			}
		}

		// 2. CNAME Flattening (apex or all): emit resolved A/AAAA RRs.
		if rt == "CNAME" && ((isApex && z.FlattenMode != "disabled") || z.FlattenMode == "all") {
			flatRRs := compileFlattenedIPs(fqdn, ttl, rec.FlattenedIPs)
			if len(flatRRs) > 0 {
				rrs = append(rrs, flatRRs...)
				continue
			}
			// If apex CNAME has not resolved IPs yet, do NOT emit illegal apex CNAME (which breaks NSD!).
			if isApex {
				continue
			}
		}

		built, err := BuildRR(z.Name, rec, ttl)
		if err != nil {
			return nil, fmt.Errorf("compile record %s %s: %w", rec.Name, rec.Type, err)
		}
		rrs = append(rrs, built...)
	}

	// Ensure apex NS RRset exists (required by RFC 1034 and NSD).
	if !hasApexNS {
		for _, ns := range z.Nameservers {
			ns = strings.TrimSpace(ns)
			if ns == "" {
				continue
			}
			rrs = append(rrs, &dns.NS{
				Hdr: dns.RR_Header{
					Name:   zoneFQDN,
					Rrtype: dns.TypeNS,
					Class:  dns.ClassINET,
					Ttl:    86400,
				},
				Ns: dns.Fqdn(ns),
			})
		}
	}

	rrs = dedupeAndSortRRs(rrs)

	if dnssec != nil && dnssec.Enabled {
		signed, err := SignZoneRRs(z, rrs, dnssec)
		if err != nil {
			return nil, fmt.Errorf("sign zone %s: %w", z.Name, err)
		}
		rrs = dedupeAndSortRRs(signed)
	}
	return rrs, nil
}

func compileProxiedRRs(z ZoneConfig, fqdn string, isApex bool, ttl uint32) []dns.RR {
	var out []dns.RR
	for _, raw := range z.ProxyIPv4Pool {
		if ip := net.ParseIP(strings.TrimSpace(raw)); ip != nil && ip.To4() != nil {
			out = append(out, &dns.A{
				Hdr: dns.RR_Header{Name: fqdn, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: ttl},
				A:   ip.To4(),
			})
		}
	}
	for _, raw := range z.ProxyIPv6Pool {
		if ip := net.ParseIP(strings.TrimSpace(raw)); ip != nil && ip.To4() == nil {
			out = append(out, &dns.AAAA{
				Hdr:  dns.RR_Header{Name: fqdn, Rrtype: dns.TypeAAAA, Class: dns.ClassINET, Ttl: ttl},
				AAAA: ip.To16(),
			})
		}
	}
	if len(out) == 0 && !isApex && strings.TrimSpace(z.ProxyCNAMETarget) != "" {
		out = append(out, &dns.CNAME{
			Hdr:    dns.RR_Header{Name: fqdn, Rrtype: dns.TypeCNAME, Class: dns.ClassINET, Ttl: ttl},
			Target: dns.Fqdn(strings.TrimSpace(z.ProxyCNAMETarget)),
		})
	}
	return out
}

func compileFlattenedIPs(fqdn string, ttl uint32, ips []string) []dns.RR {
	var out []dns.RR
	for _, raw := range ips {
		ip := net.ParseIP(strings.TrimSpace(raw))
		if ip == nil {
			continue
		}
		if v4 := ip.To4(); v4 != nil {
			out = append(out, &dns.A{
				Hdr: dns.RR_Header{Name: fqdn, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: ttl},
				A:   v4,
			})
		} else {
			out = append(out, &dns.AAAA{
				Hdr:  dns.RR_Header{Name: fqdn, Rrtype: dns.TypeAAAA, Class: dns.ClassINET, Ttl: ttl},
				AAAA: ip.To16(),
			})
		}
	}
	return out
}

func dedupeAndSortRRs(rrs []dns.RR) []dns.RR {
	seen := make(map[string]struct{}, len(rrs))
	out := make([]dns.RR, 0, len(rrs))
	for _, rr := range rrs {
		key := CanonicalRRKey(rr)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, rr)
	}
	slices.SortFunc(out, func(a, b dns.RR) int {
		// SOA always comes first.
		if a.Header().Rrtype == dns.TypeSOA && b.Header().Rrtype != dns.TypeSOA {
			return -1
		}
		if b.Header().Rrtype == dns.TypeSOA && a.Header().Rrtype != dns.TypeSOA {
			return 1
		}
		if c := strings.Compare(strings.ToLower(a.Header().Name), strings.ToLower(b.Header().Name)); c != 0 {
			return c
		}
		if a.Header().Rrtype != b.Header().Rrtype {
			if a.Header().Rrtype < b.Header().Rrtype {
				return -1
			}
			return 1
		}
		return strings.Compare(a.String(), b.String())
	})
	return out
}

// CanonicalRRKey returns a stable deduplication/comparison key for an RR.
func CanonicalRRKey(rr dns.RR) string {
	return strings.ToLower(rr.Header().Name) + "\t" + strconv.Itoa(int(rr.Header().Rrtype)) + "\t" + rr.String()
}
