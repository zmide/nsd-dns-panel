package dnszone

import (
	"fmt"
	"strings"
	"time"

	"github.com/miekg/dns"
)

// AutoTTL is Cloudflare's sentinel TTL value meaning "Automatic TTL".
const (
	AutoTTL           = 1
	DefaultEffective  = 300
	ProxiedDefaultTTL = 300
)

// SupportedRecordTypes lists all 19 Cloudflare-aligned DNS record types supported by nsd-dns-panel.
var SupportedRecordTypes = []string{
	"A", "AAAA", "CNAME", "TXT", "MX", "NS", "SRV", "CAA", "PTR",
	"HTTPS", "SVCB", "TLSA", "SSHFP", "NAPTR", "DS", "URI", "CERT", "LOC", "SMIMEA",
}

var supportedTypeSet = func() map[string]struct{} {
	m := make(map[string]struct{}, len(SupportedRecordTypes))
	for _, t := range SupportedRecordTypes {
		m[t] = struct{}{}
	}
	return m
}()

// IsSupportedType reports whether rt is a supported DNS RR type mnemonic.
func IsSupportedType(rt string) bool {
	_, ok := supportedTypeSet[strings.ToUpper(strings.TrimSpace(rt))]
	return ok
}

// IsProxiable reports whether a record type supports Cloudflare-style Proxied ("Orange Cloud") mode.
func IsProxiable(rt string) bool {
	switch strings.ToUpper(strings.TrimSpace(rt)) {
	case "A", "AAAA", "CNAME":
		return true
	default:
		return false
	}
}

// ZoneConfig defines the authoritative zone settings used during validation and compilation.
type ZoneConfig struct {
	Name             string
	PrimaryNS        string
	AdminEmail       string
	Serial           uint32
	SOARefresh       uint32
	SOARetry         uint32
	SOAExpire        uint32
	SOAMinimum       uint32
	DefaultTTL       uint32
	FlattenMode      string // "disabled", "apex", "all"
	ProxyIPv4Pool    []string
	ProxyIPv6Pool    []string
	ProxyCNAMETarget string
	Nameservers      []string
	Paused           bool
}

// Record represents a logical Cloudflare-style DNS record stored in the control plane.
type Record struct {
	ID           string
	Name         string // "@" or relative label or FQDN
	Type         string
	Content      string
	TTL          uint32 // 1 = Auto
	Proxied      bool
	Priority     *int
	DataJSON     string // optional structured fields for SRV/CAA/HTTPS/SVCB/TLSA/SSHFP/NAPTR/DS/URI/CERT
	Comment      string
	Tags         []string
	Disabled     bool
	FlattenedIPs []string // cached A/AAAA targets resolved by CNAME Flattener
}

// NormalizeZoneName returns a canonical lowercase zone name without trailing dot.
func NormalizeZoneName(name string) string {
	n := strings.TrimSpace(strings.ToLower(name))
	n = strings.TrimSuffix(n, ".")
	return n
}

// NormalizeFQDN expands a record name ("@", "www", "www.example.com", "www.example.com.")
// into a canonical lowercase FQDN with trailing dot.
func NormalizeFQDN(name, zone string) string {
	z := NormalizeZoneName(zone)
	n := strings.TrimSpace(strings.ToLower(name))
	if n == "" || n == "@" || n == z || n == z+"." {
		return dns.Fqdn(z)
	}
	if strings.HasSuffix(n, ".") {
		return n
	}
	if strings.HasSuffix(n, "."+z) {
		return dns.Fqdn(n)
	}
	return dns.Fqdn(n + "." + z)
}

// RelativeName converts an FQDN or record name to Cloudflare's concise display name ("@" for apex).
func RelativeName(name, zone string) string {
	z := NormalizeZoneName(zone)
	fqdn := strings.TrimSuffix(NormalizeFQDN(name, z), ".")
	if fqdn == z {
		return "@"
	}
	return strings.TrimSuffix(fqdn, "."+z)
}

// EmailToRNAME converts "admin@example.com" or "hostmaster.example.com." into a DNS RNAME FQDN.
func EmailToRNAME(email, zone string) string {
	e := strings.TrimSpace(strings.ToLower(email))
	if e == "" {
		return dns.Fqdn("hostmaster." + NormalizeZoneName(zone))
	}
	if local, domain, ok := strings.Cut(e, "@"); ok {
		local = strings.ReplaceAll(local, ".", `\.`)
		return dns.Fqdn(local + "." + strings.TrimSuffix(domain, "."))
	}
	return dns.Fqdn(e)
}

// NextSerial computes the next monotonically increasing SOA serial using YYYYMMDDnn format.
func NextSerial(current uint32, now time.Time) uint32 {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	base := uint32(now.UTC().Year()*1000000 + int(now.UTC().Month())*10000 + now.UTC().Day()*100 + 1)
	if current >= base {
		return current + 1
	}
	return base
}

// EffectiveTTL resolves AutoTTL (1) to a concrete authoritative TTL in seconds.
func EffectiveTTL(ttl uint32, zoneDefault uint32, proxied bool) uint32 {
	if proxied {
		return ProxiedDefaultTTL
	}
	if ttl == 0 || ttl == AutoTTL {
		if zoneDefault > 1 {
			return zoneDefault
		}
		return DefaultEffective
	}
	return ttl
}

// ApplyDefaults fills standard Cloudflare-aligned SOA/TTL defaults on a copy of ZoneConfig.
func (z ZoneConfig) WithDefaults() ZoneConfig {
	out := z
	out.Name = NormalizeZoneName(out.Name)
	if out.PrimaryNS == "" {
		if len(out.Nameservers) > 0 {
			out.PrimaryNS = out.Nameservers[0]
		} else {
			out.PrimaryNS = "ns1." + out.Name
		}
	}
	if out.AdminEmail == "" {
		out.AdminEmail = "hostmaster@" + out.Name
	}
	if out.SOARefresh == 0 {
		out.SOARefresh = 10000
	}
	if out.SOARetry == 0 {
		out.SOARetry = 2400
	}
	if out.SOAExpire == 0 {
		out.SOAExpire = 604800
	}
	if out.SOAMinimum == 0 {
		out.SOAMinimum = 1800
	}
	if out.DefaultTTL == 0 {
		out.DefaultTTL = DefaultEffective
	}
	if out.FlattenMode == "" {
		out.FlattenMode = "apex"
	}
	if len(out.Nameservers) == 0 {
		out.Nameservers = []string{"ns1." + out.Name, "ns2." + out.Name}
	}
	return out
}

func (r Record) Summary(zone ZoneConfig) string {
	fqdn := strings.TrimSuffix(NormalizeFQDN(r.Name, zone.Name), ".")
	rt := strings.ToUpper(strings.TrimSpace(r.Type))
	if r.Proxied && IsProxiable(rt) {
		target := "Edge Proxy"
		if len(zone.ProxyIPv4Pool) > 0 {
			target = fmt.Sprintf("Edge Proxy (%s)", strings.Join(zone.ProxyIPv4Pool, ", "))
		} else if zone.ProxyCNAMETarget != "" {
			target = fmt.Sprintf("Edge Proxy (%s)", zone.ProxyCNAMETarget)
		}
		return fmt.Sprintf("%s points to %s and has its traffic proxied via %s.", fqdn, r.Content, target)
	}
	if rt == "CNAME" && RelativeName(r.Name, zone.Name) == "@" && zone.FlattenMode != "disabled" {
		return fmt.Sprintf("%s is an alias of %s (CNAME Flattening at apex enabled).", fqdn, r.Content)
	}
	return fmt.Sprintf("%s (%s) resolves to %s (DNS only).", fqdn, rt, r.Content)
}
