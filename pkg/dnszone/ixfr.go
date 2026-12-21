package dnszone

import (
	"slices"
	"strings"

	"github.com/miekg/dns"
)

// ComputeDiff computes minimal deleted and added non-SOA RRs between two compiled zone snapshots.
// This feeds both RFC 1995 IXFR incremental responses and the UI revision diff viewer.
func ComputeDiff(oldRRs, newRRs []dns.RR) (deleted []dns.RR, added []dns.RR) {
	oldMap := make(map[string]dns.RR, len(oldRRs))
	for _, rr := range oldRRs {
		if rr.Header().Rrtype == dns.TypeSOA {
			continue
		}
		oldMap[CanonicalRRKey(rr)] = rr
	}
	newMap := make(map[string]dns.RR, len(newRRs))
	for _, rr := range newRRs {
		if rr.Header().Rrtype == dns.TypeSOA {
			continue
		}
		newMap[CanonicalRRKey(rr)] = rr
	}

	for k, rr := range oldMap {
		if _, exists := newMap[k]; !exists {
			deleted = append(deleted, rr)
		}
	}
	for k, rr := range newMap {
		if _, exists := oldMap[k]; !exists {
			added = append(added, rr)
		}
	}

	sortRR := func(a, b dns.RR) int { return strings.Compare(a.String(), b.String()) }
	slices.SortFunc(deleted, sortRR)
	slices.SortFunc(added, sortRR)
	return deleted, added
}

// FindSOA returns the first SOA record in rrs, or nil if absent.
func FindSOA(rrs []dns.RR) *dns.SOA {
	for _, rr := range rrs {
		if soa, ok := rr.(*dns.SOA); ok {
			return soa
		}
	}
	return nil
}

// RRsToStrings converts RRs into presentation strings for revision persistence.
func RRsToStrings(rrs []dns.RR) []string {
	out := make([]string, 0, len(rrs))
	for _, rr := range rrs {
		out = append(out, rr.String())
	}
	return out
}

// StringsToRRs parses presentation strings back into dns.RR values.
func StringsToRRs(lines []string) ([]dns.RR, error) {
	out := make([]dns.RR, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		rr, err := dns.NewRR(line)
		if err != nil {
			return nil, err
		}
		out = append(out, rr)
	}
	return out, nil
}
