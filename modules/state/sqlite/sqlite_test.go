package sqlite

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/zmide/nsd-dns-panel/modules/state/gormstore"
	"github.com/zmide/nsd-dns-panel/pkg/state"
)

func TestSchemaMatchesGORMModelsAndCRUD(t *testing.T) {
	st := &SQLiteStore{Path: filepath.Join(t.TempDir(), "test.db")}
	ctx := context.Background()
	if err := st.Open(ctx); err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	for _, m := range gormstore.AllModels() {
		if !st.inner.DB().Migrator().HasTable(m) {
			t.Fatalf("missing table for model %T", m)
		}
	}

	z := &state.ZoneEntity{Name: "example.com", Pattern: "secondary", Serial: 2026122101}
	if err := st.SaveZone(ctx, z); err != nil {
		t.Fatalf("SaveZone: %v", err)
	}
	rec := &state.DNSRecordEntity{ZoneID: z.ID, Name: "api", RecordType: "A", Content: "1.2.3.4", TTL: 1, Proxied: true, Tags: []string{"prod"}}
	if err := st.SaveRecord(ctx, rec); err != nil {
		t.Fatalf("SaveRecord: %v", err)
	}
	items, total, err := st.ListRecords(ctx, state.RecordFilter{ZoneID: z.ID, ProxiedFilter: "proxied", Tag: "prod"})
	if err != nil || total != 1 || len(items) != 1 || items[0].Content != "1.2.3.4" {
		t.Fatalf("ListRecords mismatch: total=%d items=%+v err=%v", total, items, err)
	}
}
