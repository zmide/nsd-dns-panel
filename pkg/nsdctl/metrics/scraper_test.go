package metrics

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const sampleNSDMetrics = `
# HELP nsd_queries_total Total number of queries received.
# TYPE nsd_queries_total counter
nsd_queries_total{server="0"} 120
nsd_queries_total{server="1"} 80
# HELP nsd_queries_by_type_total Total number of queries received by type.
# TYPE nsd_queries_by_type_total counter
nsd_queries_by_type_total{type="A"} 150
nsd_queries_by_type_total{type="AAAA"} 40
nsd_queries_by_type_total{type="TXT"} 10
# HELP nsd_queries_by_class_total Total number of queries received by class.
# TYPE nsd_queries_by_class_total counter
nsd_queries_by_class_total{class="IN"} 200
# HELP nsd_queries_by_opcode_total Total number of queries received by opcode.
# TYPE nsd_queries_by_opcode_total counter
nsd_queries_by_opcode_total{opcode="QUERY"} 200
# HELP nsd_queries_by_rcode_total Total number of queries received by rcode.
# TYPE nsd_queries_by_rcode_total counter
nsd_queries_by_rcode_total{rcode="NOERROR"} 185
nsd_queries_by_rcode_total{rcode="NXDOMAIN"} 12
nsd_queries_by_rcode_total{rcode="SERVFAIL"} 3
# HELP nsd_queries_by_transport_total Total number of queries received by transport.
# TYPE nsd_queries_by_transport_total counter
nsd_queries_by_transport_total{transport="udp"} 170
nsd_queries_by_transport_total{transport="udp6"} 10
# HELP nsd_connections_total Total number of connections.
# TYPE nsd_connections_total counter
nsd_connections_total{transport="tcp"} 15
nsd_connections_total{transport="tcp6"} 2
nsd_connections_total{transport="tls"} 3
nsd_connections_total{transport="tls6"} 0
# HELP nsd_xfr_requests_served_total Total number of answered zone transfers.
# TYPE nsd_xfr_requests_served_total counter
nsd_xfr_requests_served_total{xfrtype="AXFR"} 4
nsd_xfr_requests_served_total{xfrtype="IXFR"} 9
nsd_queries_with_edns_total 190
nsd_queries_with_edns_failed_total 1
nsd_queries_dropped_total 2
nsd_answers_truncated_total 5
nsd_time_up_seconds_total 3600.250000
nsd_time_elapsed_seconds 15.500000
nsd_size_db_on_disk_bytes 65536
nsd_size_db_in_mem_bytes 131072
nsd_zones_primary 2
nsd_zones_secondary 5
nsd_zonestats_queries_total{zone="example.test"} 95
nsd_zonestats_queries_by_type_total{zone="example.test",type="A"} 80
nsd_zonestats_queries_by_type_total{zone="example.test",type="AAAA"} 15
nsd_zonestats_queries_by_rcode_total{zone="example.test",rcode="NOERROR"} 90
nsd_zonestats_queries_by_rcode_total{zone="example.test",rcode="NXDOMAIN"} 5
nsd_zonestats_queries_by_transport_total{zone="example.test",transport="udp"} 95
`

func TestParseAndScrapeNSDMetrics(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/metrics" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		_, _ = w.Write([]byte(sampleNSDMetrics))
	}))
	defer srv.Close()

	rep, err := Scrape(context.Background(), srv.URL+"/metrics")
	if err != nil {
		t.Fatalf("Scrape failed: %v", err)
	}
	if rep.Total.TotalQueries != 200 {
		t.Fatalf("expected 200 total queries, got %d", rep.Total.TotalQueries)
	}
	if len(rep.ServerQueries) != 2 || rep.ServerQueries[0] != 120 || rep.ServerQueries[1] != 80 {
		t.Fatalf("unexpected server queries: %+v", rep.ServerQueries)
	}
	if rep.Total.QTypes["A"] != 150 || rep.Total.QTypes["AAAA"] != 40 || rep.Total.RCodes["NXDOMAIN"] != 12 {
		t.Fatalf("unexpected qtype/rcode: %+v %+v", rep.Total.QTypes, rep.Total.RCodes)
	}
	if rep.Total.UDP != 170 || rep.Total.UDP6 != 10 || rep.Total.TCP != 15 || rep.Total.TLS != 3 {
		t.Fatalf("unexpected transports: %+v", rep.Total)
	}
	if rep.Total.RAXFR != 4 || rep.Total.RIXFR != 9 || rep.Total.EDNS != 190 || rep.Total.Truncated != 5 {
		t.Fatalf("unexpected misc counters: %+v", rep.Total)
	}
	if rep.ZonePrimary != 2 || rep.ZoneSecondary != 5 || rep.SizeDBMem != 131072 {
		t.Fatalf("unexpected server stats: %+v", rep)
	}
	zb := rep.Zones["example.test"]
	if zb == nil || zb.TotalQueries != 95 || zb.QTypes["A"] != 80 || zb.RCodes["NXDOMAIN"] != 5 || zb.UDP != 95 {
		t.Fatalf("unexpected per-zone stats: %+v", zb)
	}
}

func TestScrapeNoContent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	_, err := Scrape(context.Background(), srv.URL)
	if err == nil || !strings.Contains(err.Error(), "204") {
		t.Fatalf("expected 204 error, got %v", err)
	}
}
