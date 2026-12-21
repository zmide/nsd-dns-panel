package primary

import (
	"context"
	"encoding/base64"
	"testing"
	"time"

	"github.com/miekg/dns"
	"github.com/zmide/nsd-dns-panel/pkg/dnszone"
	"github.com/zmide/nsd-dns-panel/pkg/syncer"
)

func TestHiddenPrimaryAXFRIXFRAndTSIG(t *testing.T) {
	drv := &Driver{Listen: "127.0.0.1:0", CatalogZone: "catalog.invalid"}
	ctx := context.Background()
	if err := drv.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer drv.Stop(ctx)

	secret := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	drv.RegisterTSIG("sync-key.", secret)

	// Publish serial 1
	z1 := dnszone.ZoneConfig{Name: "example.com", Serial: 2026122101}
	rrs1, err := dnszone.CompileZone(z1, []dnszone.Record{
		{Name: "www", Type: "A", Content: "198.51.100.1", TTL: 300},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	drv.SetZone(syncer.PublishedZone{Zone: z1, NewSerial: z1.Serial, CompiledRRs: rrs1})

	// Test AXFR with TSIG
	tr := &dns.Transfer{TsigSecret: map[string]string{"sync-key.": secret}}
	axfrMsg := new(dns.Msg)
	axfrMsg.SetAxfr("example.com.")
	axfrMsg.SetTsig("sync-key.", dns.HmacSHA256, 300, time.Now().Unix())
	ch, err := tr.In(axfrMsg, drv.PrimaryListenAddr())
	if err != nil {
		t.Fatalf("AXFR In: %v", err)
	}
	var gotAXFR []dns.RR
	for env := range ch {
		if env.Error != nil {
			t.Fatalf("AXFR env error: %v", env.Error)
		}
		gotAXFR = append(gotAXFR, env.RR...)
	}
	if len(gotAXFR) < 4 {
		t.Fatalf("expected AXFR RRs >= 4, got %d", len(gotAXFR))
	}

	// Publish serial 2 (change IP) and verify incremental RFC 1995 IXFR!
	z2 := dnszone.ZoneConfig{Name: "example.com", Serial: 2026122102}
	rrs2, err := dnszone.CompileZone(z2, []dnszone.Record{
		{Name: "www", Type: "A", Content: "198.51.100.2", TTL: 300},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	drv.SetZone(syncer.PublishedZone{Zone: z2, OldSerial: z1.Serial, NewSerial: z2.Serial, CompiledRRs: rrs2})

	tr2 := &dns.Transfer{TsigSecret: map[string]string{"sync-key.": secret}}
	ixfrMsg := new(dns.Msg)
	ixfrMsg.SetIxfr("example.com.", z1.Serial, "ns1.example.com.", "hostmaster.example.com.")
	ixfrMsg.SetTsig("sync-key.", dns.HmacSHA256, 300, time.Now().Unix())
	ch2, err := tr2.In(ixfrMsg, drv.PrimaryListenAddr())
	if err != nil {
		t.Fatalf("IXFR In: %v", err)
	}
	var gotIXFR []dns.RR
	for env := range ch2 {
		if env.Error != nil {
			t.Fatalf("IXFR env error: %v", env.Error)
		}
		gotIXFR = append(gotIXFR, env.RR...)
	}
	// IXFR structure: [SOA(2), SOA(1), del A(.1), SOA(2), add A(.2), SOA(2)] = 6 RRs
	if len(gotIXFR) != 6 {
		t.Fatalf("expected 6 RFC 1995 IXFR RRs, got %d: %v", len(gotIXFR), gotIXFR)
	}
}
