package sqlite

import (
	"context"
	"path/filepath"
	"testing"

	gsqlite "github.com/glebarez/sqlite"
	"github.com/zmide/nsd-dns-panel/modules/state/gormstore"
	"github.com/zmide/nsd-dns-panel/pkg/state"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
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
	rec := &state.DNSRecordEntity{ZoneID: z.ID, Name: "api", RecordType: "A", Content: "1.2.3.4", TTL: 1, Tags: []string{"prod"}}
	if err := st.SaveRecord(ctx, rec); err != nil {
		t.Fatalf("SaveRecord: %v", err)
	}
	items, total, err := st.ListRecords(ctx, state.RecordFilter{ZoneID: z.ID, Tag: "prod"})
	if err != nil || total != 1 || len(items) != 1 || items[0].Content != "1.2.3.4" {
		t.Fatalf("ListRecords mismatch: total=%d items=%+v err=%v", total, items, err)
	}
}

func TestLegacyProxyColumnsDroppedByMigration(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy.db")
	rawDB, err := gorm.Open(gsqlite.Open(dbPath), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	// Simulate an existing DB that completed migration 0001 with legacy proxy columns.
	if err := rawDB.AutoMigrate(gormstore.AllModels()...); err != nil {
		t.Fatalf("automigrate base: %v", err)
	}
	stmts := []string{
		`CREATE TABLE migrations (id VARCHAR(255) PRIMARY KEY)`,
		`INSERT INTO migrations (id) VALUES ('20261221_0001_initial_schema')`,
		`ALTER TABLE zones ADD COLUMN proxy_ipv4_json TEXT`,
		`ALTER TABLE zones ADD COLUMN proxy_ipv6_json TEXT`,
		`ALTER TABLE zones ADD COLUMN proxy_cname_target VARCHAR(255)`,
		`ALTER TABLE dns_records ADD COLUMN proxied INTEGER NOT NULL DEFAULT 0`,
	}
	for _, stmt := range stmts {
		if err := rawDB.Exec(stmt).Error; err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}
	sqlDB, _ := rawDB.DB()
	_ = sqlDB.Close()

	st := &SQLiteStore{Path: dbPath}
	ctx := context.Background()
	if err := st.Open(ctx); err != nil {
		t.Fatalf("Open legacy db: %v", err)
	}
	defer st.Close()

	for _, col := range []string{"proxy_ipv4_json", "proxy_ipv6_json", "proxy_cname_target"} {
		if st.inner.DB().Migrator().HasColumn(&gormstore.ZoneRow{}, col) {
			t.Fatalf("expected legacy zones.%s column to be dropped", col)
		}
	}
	if st.inner.DB().Migrator().HasColumn(&gormstore.DNSRecordRow{}, "proxied") {
		t.Fatalf("expected legacy dns_records.proxied column to be dropped")
	}
}
