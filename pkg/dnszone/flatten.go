package dnszone

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/miekg/dns"
)

// Flattener resolves CNAME targets to A/AAAA addresses for Cloudflare-style CNAME Flattening.
type Flattener struct {
	Resolvers []string
	Timeout   time.Duration
	MaxDepth  int
	// ExchangeFn allows tests to inject a deterministic DNS exchange function.
	ExchangeFn func(ctx context.Context, msg *dns.Msg, server string) (*dns.Msg, error)
}

// NewFlattener creates a Flattener with sensible resolver defaults.
func NewFlattener(resolvers []string) *Flattener {
	if len(resolvers) == 0 {
		resolvers = []string{"1.1.1.1:53", "8.8.8.8:53"}
	}
	return &Flattener{
		Resolvers: resolvers,
		Timeout:   4 * time.Second,
		MaxDepth:  8,
	}
}

// FlattenResult holds resolved IPs and clamped minimum TTL.
type FlattenResult struct {
	IPs    []string
	MinTTL uint32
}

// Resolve follows CNAME chains up to MaxDepth (with loop detection) and returns sorted A/AAAA IPs.
func (f *Flattener) Resolve(ctx context.Context, target string) (*FlattenResult, error) {
	if f == nil {
		f = NewFlattener(nil)
	}
	maxDepth := f.MaxDepth
	if maxDepth <= 0 {
		maxDepth = 8
	}
	cur := dns.Fqdn(strings.TrimSpace(strings.ToLower(target)))
	if cur == "." {
		return nil, errors.New("cannot flatten empty CNAME target")
	}

	visited := map[string]bool{cur: true}
	var ips []string
	minTTL := uint32(3600)

	for depth := 0; depth < maxDepth; depth++ {
		nextCNAME := ""
		foundIP := false

		for _, qtype := range []uint16{dns.TypeA, dns.TypeAAAA} {
			resp, err := f.queryAny(ctx, cur, qtype)
			if err != nil {
				continue
			}
			for _, ans := range resp.Answer {
				if ans.Header().Ttl > 0 && ans.Header().Ttl < minTTL {
					minTTL = ans.Header().Ttl
				}
				switch v := ans.(type) {
				case *dns.A:
					ips = append(ips, v.A.String())
					foundIP = true
				case *dns.AAAA:
					ips = append(ips, v.AAAA.String())
					foundIP = true
				case *dns.CNAME:
					cand := dns.Fqdn(strings.ToLower(v.Target))
					if cand != cur && nextCNAME == "" {
						nextCNAME = cand
					}
				}
			}
		}

		if foundIP {
			break
		}
		if nextCNAME == "" {
			break
		}
		if visited[nextCNAME] {
			return nil, fmt.Errorf("CNAME flattening loop detected at %s", nextCNAME)
		}
		visited[nextCNAME] = true
		cur = nextCNAME
	}

	ips = dedupeSortedIPs(ips)
	if len(ips) == 0 {
		return nil, fmt.Errorf("no A/AAAA addresses resolved for CNAME target %s", target)
	}
	if minTTL < 60 {
		minTTL = 60
	}
	return &FlattenResult{IPs: ips, MinTTL: minTTL}, nil
}

func (f *Flattener) queryAny(ctx context.Context, fqdn string, qtype uint16) (*dns.Msg, error) {
	msg := new(dns.Msg)
	msg.SetQuestion(fqdn, qtype)
	msg.RecursionDesired = true

	var lastErr error
	for _, srv := range f.Resolvers {
		srv = ensureDNSPort(srv)
		var resp *dns.Msg
		var err error
		if f.ExchangeFn != nil {
			resp, err = f.ExchangeFn(ctx, msg.Copy(), srv)
		} else {
			c := &dns.Client{Net: "udp", Timeout: f.Timeout}
			resp, _, err = c.ExchangeContext(ctx, msg.Copy(), srv)
			if err == nil && resp != nil && resp.Truncated {
				tc := &dns.Client{Net: "tcp", Timeout: f.Timeout}
				resp, _, err = tc.ExchangeContext(ctx, msg.Copy(), srv)
			}
		}
		if err == nil && resp != nil {
			return resp, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("no upstream resolvers configured")
	}
	return nil, lastErr
}

func ensureDNSPort(addr string) string {
	addr = strings.TrimSpace(addr)
	if _, _, err := net.SplitHostPort(addr); err == nil {
		return addr
	}
	return net.JoinHostPort(strings.Trim(addr, "[]"), "53")
}

func dedupeSortedIPs(in []string) []string {
	slices.Sort(in)
	return slices.Compact(in)
}
