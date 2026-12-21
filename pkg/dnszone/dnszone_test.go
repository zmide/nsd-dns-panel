package dnszone

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func TestCompileZoneProxiedFlatteningAndDNSSEC(t *testing.T) {
	zone := ZoneConfig{
		Name:          "example.com",
		Serial:        NextSerial(0, time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)),
		FlattenMode:   "apex",
		ProxyIPv4Pool: []string{"198.51.100.10", "198.51.100.11"},
		ProxyIPv6Pool: []string{"2001:db8::10"},
	}
	if zone.Serial != 2026122101 {
		t.Fatalf("unexpected serial %d", zone.Serial)
	}

	prio := 10
	records := []Record{
		{ID: "1", Name: "@", Type: "CNAME", Content: "origin-lb.cloud.net", TTL: AutoTTL, FlattenedIPs: []string{"203.0.113.5"}},
		{ID: "2", Name: "api", Type: "A", Content: "10.0.0.5", TTL: AutoTTL, Proxied: true},
		{ID: "3", Name: "mail", Type: "MX", Content: "mail.example.com", Priority: &prio, TTL: 3600},
		{ID: "4", Name: "_sip._tcp", Type: "SRV", DataJSON: `{"priority":10,"weight":60,"port":5060,"target":"sip.example.com"}`, TTL: 300},
		{ID: "5", Name: "@", Type: "CAA", DataJSON: `{"flags":0,"tag":"issue","value":"letsencrypt.org"}`, TTL: 300},
		{ID: "6", Name: "longtxt", Type: "TXT", Content: strings.Repeat("a", 300), TTL: 600},
	}
	for _, r := range records {
		if err := ValidateRecord(zone, r, nil); err != nil {
			t.Fatalf("ValidateRecord %s %s failed: %v", r.Name, r.Type, err)
		}
	}

	ksk, err := GenerateDNSSECKey(zone.Name, "KSK")
	if err != nil {
		t.Fatal(err)
	}
	zsk, err := GenerateDNSSECKey(zone.Name, "ZSK")
	if err != nil {
		t.Fatal(err)
	}
	if ksk.DSRecord == "" || ksk.KeyTag == 0 {
		t.Fatalf("expected valid KSK DS record, got %+v", ksk)
	}

	rrs, err := CompileZone(zone, records, &DNSSECConfig{Enabled: true, KSK: ksk, ZSK: zsk})
	if err != nil {
		t.Fatalf("CompileZone: %v", err)
	}

	var sawProxyV4, sawProxyV6, sawFlattenedApex, sawRRSIG, sawDNSKEY, sawNSEC bool
	for _, rr := range rrs {
		switch v := rr.(type) {
		case *dns.A:
			if v.Hdr.Name == "api.example.com." && v.A.String() == "198.51.100.10" {
				sawProxyV4 = true
			}
			if v.Hdr.Name == "example.com." && v.A.String() == "203.0.113.5" {
				sawFlattenedApex = true
			}
		case *dns.AAAA:
			if v.Hdr.Name == "api.example.com." && v.AAAA.String() == "2001:db8::10" {
				sawProxyV6 = true
			}
		case *dns.RRSIG:
			sawRRSIG = true
		case *dns.DNSKEY:
			sawDNSKEY = true
		case *dns.NSEC:
			sawNSEC = true
		}
	}
	if !sawProxyV4 || !sawProxyV6 || !sawFlattenedApex || !sawRRSIG || !sawDNSKEY || !sawNSEC {
		t.Fatalf("missing compiled features: proxyV4=%v proxyV6=%v flat=%v rrsig=%v dnskey=%v nsec=%v",
			sawProxyV4, sawProxyV6, sawFlattenedApex, sawRRSIG, sawDNSKEY, sawNSEC)
	}

	// Verify BIND export & import preview round-trip.
	bindText := RenderZonefile(zone, rrs[:6], nil)
	preview, err := PreviewBindImport(zone, bindText, nil)
	if err != nil || preview.ToAdd == 0 {
		t.Fatalf("PreviewBindImport failed: %+v err=%v", preview, err)
	}
}

func TestFlattenerChainAndLoopDetection(t *testing.T) {
	f := NewFlattener([]string{"127.0.0.1:53"})
	f.ExchangeFn = func(_ context.Context, m *dns.Msg, _ string) (*dns.Msg, error) {
		resp := new(dns.Msg)
		resp.SetReply(m)
		q := m.Question[0]
		switch q.Name {
		case "alias.example.net.":
			resp.Answer = []dns.RR{&dns.CNAME{
				Hdr:    dns.RR_Header{Name: q.Name, Rrtype: dns.TypeCNAME, Class: dns.ClassINET, Ttl: 120},
				Target: "final.example.net.",
			}}
		case "final.example.net.":
			if q.Qtype == dns.TypeA {
				resp.Answer = []dns.RR{&dns.A{
					Hdr: dns.RR_Header{Name: q.Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 90},
					A:   net.ParseIP("203.0.113.9").To4(),
				}}
			}
		case "loop-a.test.":
			resp.Answer = []dns.RR{&dns.CNAME{Hdr: dns.RR_Header{Name: q.Name, Rrtype: dns.TypeCNAME, Class: dns.ClassINET, Ttl: 60}, Target: "loop-b.test."}}
		case "loop-b.test.":
			resp.Answer = []dns.RR{&dns.CNAME{Hdr: dns.RR_Header{Name: q.Name, Rrtype: dns.TypeCNAME, Class: dns.ClassINET, Ttl: 60}, Target: "loop-a.test."}}
		}
		return resp, nil
	}

	res, err := f.Resolve(context.Background(), "alias.example.net")
	if err != nil || len(res.IPs) != 1 || res.IPs[0] != "203.0.113.9" || res.MinTTL != 90 {
		t.Fatalf("unexpected flatten result: %+v err=%v", res, err)
	}
	if _, err := f.Resolve(context.Background(), "loop-a.test"); err == nil {
		t.Fatal("expected CNAME loop error")
	}
}

func TestIXFRDiffAndCatalogZone(t *testing.T) {
	z := ZoneConfig{Name: "example.com", Serial: 2026122101}
	v1, err := CompileZone(z, []Record{{Name: "www", Type: "A", Content: "1.1.1.1", TTL: 300}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	z.Serial = 2026122102
	v2, err := CompileZone(z, []Record{{Name: "www", Type: "A", Content: "2.2.2.2", TTL: 300}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	del, add := ComputeDiff(v1, v2)
	if len(del) != 1 || len(add) != 1 {
		t.Fatalf("expected 1 del and 1 add, got del=%d add=%d", len(del), len(add))
	}

	cat, err := BuildCatalogZone("catalog.invalid", 2026122102, []CatalogMember{
		{ZoneName: "example.com", Group: "secondary"},
	})
	if err != nil || len(cat) < 5 {
		t.Fatalf("unexpected catalog zone: len=%d err=%v", len(cat), err)
	}
}
