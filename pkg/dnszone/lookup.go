package dnszone

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/miekg/dns"
)

// LookupAnswerItem represents one DNS answer RR returned by a live lookup.
type LookupAnswerItem struct {
	Name  string
	Type  string
	TTL   uint32
	Value string
}

// LookupOutcome represents a live authoritative DNS query result against a specific server.
type LookupOutcome struct {
	ServerAddr    string
	Rcode         string
	Authoritative bool
	RTTMs         int64
	Answers       []LookupAnswerItem
	Error         string
}

// Lookup queries serverAddr directly over UDP (with TCP fallback on truncation).
func Lookup(ctx context.Context, serverAddr, fqdn, recordType string) *LookupOutcome {
	srv := ensureDNSPort(serverAddr)
	outcome := &LookupOutcome{ServerAddr: srv}
	qtype := dns.StringToType[strings.ToUpper(strings.TrimSpace(recordType))]
	if qtype == 0 {
		outcome.Error = fmt.Sprintf("unsupported query type %q", recordType)
		return outcome
	}

	msg := new(dns.Msg)
	msg.SetQuestion(dns.Fqdn(strings.TrimSpace(fqdn)), qtype)
	msg.SetEdns0(1232, true)

	c := &dns.Client{Net: "udp", Timeout: 4 * time.Second}
	resp, rtt, err := c.ExchangeContext(ctx, msg, srv)
	if err == nil && resp != nil && resp.Truncated {
		tc := &dns.Client{Net: "tcp", Timeout: 4 * time.Second}
		resp, rtt, err = tc.ExchangeContext(ctx, msg, srv)
	}
	if err != nil {
		outcome.Error = err.Error()
		return outcome
	}
	outcome.Rcode = dns.RcodeToString[resp.Rcode]
	outcome.Authoritative = resp.Authoritative
	outcome.RTTMs = rtt.Milliseconds()
	for _, ans := range resp.Answer {
		hdr := ans.Header()
		full := ans.String()
		val := strings.TrimSpace(strings.TrimPrefix(full, hdr.String()))
		outcome.Answers = append(outcome.Answers, LookupAnswerItem{
			Name:  hdr.Name,
			Type:  dns.TypeToString[hdr.Rrtype],
			TTL:   hdr.Ttl,
			Value: val,
		})
	}
	return outcome
}
