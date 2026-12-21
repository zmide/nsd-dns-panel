package memory

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/zmide/nsd-dns-panel/pkg/dnskernel"
	"github.com/zmide/nsd-dns-panel/pkg/state"
)

func init() {
	dnskernel.RegisterModule(&MemoryStore{})
}

// MemoryStore is a zero-dependency in-memory state.Store for tests and ephemeral mode.
type MemoryStore struct {
	mu        sync.RWMutex
	nodes     map[string]state.NodeEntity
	zones     map[string]state.ZoneEntity
	records   map[string]state.DNSRecordEntity
	revisions []state.RevisionEntity
	keys      map[string]state.DNSSECKeyEntity
	samples   []state.AnalyticsSampleEntity
	audits    []state.AuditLogEntity
}

func (*MemoryStore) ModuleInfo() dnskernel.ModuleInfo {
	return dnskernel.ModuleInfo{ID: "state.memory", New: func() dnskernel.Module { return new(MemoryStore) }}
}

func (m *MemoryStore) Open(context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.nodes == nil {
		m.nodes = make(map[string]state.NodeEntity)
		m.zones = make(map[string]state.ZoneEntity)
		m.records = make(map[string]state.DNSRecordEntity)
		m.keys = make(map[string]state.DNSSECKeyEntity)
	}
	return nil
}

func (m *MemoryStore) Close() error { return nil }

func (m *MemoryStore) ListNodes(context.Context) ([]state.NodeEntity, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]state.NodeEntity, 0, len(m.nodes))
	for _, n := range m.nodes {
		out = append(out, n)
	}
	slices.SortFunc(out, func(a, b state.NodeEntity) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out, nil
}

func (m *MemoryStore) GetNode(_ context.Context, id string) (*state.NodeEntity, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	n, ok := m.nodes[id]
	if !ok {
		return nil, state.ErrNotFound
	}
	return &n, nil
}

func (m *MemoryStore) SaveNode(_ context.Context, node *state.NodeEntity) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	if node.ID == "" {
		node.ID = uuid.NewString()
	}
	if node.CreatedAt.IsZero() {
		node.CreatedAt = now
	}
	node.UpdatedAt = now
	m.nodes[node.ID] = *node
	return nil
}

func (m *MemoryStore) DeleteNode(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.nodes[id]; !ok {
		return state.ErrNotFound
	}
	delete(m.nodes, id)
	return nil
}

func (m *MemoryStore) ListZones(_ context.Context, search string) ([]state.ZoneEntity, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s := strings.ToLower(strings.TrimSpace(search))
	out := make([]state.ZoneEntity, 0, len(m.zones))
	for _, z := range m.zones {
		if s != "" && !strings.Contains(strings.ToLower(z.Name), s) {
			continue
		}
		out = append(out, z)
	}
	slices.SortFunc(out, func(a, b state.ZoneEntity) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func (m *MemoryStore) GetZone(_ context.Context, id string) (*state.ZoneEntity, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	z, ok := m.zones[id]
	if !ok {
		return nil, state.ErrNotFound
	}
	return &z, nil
}

func (m *MemoryStore) GetZoneByName(_ context.Context, name string) (*state.ZoneEntity, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	n := strings.ToLower(strings.TrimSuffix(name, "."))
	for _, z := range m.zones {
		if strings.ToLower(z.Name) == n {
			zz := z
			return &zz, nil
		}
	}
	return nil, state.ErrNotFound
}

func (m *MemoryStore) SaveZone(_ context.Context, zone *state.ZoneEntity) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	if zone.ID == "" {
		zone.ID = uuid.NewString()
	}
	if zone.CreatedAt.IsZero() {
		zone.CreatedAt = now
	}
	zone.UpdatedAt = now
	m.zones[zone.ID] = *zone
	return nil
}

func (m *MemoryStore) DeleteZone(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.zones[id]; !ok {
		return state.ErrNotFound
	}
	delete(m.zones, id)
	for k, r := range m.records {
		if r.ZoneID == id {
			delete(m.records, k)
		}
	}
	for k, v := range m.keys {
		if v.ZoneID == id {
			delete(m.keys, k)
		}
	}
	return nil
}

func (m *MemoryStore) ListRecords(_ context.Context, filter state.RecordFilter) ([]state.DNSRecordEntity, int64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	search := strings.ToLower(strings.TrimSpace(filter.Search))
	rt := strings.ToUpper(strings.TrimSpace(filter.RecordType))
	var matched []state.DNSRecordEntity
	for _, r := range m.records {
		if r.ZoneID != filter.ZoneID {
			continue
		}
		if rt != "" && rt != "ALL" && r.RecordType != rt {
			continue
		}
		if filter.ProxiedFilter == "proxied" && !r.Proxied {
			continue
		}
		if filter.ProxiedFilter == "dns_only" && r.Proxied {
			continue
		}
		if filter.Tag != "" && !slices.Contains(r.Tags, filter.Tag) {
			continue
		}
		if search != "" &&
			!strings.Contains(strings.ToLower(r.Name), search) &&
			!strings.Contains(strings.ToLower(r.Content), search) &&
			!strings.Contains(strings.ToLower(r.Comment), search) {
			continue
		}
		matched = append(matched, r)
	}
	slices.SortFunc(matched, func(a, b state.DNSRecordEntity) int {
		if c := strings.Compare(a.RecordType, b.RecordType); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	total := int64(len(matched))
	page := filter.Page
	if page <= 0 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize <= 0 {
		pageSize = 100
	}
	start := (page - 1) * pageSize
	if start >= len(matched) {
		return nil, total, nil
	}
	end := min(start+pageSize, len(matched))
	return matched[start:end], total, nil
}

func (m *MemoryStore) ListAllZoneRecords(_ context.Context, zoneID string) ([]state.DNSRecordEntity, error) {
	items, _, err := m.ListRecords(context.Background(), state.RecordFilter{ZoneID: zoneID, Page: 1, PageSize: 100000})
	return items, err
}

func (m *MemoryStore) GetRecord(_ context.Context, id string) (*state.DNSRecordEntity, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	r, ok := m.records[id]
	if !ok {
		return nil, state.ErrNotFound
	}
	return &r, nil
}

func (m *MemoryStore) SaveRecord(_ context.Context, rec *state.DNSRecordEntity) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	if rec.ID == "" {
		rec.ID = uuid.NewString()
	}
	if rec.CreatedAt.IsZero() {
		rec.CreatedAt = now
	}
	rec.UpdatedAt = now
	m.records[rec.ID] = *rec
	return nil
}

func (m *MemoryStore) ReplaceZoneRecords(_ context.Context, zoneID string, recs []state.DNSRecordEntity) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, r := range m.records {
		if r.ZoneID == zoneID {
			delete(m.records, k)
		}
	}
	now := time.Now().UTC()
	for i := range recs {
		if recs[i].ID == "" {
			recs[i].ID = uuid.NewString()
		}
		recs[i].ZoneID = zoneID
		if recs[i].CreatedAt.IsZero() {
			recs[i].CreatedAt = now
		}
		recs[i].UpdatedAt = now
		m.records[recs[i].ID] = recs[i]
	}
	return nil
}

func (m *MemoryStore) DeleteRecord(_ context.Context, zoneID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.records[id]
	if !ok || r.ZoneID != zoneID {
		return state.ErrNotFound
	}
	delete(m.records, id)
	return nil
}

func (m *MemoryStore) CountAllRecords(context.Context) (int64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return int64(len(m.records)), nil
}

func (m *MemoryStore) AddRevision(_ context.Context, rev *state.RevisionEntity) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rev.ID == "" {
		rev.ID = uuid.NewString()
	}
	if rev.CreatedAt.IsZero() {
		rev.CreatedAt = time.Now().UTC()
	}
	m.revisions = append([]state.RevisionEntity{*rev}, m.revisions...)
	return nil
}

func (m *MemoryStore) ListRevisions(_ context.Context, zoneID string, limit int) ([]state.RevisionEntity, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 {
		limit = 50
	}
	var out []state.RevisionEntity
	for _, r := range m.revisions {
		if r.ZoneID == zoneID {
			out = append(out, r)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (m *MemoryStore) GetRevision(_ context.Context, id string) (*state.RevisionEntity, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, r := range m.revisions {
		if r.ID == id {
			rr := r
			return &rr, nil
		}
	}
	return nil, state.ErrNotFound
}

func (m *MemoryStore) ListDNSSECKeys(_ context.Context, zoneID string) ([]state.DNSSECKeyEntity, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []state.DNSSECKeyEntity
	for _, k := range m.keys {
		if k.ZoneID == zoneID {
			out = append(out, k)
		}
	}
	return out, nil
}

func (m *MemoryStore) SaveDNSSECKey(_ context.Context, key *state.DNSSECKeyEntity) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if key.ID == "" {
		key.ID = uuid.NewString()
	}
	if key.CreatedAt.IsZero() {
		key.CreatedAt = time.Now().UTC()
	}
	m.keys[key.ID] = *key
	return nil
}

func (m *MemoryStore) DeleteZoneDNSSECKeys(_ context.Context, zoneID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, k := range m.keys {
		if k.ZoneID == zoneID {
			delete(m.keys, id)
		}
	}
	return nil
}

func (m *MemoryStore) AddAnalyticsSample(_ context.Context, s *state.AnalyticsSampleEntity) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.ID == "" {
		s.ID = uuid.NewString()
	}
	if s.Timestamp.IsZero() {
		s.Timestamp = time.Now().UTC()
	}
	m.samples = append(m.samples, *s)
	return nil
}

func (m *MemoryStore) ListAnalyticsSamples(_ context.Context, zoneName string, since time.Time) ([]state.AnalyticsSampleEntity, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []state.AnalyticsSampleEntity
	for _, s := range m.samples {
		if s.ZoneName == zoneName && !s.Timestamp.Before(since) {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *MemoryStore) AddAuditLog(_ context.Context, entry *state.AuditLogEntity) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if entry.ID == "" {
		entry.ID = uuid.NewString()
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	m.audits = append([]state.AuditLogEntity{*entry}, m.audits...)
	return nil
}

func (m *MemoryStore) ListAuditLogs(_ context.Context, zoneID string, limit int) ([]state.AuditLogEntity, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 {
		limit = 100
	}
	var out []state.AuditLogEntity
	for _, a := range m.audits {
		if zoneID != "" && a.ZoneID != zoneID {
			continue
		}
		out = append(out, a)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}
