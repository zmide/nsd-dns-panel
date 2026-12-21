package dnstap

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func TestCollectorAndEmitterOverUnixAndTCP(t *testing.T) {
	for _, tc := range []struct {
		name string
		addr func(t *testing.T) string
	}{
		{name: "tcp", addr: func(_ *testing.T) string { return "127.0.0.1:0" }},
		{name: "unix", addr: func(t *testing.T) string {
			dir, err := os.MkdirTemp("/tmp", "dt-*")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(dir) })
			return filepath.Join(dir, "d.sock")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			col := NewCollector(tc.addr(t), 100)
			if err := col.Start(); err != nil {
				t.Fatalf("Start failed: %v", err)
			}
			defer col.Stop()

			em := NewEmitter(col.Addr())
			defer em.Close()

			msg1 := new(dns.Msg)
			msg1.SetQuestion("api.example.test.", dns.TypeA)
			msg1.Response = true
			msg1.Rcode = dns.RcodeSuccess
			msg1.Answer = []dns.RR{&dns.A{
				Hdr: dns.RR_Header{Name: "api.example.test.", Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 300},
				A:   net.ParseIP("198.51.100.77"),
			}}

			msg2 := new(dns.Msg)
			msg2.SetQuestion("missing.example.test.", dns.TypeAAAA)
			msg2.Response = true
			msg2.Rcode = dns.RcodeNameError

			now := time.Now().UTC()
			if err := em.Send(context.Background(), QueryEvent{
				Timestamp:   now,
				Identity:    "nsd-edge-01",
				Version:     "4.11.0",
				MessageType: "AUTH_RESPONSE",
				Protocol:    "UDP",
				ClientIP:    "203.0.113.55",
				ClientPort:  51234,
			}, msg1); err != nil {
				t.Fatalf("Send 1 failed: %v", err)
			}
			if err := em.Send(context.Background(), QueryEvent{
				Timestamp:   now.Add(time.Second),
				Identity:    "nsd-edge-01",
				Version:     "4.11.0",
				MessageType: "AUTH_RESPONSE",
				Protocol:    "TCP",
				ClientIP:    "203.0.113.55",
				ClientPort:  51235,
			}, msg2); err != nil {
				t.Fatalf("Send 2 failed: %v", err)
			}

			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				recent, topDom, topCli, total := col.Snapshot("example.test", 10)
				if total == 2 {
					if recent[0].QName != "missing.example.test" || recent[0].RCode != "NXDOMAIN" || recent[0].Protocol != "TCP" {
						t.Fatalf("unexpected newest event: %+v", recent[0])
					}
					if recent[1].QName != "api.example.test" || recent[1].QType != "A" || recent[1].RCode != "NOERROR" || recent[1].ClientIP != "203.0.113.55" {
						t.Fatalf("unexpected older event: %+v", recent[1])
					}
					if len(topDom) != 2 || len(topCli) != 1 || topCli[0].Count != 2 {
						t.Fatalf("unexpected top buckets: dom=%+v cli=%+v", topDom, topCli)
					}
					return
				}
				time.Sleep(20 * time.Millisecond)
			}
			t.Fatalf("timed out waiting for dnstap events")
		})
	}
}
