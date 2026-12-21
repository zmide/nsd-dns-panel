package dnszone

import (
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/miekg/dns"
)

// ValidateZoneName validates that name is a legal DNS zone domain name.
func ValidateZoneName(name string) error {
	n := NormalizeZoneName(name)
	if n == "" {
		return errors.New("zone name is required")
	}
	if strings.Contains(n, " ") || strings.Contains(n, "*") {
		return fmt.Errorf("invalid zone name %q", name)
	}
	if _, ok := dns.IsDomainName(n); !ok {
		return fmt.Errorf("invalid DNS domain name %q", name)
	}
	return nil
}

// ValidateRecord performs RFC syntax and semantic validation (including CNAME exclusivity
// and apex CNAME flattening rules) against the zone's existing records.
func ValidateRecord(zone ZoneConfig, rec Record, existing []Record) error {
	z := zone.WithDefaults()
	if err := ValidateZoneName(z.Name); err != nil {
		return err
	}
	rt := strings.ToUpper(strings.TrimSpace(rec.Type))
	if !IsSupportedType(rt) {
		return fmt.Errorf("unsupported record type %q", rec.Type)
	}
	if rec.TTL != 0 && rec.TTL != AutoTTL && (rec.TTL < 1 || rec.TTL > 86400*7) {
		return fmt.Errorf("TTL must be 1 (Auto) or between 1 and 604800 seconds, got %d", rec.TTL)
	}
	if rec.Proxied && !IsProxiable(rt) {
		return fmt.Errorf("record type %s cannot be proxied (only A, AAAA, and CNAME support Proxied mode)", rt)
	}

	fqdn := NormalizeFQDN(rec.Name, z.Name)
	zoneFQDN := dns.Fqdn(z.Name)
	if fqdn != zoneFQDN && !strings.HasSuffix(fqdn, "."+zoneFQDN) {
		return fmt.Errorf("record name %q is outside zone %q", rec.Name, z.Name)
	}

	// Validate concrete RDATA by compiling to miekg/dns RRs.
	rec.Type = rt
	if _, err := BuildRR(z.Name, rec, EffectiveTTL(rec.TTL, z.DefaultTTL, rec.Proxied)); err != nil {
		return err
	}

	// Validate proxy pool IPs if configured.
	for _, ip := range z.ProxyIPv4Pool {
		parsed := net.ParseIP(strings.TrimSpace(ip))
		if parsed == nil || parsed.To4() == nil {
			return fmt.Errorf("invalid proxy IPv4 pool address %q", ip)
		}
	}
	for _, ip := range z.ProxyIPv6Pool {
		parsed := net.ParseIP(strings.TrimSpace(ip))
		if parsed == nil || parsed.To4() != nil {
			return fmt.Errorf("invalid proxy IPv6 pool address %q", ip)
		}
	}

	isApex := fqdn == zoneFQDN
	if rt == "CNAME" && isApex && z.FlattenMode == "disabled" {
		return errors.New("CNAME at zone apex (@) requires CNAME Flattening to be enabled (RFC 1034)")
	}

	// Check CNAME exclusivity conflicts against enabled records at the same FQDN.
	if !rec.Disabled {
		for _, other := range existing {
			if other.Disabled || (rec.ID != "" && other.ID == rec.ID) {
				continue
			}
			if NormalizeFQDN(other.Name, z.Name) != fqdn {
				continue
			}
			otherType := strings.ToUpper(strings.TrimSpace(other.Type))
			if rt == "CNAME" && otherType == "CNAME" {
				return fmt.Errorf("a CNAME record already exists for %s", RelativeName(rec.Name, z.Name))
			}
			// If CNAME is flattened (either apex or all), it emits A/AAAA and can coexist with NS/TXT/MX at apex.
			flattenedCNAME := (rt == "CNAME" && ((isApex && z.FlattenMode != "disabled") || z.FlattenMode == "all")) ||
				(otherType == "CNAME" && ((isApex && z.FlattenMode != "disabled") || z.FlattenMode == "all"))
			if !flattenedCNAME && (rt == "CNAME" || otherType == "CNAME") {
				return fmt.Errorf("CNAME record for %s conflicts with existing %s record (RFC 1034)", RelativeName(rec.Name, z.Name), otherType)
			}
		}
	}
	return nil
}
