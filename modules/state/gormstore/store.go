package gormstore

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/zmide/nsd-dns-panel/pkg/state"
	"gorm.io/gorm"
)

// Store implements state.Store over any GORM dialect (SQLite, PostgreSQL, MySQL).
type Store struct {
	db      *gorm.DB
	closeFn func() error
}

// New wraps an open *gorm.DB and runs versioned migrations.
func New(db *gorm.DB, closeFn func() error) (*Store, error) {
	if err := Migrate(db); err != nil {
		return nil, err
	}
	return &Store{db: db, closeFn: closeFn}, nil
}

func (s *Store) DB() *gorm.DB               { return s.db }
func (s *Store) Open(context.Context) error { return nil }
func (s *Store) Close() error {
	if s.closeFn != nil {
		return s.closeFn()
	}
	return nil
}

func encodeSlice(v []string) string {
	if len(v) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func decodeSlice(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

// --- Nodes ---

func (s *Store) ListNodes(ctx context.Context) ([]state.NodeEntity, error) {
	var rows []NodeRow
	if err := s.db.WithContext(ctx).Order("created_at asc").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]state.NodeEntity, 0, len(rows))
	for _, r := range rows {
		out = append(out, nodeFromRow(r))
	}
	return out, nil
}

func (s *Store) GetNode(ctx context.Context, id string) (*state.NodeEntity, error) {
	var row NodeRow
	err := s.db.WithContext(ctx).Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, state.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	n := nodeFromRow(row)
	return &n, nil
}

func (s *Store) SaveNode(ctx context.Context, node *state.NodeEntity) error {
	now := time.Now().UTC()
	if node.ID == "" {
		node.ID = uuid.NewString()
	}
	if node.CreatedAt.IsZero() {
		node.CreatedAt = now
	}
	node.UpdatedAt = now
	row := nodeToRow(*node)
	return s.db.WithContext(ctx).Save(&row).Error
}

func (s *Store) DeleteNode(ctx context.Context, id string) error {
	res := s.db.WithContext(ctx).Where("id = ?", id).Delete(&NodeRow{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return state.ErrNotFound
	}
	return nil
}

func nodeToRow(n state.NodeEntity) NodeRow {
	return NodeRow{
		ID:               n.ID,
		Name:             n.Name,
		Transport:        n.Transport,
		ControlAddr:      n.ControlAddr,
		DNSAddr:          n.DNSAddr,
		MetricsURL:       n.MetricsURL,
		SyncMode:         n.SyncMode,
		DefaultPattern:   n.DefaultPattern,
		ServerCertPEM:    n.ServerCertPEM,
		ClientCertPEM:    n.ClientCertPEM,
		ClientKeySealed:  n.ClientKeySealed,
		TSIGKeyName:      n.TSIGKeyName,
		TSIGAlgorithm:    n.TSIGAlgorithm,
		TSIGSecretSealed: n.TSIGSecretSealed,
		ZonesDir:         n.ZonesDir,
		ZonefileTemplate: n.ZonefileTemplate,
		Healthy:          n.Healthy,
		NSDVersion:       n.NSDVersion,
		Verbosity:        n.Verbosity,
		Ratelimit:        n.Ratelimit,
		ZoneCount:        n.ZoneCount,
		LastError:        n.LastError,
		LastCheckedAt:    n.LastCheckedAt,
		CreatedAt:        n.CreatedAt,
		UpdatedAt:        n.UpdatedAt,
	}
}

func nodeFromRow(r NodeRow) state.NodeEntity {
	return state.NodeEntity{
		ID:               r.ID,
		Name:             r.Name,
		Transport:        r.Transport,
		ControlAddr:      r.ControlAddr,
		DNSAddr:          r.DNSAddr,
		MetricsURL:       r.MetricsURL,
		SyncMode:         r.SyncMode,
		DefaultPattern:   r.DefaultPattern,
		ServerCertPEM:    r.ServerCertPEM,
		ClientCertPEM:    r.ClientCertPEM,
		ClientKeySealed:  r.ClientKeySealed,
		TSIGKeyName:      r.TSIGKeyName,
		TSIGAlgorithm:    r.TSIGAlgorithm,
		TSIGSecretSealed: r.TSIGSecretSealed,
		ZonesDir:         r.ZonesDir,
		ZonefileTemplate: r.ZonefileTemplate,
		Healthy:          r.Healthy,
		NSDVersion:       r.NSDVersion,
		Verbosity:        r.Verbosity,
		Ratelimit:        r.Ratelimit,
		ZoneCount:        r.ZoneCount,
		LastError:        r.LastError,
		LastCheckedAt:    r.LastCheckedAt,
		CreatedAt:        r.CreatedAt,
		UpdatedAt:        r.UpdatedAt,
	}
}

// --- Zones ---

func (s *Store) ListZones(ctx context.Context, search string) ([]state.ZoneEntity, error) {
	q := s.db.WithContext(ctx).Model(&ZoneRow{})
	if s := strings.TrimSpace(strings.ToLower(search)); s != "" {
		q = q.Where("LOWER(name) LIKE ?", "%"+s+"%")
	}
	var rows []ZoneRow
	if err := q.Order("name asc").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]state.ZoneEntity, 0, len(rows))
	for _, r := range rows {
		out = append(out, zoneFromRow(r))
	}
	return out, nil
}

func (s *Store) GetZone(ctx context.Context, id string) (*state.ZoneEntity, error) {
	var row ZoneRow
	err := s.db.WithContext(ctx).Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, state.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	z := zoneFromRow(row)
	return &z, nil
}

func (s *Store) GetZoneByName(ctx context.Context, name string) (*state.ZoneEntity, error) {
	var row ZoneRow
	err := s.db.WithContext(ctx).Where("LOWER(name) = ?", strings.ToLower(strings.TrimSuffix(name, "."))).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, state.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	z := zoneFromRow(row)
	return &z, nil
}

func (s *Store) SaveZone(ctx context.Context, zone *state.ZoneEntity) error {
	now := time.Now().UTC()
	if zone.ID == "" {
		zone.ID = uuid.NewString()
	}
	if zone.CreatedAt.IsZero() {
		zone.CreatedAt = now
	}
	zone.UpdatedAt = now
	row := zoneToRow(*zone)
	return s.db.WithContext(ctx).Save(&row).Error
}

func (s *Store) DeleteZone(ctx context.Context, id string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("zone_id = ?", id).Delete(&DNSRecordRow{}).Error; err != nil {
			return err
		}
		if err := tx.Where("zone_id = ?", id).Delete(&RevisionRow{}).Error; err != nil {
			return err
		}
		if err := tx.Where("zone_id = ?", id).Delete(&DNSSECKeyRow{}).Error; err != nil {
			return err
		}
		res := tx.Where("id = ?", id).Delete(&ZoneRow{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return state.ErrNotFound
		}
		return nil
	})
}

func zoneToRow(z state.ZoneEntity) ZoneRow {
	return ZoneRow{
		ID:               z.ID,
		Name:             z.Name,
		Pattern:          z.Pattern,
		Paused:           z.Paused,
		Serial:           z.Serial,
		PrimaryNS:        z.PrimaryNS,
		AdminEmail:       z.AdminEmail,
		SOARefresh:       z.SOARefresh,
		SOARetry:         z.SOARetry,
		SOAExpire:        z.SOAExpire,
		SOAMinimum:       z.SOAMinimum,
		DefaultTTL:       z.DefaultTTL,
		FlattenMode:      z.FlattenMode,
		ProxyIPv4JSON:    encodeSlice(z.ProxyIPv4Pool),
		ProxyIPv6JSON:    encodeSlice(z.ProxyIPv6Pool),
		ProxyCNAMETarget: z.ProxyCNAMETarget,
		CatalogEnabled:   z.CatalogEnabled,
		CatalogGroup:     z.CatalogGroup,
		DNSSECEnabled:    z.DNSSECEnabled,
		NameserversJSON:  encodeSlice(z.Nameservers),
		SyncStatus:       z.SyncStatus,
		SyncedNodes:      z.SyncedNodes,
		TotalNodes:       z.TotalNodes,
		NodeStatusesJSON: z.NodeStatusesJSON,
		CreatedAt:        z.CreatedAt,
		UpdatedAt:        z.UpdatedAt,
	}
}

func zoneFromRow(r ZoneRow) state.ZoneEntity {
	return state.ZoneEntity{
		ID:               r.ID,
		Name:             r.Name,
		Pattern:          r.Pattern,
		Paused:           r.Paused,
		Serial:           r.Serial,
		PrimaryNS:        r.PrimaryNS,
		AdminEmail:       r.AdminEmail,
		SOARefresh:       r.SOARefresh,
		SOARetry:         r.SOARetry,
		SOAExpire:        r.SOAExpire,
		SOAMinimum:       r.SOAMinimum,
		DefaultTTL:       r.DefaultTTL,
		FlattenMode:      r.FlattenMode,
		ProxyIPv4Pool:    decodeSlice(r.ProxyIPv4JSON),
		ProxyIPv6Pool:    decodeSlice(r.ProxyIPv6JSON),
		ProxyCNAMETarget: r.ProxyCNAMETarget,
		CatalogEnabled:   r.CatalogEnabled,
		CatalogGroup:     r.CatalogGroup,
		DNSSECEnabled:    r.DNSSECEnabled,
		Nameservers:      decodeSlice(r.NameserversJSON),
		SyncStatus:       r.SyncStatus,
		SyncedNodes:      r.SyncedNodes,
		TotalNodes:       r.TotalNodes,
		NodeStatusesJSON: r.NodeStatusesJSON,
		CreatedAt:        r.CreatedAt,
		UpdatedAt:        r.UpdatedAt,
	}
}

// --- Records ---

func (s *Store) ListRecords(ctx context.Context, filter state.RecordFilter) ([]state.DNSRecordEntity, int64, error) {
	q := s.db.WithContext(ctx).Model(&DNSRecordRow{}).Where("zone_id = ?", filter.ZoneID)
	if rt := strings.ToUpper(strings.TrimSpace(filter.RecordType)); rt != "" && rt != "ALL" {
		q = q.Where("record_type = ?", rt)
	}
	switch strings.ToLower(strings.TrimSpace(filter.ProxiedFilter)) {
	case "proxied":
		q = q.Where("proxied = ?", true)
	case "dns_only":
		q = q.Where("proxied = ?", false)
	}
	if tag := strings.TrimSpace(filter.Tag); tag != "" {
		q = q.Where("tags_json LIKE ?", "%"+tag+"%")
	}
	if search := strings.TrimSpace(strings.ToLower(filter.Search)); search != "" {
		like := "%" + search + "%"
		q = q.Where("LOWER(name) LIKE ? OR LOWER(content) LIKE ? OR LOWER(comment) LIKE ? OR LOWER(tags_json) LIKE ?", like, like, like, like)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	page := filter.Page
	if page <= 0 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize <= 0 {
		pageSize = 100
	}
	var rows []DNSRecordRow
	if err := q.Order("record_type asc, name asc, created_at asc").Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]state.DNSRecordEntity, 0, len(rows))
	for _, r := range rows {
		out = append(out, recordFromRow(r))
	}
	return out, total, nil
}

func (s *Store) ListAllZoneRecords(ctx context.Context, zoneID string) ([]state.DNSRecordEntity, error) {
	var rows []DNSRecordRow
	if err := s.db.WithContext(ctx).Where("zone_id = ?", zoneID).Order("record_type asc, name asc, created_at asc").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]state.DNSRecordEntity, 0, len(rows))
	for _, r := range rows {
		out = append(out, recordFromRow(r))
	}
	return out, nil
}

func (s *Store) GetRecord(ctx context.Context, id string) (*state.DNSRecordEntity, error) {
	var row DNSRecordRow
	err := s.db.WithContext(ctx).Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, state.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	rec := recordFromRow(row)
	return &rec, nil
}

func (s *Store) SaveRecord(ctx context.Context, rec *state.DNSRecordEntity) error {
	now := time.Now().UTC()
	if rec.ID == "" {
		rec.ID = uuid.NewString()
	}
	if rec.CreatedAt.IsZero() {
		rec.CreatedAt = now
	}
	rec.UpdatedAt = now
	row := recordToRow(*rec)
	return s.db.WithContext(ctx).Save(&row).Error
}

func (s *Store) ReplaceZoneRecords(ctx context.Context, zoneID string, recs []state.DNSRecordEntity) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("zone_id = ?", zoneID).Delete(&DNSRecordRow{}).Error; err != nil {
			return err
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
			row := recordToRow(recs[i])
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) DeleteRecord(ctx context.Context, zoneID, id string) error {
	res := s.db.WithContext(ctx).Where("zone_id = ? AND id = ?", zoneID, id).Delete(&DNSRecordRow{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return state.ErrNotFound
	}
	return nil
}

func (s *Store) CountAllRecords(ctx context.Context) (int64, error) {
	var total int64
	err := s.db.WithContext(ctx).Model(&DNSRecordRow{}).Count(&total).Error
	return total, err
}

func recordToRow(r state.DNSRecordEntity) DNSRecordRow {
	return DNSRecordRow{
		ID:               r.ID,
		ZoneID:           r.ZoneID,
		Name:             r.Name,
		RecordType:       r.RecordType,
		Content:          r.Content,
		TTL:              r.TTL,
		Proxied:          r.Proxied,
		Priority:         r.Priority,
		DataJSON:         r.DataJSON,
		Comment:          r.Comment,
		TagsJSON:         encodeSlice(r.Tags),
		Disabled:         r.Disabled,
		FlattenedIPsJSON: encodeSlice(r.FlattenedIPs),
		CreatedAt:        r.CreatedAt,
		UpdatedAt:        r.UpdatedAt,
	}
}

func recordFromRow(r DNSRecordRow) state.DNSRecordEntity {
	return state.DNSRecordEntity{
		ID:           r.ID,
		ZoneID:       r.ZoneID,
		Name:         r.Name,
		RecordType:   r.RecordType,
		Content:      r.Content,
		TTL:          r.TTL,
		Proxied:      r.Proxied,
		Priority:     r.Priority,
		DataJSON:     r.DataJSON,
		Comment:      r.Comment,
		Tags:         decodeSlice(r.TagsJSON),
		Disabled:     r.Disabled,
		FlattenedIPs: decodeSlice(r.FlattenedIPsJSON),
		CreatedAt:    r.CreatedAt,
		UpdatedAt:    r.UpdatedAt,
	}
}

// --- Revisions ---

func (s *Store) AddRevision(ctx context.Context, rev *state.RevisionEntity) error {
	if rev.ID == "" {
		rev.ID = uuid.NewString()
	}
	if rev.CreatedAt.IsZero() {
		rev.CreatedAt = time.Now().UTC()
	}
	row := RevisionRow{
		ID:              rev.ID,
		ZoneID:          rev.ZoneID,
		OldSerial:       rev.OldSerial,
		NewSerial:       rev.NewSerial,
		Summary:         rev.Summary,
		Actor:           rev.Actor,
		RecordsJSON:     rev.RecordsJSON,
		CompiledRRsJSON: rev.CompiledRRsJSON,
		DeletedRRsJSON:  encodeSlice(rev.DeletedRRs),
		AddedRRsJSON:    encodeSlice(rev.AddedRRs),
		CreatedAt:       rev.CreatedAt,
	}
	return s.db.WithContext(ctx).Create(&row).Error
}

func (s *Store) ListRevisions(ctx context.Context, zoneID string, limit int) ([]state.RevisionEntity, error) {
	if limit <= 0 {
		limit = 50
	}
	var rows []RevisionRow
	if err := s.db.WithContext(ctx).Where("zone_id = ?", zoneID).Order("new_serial desc, created_at desc").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]state.RevisionEntity, 0, len(rows))
	for _, r := range rows {
		out = append(out, state.RevisionEntity{
			ID:              r.ID,
			ZoneID:          r.ZoneID,
			OldSerial:       r.OldSerial,
			NewSerial:       r.NewSerial,
			Summary:         r.Summary,
			Actor:           r.Actor,
			RecordsJSON:     r.RecordsJSON,
			CompiledRRsJSON: r.CompiledRRsJSON,
			DeletedRRs:      decodeSlice(r.DeletedRRsJSON),
			AddedRRs:        decodeSlice(r.AddedRRsJSON),
			CreatedAt:       r.CreatedAt,
		})
	}
	return out, nil
}

func (s *Store) GetRevision(ctx context.Context, id string) (*state.RevisionEntity, error) {
	var r RevisionRow
	err := s.db.WithContext(ctx).Where("id = ?", id).First(&r).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, state.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &state.RevisionEntity{
		ID:              r.ID,
		ZoneID:          r.ZoneID,
		OldSerial:       r.OldSerial,
		NewSerial:       r.NewSerial,
		Summary:         r.Summary,
		Actor:           r.Actor,
		RecordsJSON:     r.RecordsJSON,
		CompiledRRsJSON: r.CompiledRRsJSON,
		DeletedRRs:      decodeSlice(r.DeletedRRsJSON),
		AddedRRs:        decodeSlice(r.AddedRRsJSON),
		CreatedAt:       r.CreatedAt,
	}, nil
}

// --- DNSSEC ---

func (s *Store) ListDNSSECKeys(ctx context.Context, zoneID string) ([]state.DNSSECKeyEntity, error) {
	var rows []DNSSECKeyRow
	if err := s.db.WithContext(ctx).Where("zone_id = ?", zoneID).Order("created_at desc").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]state.DNSSECKeyEntity, 0, len(rows))
	for _, r := range rows {
		out = append(out, state.DNSSECKeyEntity{
			ID:               r.ID,
			ZoneID:           r.ZoneID,
			Role:             r.Role,
			Algorithm:        r.Algorithm,
			Flags:            r.Flags,
			KeyTag:           r.KeyTag,
			PublicKey:        r.PublicKey,
			DNSKEYRR:         r.DNSKEYRR,
			PrivateKeySealed: r.PrivateKeySealed,
			DSRecord:         r.DSRecord,
			Digest:           r.Digest,
			DigestType:       r.DigestType,
			Active:           r.Active,
			CreatedAt:        r.CreatedAt,
		})
	}
	return out, nil
}

func (s *Store) SaveDNSSECKey(ctx context.Context, key *state.DNSSECKeyEntity) error {
	if key.ID == "" {
		key.ID = uuid.NewString()
	}
	if key.CreatedAt.IsZero() {
		key.CreatedAt = time.Now().UTC()
	}
	row := DNSSECKeyRow{
		ID:               key.ID,
		ZoneID:           key.ZoneID,
		Role:             key.Role,
		Algorithm:        key.Algorithm,
		Flags:            key.Flags,
		KeyTag:           key.KeyTag,
		PublicKey:        key.PublicKey,
		DNSKEYRR:         key.DNSKEYRR,
		PrivateKeySealed: key.PrivateKeySealed,
		DSRecord:         key.DSRecord,
		Digest:           key.Digest,
		DigestType:       key.DigestType,
		Active:           key.Active,
		CreatedAt:        key.CreatedAt,
	}
	return s.db.WithContext(ctx).Save(&row).Error
}

func (s *Store) DeleteZoneDNSSECKeys(ctx context.Context, zoneID string) error {
	return s.db.WithContext(ctx).Where("zone_id = ?", zoneID).Delete(&DNSSECKeyRow{}).Error
}

// --- Analytics & Audit ---

func (s *Store) AddAnalyticsSample(ctx context.Context, sample *state.AnalyticsSampleEntity) error {
	if sample.ID == "" {
		sample.ID = uuid.NewString()
	}
	if sample.Timestamp.IsZero() {
		sample.Timestamp = time.Now().UTC()
	}
	row := AnalyticsSampleRow{
		ID:         sample.ID,
		NodeID:     sample.NodeID,
		ZoneName:   sample.ZoneName,
		Timestamp:  sample.Timestamp,
		Queries:    sample.Queries,
		QPS:        sample.QPS,
		NXDOMAIN:   sample.NXDOMAIN,
		SERVFAIL:   sample.SERVFAIL,
		UDP:        sample.UDP,
		TCP:        sample.TCP,
		TLS:        sample.TLS,
		IPv4:       sample.IPv4,
		IPv6:       sample.IPv6,
		QTypesJSON: sample.QTypesJSON,
		RCodesJSON: sample.RCodesJSON,
	}
	return s.db.WithContext(ctx).Create(&row).Error
}

func (s *Store) ListAnalyticsSamples(ctx context.Context, zoneName string, since time.Time) ([]state.AnalyticsSampleEntity, error) {
	q := s.db.WithContext(ctx).Model(&AnalyticsSampleRow{}).Where("zone_name = ? AND timestamp >= ?", zoneName, since)
	var rows []AnalyticsSampleRow
	if err := q.Order("timestamp asc").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]state.AnalyticsSampleEntity, 0, len(rows))
	for _, r := range rows {
		out = append(out, state.AnalyticsSampleEntity{
			ID:         r.ID,
			NodeID:     r.NodeID,
			ZoneName:   r.ZoneName,
			Timestamp:  r.Timestamp,
			Queries:    r.Queries,
			QPS:        r.QPS,
			NXDOMAIN:   r.NXDOMAIN,
			SERVFAIL:   r.SERVFAIL,
			UDP:        r.UDP,
			TCP:        r.TCP,
			TLS:        r.TLS,
			IPv4:       r.IPv4,
			IPv6:       r.IPv6,
			QTypesJSON: r.QTypesJSON,
			RCodesJSON: r.RCodesJSON,
		})
	}
	return out, nil
}

func (s *Store) AddAuditLog(ctx context.Context, entry *state.AuditLogEntity) error {
	if entry.ID == "" {
		entry.ID = uuid.NewString()
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	row := AuditLogRow{
		ID:           entry.ID,
		ZoneID:       entry.ZoneID,
		Action:       entry.Action,
		ResourceType: entry.ResourceType,
		ResourceID:   entry.ResourceID,
		Actor:        entry.Actor,
		Summary:      entry.Summary,
		DetailJSON:   entry.DetailJSON,
		CreatedAt:    entry.CreatedAt,
	}
	return s.db.WithContext(ctx).Create(&row).Error
}

func (s *Store) ListAuditLogs(ctx context.Context, zoneID string, limit int) ([]state.AuditLogEntity, error) {
	if limit <= 0 {
		limit = 100
	}
	q := s.db.WithContext(ctx).Model(&AuditLogRow{})
	if z := strings.TrimSpace(zoneID); z != "" {
		q = q.Where("zone_id = ?", z)
	}
	var rows []AuditLogRow
	if err := q.Order("created_at desc").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]state.AuditLogEntity, 0, len(rows))
	for _, r := range rows {
		out = append(out, state.AuditLogEntity{
			ID:           r.ID,
			ZoneID:       r.ZoneID,
			Action:       r.Action,
			ResourceType: r.ResourceType,
			ResourceID:   r.ResourceID,
			Actor:        r.Actor,
			Summary:      r.Summary,
			DetailJSON:   r.DetailJSON,
			CreatedAt:    r.CreatedAt,
		})
	}
	return out, nil
}
