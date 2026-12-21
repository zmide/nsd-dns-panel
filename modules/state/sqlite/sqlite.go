package sqlite

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/zmide/nsd-dns-panel/modules/state/gormstore"
	"github.com/zmide/nsd-dns-panel/pkg/dnskernel"
	"github.com/zmide/nsd-dns-panel/pkg/state"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func init() {
	dnskernel.RegisterModule(&SQLiteStore{})
}

// SQLiteStore is a pure-Go (CGO_ENABLED=0) SQLite state.Store module backed by gormstore.
type SQLiteStore struct {
	Path  string `json:"path,omitempty"`
	mu    sync.Mutex
	inner *gormstore.Store
}

func (*SQLiteStore) ModuleInfo() dnskernel.ModuleInfo {
	return dnskernel.ModuleInfo{ID: "state.sqlite", New: func() dnskernel.Module { return new(SQLiteStore) }}
}

func (s *SQLiteStore) Provision(ctx dnskernel.Context) error {
	s.Path = strings.TrimSpace(ctx.Replacer().ReplaceAll(s.Path))
	if s.Path == "" {
		s.Path = "./data/nsd-dns.db"
	}
	return nil
}

func (s *SQLiteStore) Open(_ context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.inner != nil {
		return nil
	}
	if s.Path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(s.Path), 0o755); err != nil {
			return fmt.Errorf("state.sqlite: create dir: %w", err)
		}
	}
	dsn := s.Path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)"
	if s.Path == ":memory:" {
		dsn = "file::memory:?cache=shared"
	}
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return fmt.Errorf("state.sqlite: open %s: %w", s.Path, err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	// Serialize SQLite writers cleanly inside one connection pool.
	sqlDB.SetMaxOpenConns(1)
	inner, err := gormstore.New(db, sqlDB.Close)
	if err != nil {
		_ = sqlDB.Close()
		return err
	}
	s.inner = inner
	return nil
}

func (s *SQLiteStore) Cleanup() error { return s.Close() }

func (s *SQLiteStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.inner == nil {
		return nil
	}
	err := s.inner.Close()
	s.inner = nil
	return err
}

func (s *SQLiteStore) store() *gormstore.Store { return s.inner }

func (s *SQLiteStore) ListNodes(ctx context.Context) ([]state.NodeEntity, error) {
	return s.store().ListNodes(ctx)
}
func (s *SQLiteStore) GetNode(ctx context.Context, id string) (*state.NodeEntity, error) {
	return s.store().GetNode(ctx, id)
}
func (s *SQLiteStore) SaveNode(ctx context.Context, node *state.NodeEntity) error {
	return s.store().SaveNode(ctx, node)
}
func (s *SQLiteStore) DeleteNode(ctx context.Context, id string) error {
	return s.store().DeleteNode(ctx, id)
}
func (s *SQLiteStore) ListZones(ctx context.Context, search string) ([]state.ZoneEntity, error) {
	return s.store().ListZones(ctx, search)
}
func (s *SQLiteStore) GetZone(ctx context.Context, id string) (*state.ZoneEntity, error) {
	return s.store().GetZone(ctx, id)
}
func (s *SQLiteStore) GetZoneByName(ctx context.Context, name string) (*state.ZoneEntity, error) {
	return s.store().GetZoneByName(ctx, name)
}
func (s *SQLiteStore) SaveZone(ctx context.Context, zone *state.ZoneEntity) error {
	return s.store().SaveZone(ctx, zone)
}
func (s *SQLiteStore) DeleteZone(ctx context.Context, id string) error {
	return s.store().DeleteZone(ctx, id)
}
func (s *SQLiteStore) ListRecords(ctx context.Context, filter state.RecordFilter) ([]state.DNSRecordEntity, int64, error) {
	return s.store().ListRecords(ctx, filter)
}
func (s *SQLiteStore) ListAllZoneRecords(ctx context.Context, zoneID string) ([]state.DNSRecordEntity, error) {
	return s.store().ListAllZoneRecords(ctx, zoneID)
}
func (s *SQLiteStore) GetRecord(ctx context.Context, id string) (*state.DNSRecordEntity, error) {
	return s.store().GetRecord(ctx, id)
}
func (s *SQLiteStore) SaveRecord(ctx context.Context, rec *state.DNSRecordEntity) error {
	return s.store().SaveRecord(ctx, rec)
}
func (s *SQLiteStore) ReplaceZoneRecords(ctx context.Context, zoneID string, recs []state.DNSRecordEntity) error {
	return s.store().ReplaceZoneRecords(ctx, zoneID, recs)
}
func (s *SQLiteStore) DeleteRecord(ctx context.Context, zoneID, id string) error {
	return s.store().DeleteRecord(ctx, zoneID, id)
}
func (s *SQLiteStore) CountAllRecords(ctx context.Context) (int64, error) {
	return s.store().CountAllRecords(ctx)
}
func (s *SQLiteStore) AddRevision(ctx context.Context, rev *state.RevisionEntity) error {
	return s.store().AddRevision(ctx, rev)
}
func (s *SQLiteStore) ListRevisions(ctx context.Context, zoneID string, limit int) ([]state.RevisionEntity, error) {
	return s.store().ListRevisions(ctx, zoneID, limit)
}
func (s *SQLiteStore) GetRevision(ctx context.Context, id string) (*state.RevisionEntity, error) {
	return s.store().GetRevision(ctx, id)
}
func (s *SQLiteStore) ListDNSSECKeys(ctx context.Context, zoneID string) ([]state.DNSSECKeyEntity, error) {
	return s.store().ListDNSSECKeys(ctx, zoneID)
}
func (s *SQLiteStore) SaveDNSSECKey(ctx context.Context, key *state.DNSSECKeyEntity) error {
	return s.store().SaveDNSSECKey(ctx, key)
}
func (s *SQLiteStore) DeleteZoneDNSSECKeys(ctx context.Context, zoneID string) error {
	return s.store().DeleteZoneDNSSECKeys(ctx, zoneID)
}
func (s *SQLiteStore) AddAnalyticsSample(ctx context.Context, sample *state.AnalyticsSampleEntity) error {
	return s.store().AddAnalyticsSample(ctx, sample)
}
func (s *SQLiteStore) ListAnalyticsSamples(ctx context.Context, zoneName string, since time.Time) ([]state.AnalyticsSampleEntity, error) {
	return s.store().ListAnalyticsSamples(ctx, zoneName, since)
}
func (s *SQLiteStore) AddAuditLog(ctx context.Context, entry *state.AuditLogEntity) error {
	return s.store().AddAuditLog(ctx, entry)
}
func (s *SQLiteStore) ListAuditLogs(ctx context.Context, zoneID string, limit int) ([]state.AuditLogEntity, error) {
	return s.store().ListAuditLogs(ctx, zoneID, limit)
}
