package dnszone

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/miekg/dns"
)

// CatalogMember represents one member zone inside an RFC 9432 Catalog Zone v2.
type CatalogMember struct {
	MemberID string // optional; derived deterministically from ZoneName if empty
	ZoneName string
	Group    string // maps to NSD pattern via catalog-group-pattern
}

// BuildCatalogZone builds an RFC 9432 version "2" catalog zone compatible with NSD 4.9+ catalog consumers.
func BuildCatalogZone(catalogZone string, serial uint32, members []CatalogMember) ([]dns.RR, error) {
	if err := ValidateZoneName(catalogZone); err != nil {
		return nil, err
	}
	catFQDN := dns.Fqdn(NormalizeZoneName(catalogZone))
	rrs := []dns.RR{
		&dns.SOA{
			Hdr: dns.RR_Header{
				Name:   catFQDN,
				Rrtype: dns.TypeSOA,
				Class:  dns.ClassINET,
				Ttl:    0,
			},
			Ns:      "invalid.",
			Mbox:    "invalid.",
			Serial:  serial,
			Refresh: 3600,
			Retry:   600,
			Expire:  2147483646,
			Minttl:  0,
		},
		&dns.NS{
			Hdr: dns.RR_Header{
				Name:   catFQDN,
				Rrtype: dns.TypeNS,
				Class:  dns.ClassINET,
				Ttl:    0,
			},
			Ns: "invalid.",
		},
		&dns.TXT{
			Hdr: dns.RR_Header{
				Name:   "version." + catFQDN,
				Rrtype: dns.TypeTXT,
				Class:  dns.ClassINET,
				Ttl:    0,
			},
			Txt: []string{"2"},
		},
	}

	for _, m := range members {
		zn := NormalizeZoneName(m.ZoneName)
		if zn == "" {
			continue
		}
		id := strings.TrimSpace(m.MemberID)
		if id == "" {
			sum := sha256.Sum256([]byte(zn))
			id = hex.EncodeToString(sum[:8])
		}
		memberOwner := id + ".zones." + catFQDN
		rrs = append(rrs, &dns.PTR{
			Hdr: dns.RR_Header{
				Name:   memberOwner,
				Rrtype: dns.TypePTR,
				Class:  dns.ClassINET,
				Ttl:    0,
			},
			Ptr: dns.Fqdn(zn),
		})
		if grp := strings.TrimSpace(m.Group); grp != "" {
			rrs = append(rrs, &dns.TXT{
				Hdr: dns.RR_Header{
					Name:   "group." + memberOwner,
					Rrtype: dns.TypeTXT,
					Class:  dns.ClassINET,
					Ttl:    0,
				},
				Txt: []string{grp},
			})
		}
	}
	return dedupeAndSortRRs(rrs), nil
}
