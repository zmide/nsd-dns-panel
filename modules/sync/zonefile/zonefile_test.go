package zonefile

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/zmide/nsd-dns-panel/pkg/dnszone"
	"github.com/zmide/nsd-dns-panel/pkg/syncer"
)

func TestExpandTemplateAndAtomicMonotonicMtime(t *testing.T) {
	dir := t.TempDir()
	got := ExpandZonefileTemplate(dir, "zones/%1/%2/%3/%s.zone", "example.com")
	want := filepath.Join(dir, "zones/e/x/a/example.com.zone")
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}

	drv := &Driver{ZonesDir: dir, ZonefileTemplate: "%s.zone"}
	z := dnszone.ZoneConfig{Name: "example.com", Serial: 2026122101}
	rrs, err := dnszone.CompileZone(z, []dnszone.Record{{Name: "www", Type: "A", Content: "1.2.3.4", TTL: 300}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	path1, err := drv.WriteZonefileAtomic(dir, "%s.zone", syncer.PublishedZone{Zone: z, NewSerial: z.Serial, CompiledRRs: rrs})
	if err != nil {
		t.Fatalf("write 1: %v", err)
	}
	st1, err := os.Stat(path1)
	if err != nil {
		t.Fatal(err)
	}

	z.Serial = 2026122102
	rrs2, _ := dnszone.CompileZone(z, []dnszone.Record{{Name: "www", Type: "A", Content: "5.6.7.8", TTL: 300}}, nil)
	path2, err := drv.WriteZonefileAtomic(dir, "%s.zone", syncer.PublishedZone{Zone: z, NewSerial: z.Serial, CompiledRRs: rrs2})
	if err != nil {
		t.Fatalf("write 2: %v", err)
	}
	st2, err := os.Stat(path2)
	if err != nil {
		t.Fatal(err)
	}
	if !st2.ModTime().After(st1.ModTime()) {
		t.Fatalf("expected strictly advancing mtime, got %v -> %v", st1.ModTime(), st2.ModTime())
	}
}
