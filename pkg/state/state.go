package state

import (
	"context"
	"errors"
	"time"
)

var (
	ErrNotFound = errors.New("state: record not found")
	ErrConflict = errors.New("state: record already exists")
)

// NodeEntity is a persisted NSD node configuration (secrets stored sealed).
type NodeEntity struct {
	ID                 string
	Name               string
	Transport          string
	ControlAddr        string
	DNSAddr            string
	MetricsURL         string
	SyncMode           string
	DefaultPattern     string
	ServerCertPEM      string
	ClientCertPEM      string
	ClientKeySealed    string
	TSIGKeyName        string
	TSIGAlgorithm      string
	TSIGSecretSealed   string
	ZonesDir           string
	ZonefileTemplate   string
	Healthy            bool
	NSDVersion         string
	Verbosity          int
	Ratelimit          int
	ZoneCount          int
	LastError          string
	LastCheckedAt      time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// ZoneEntity is a persisted Cloudflare-style authoritative DNS zone.
type ZoneEntity struct {
	ID               string
	Name             string
	Pattern          string
	Paused           bool
	Serial           uint32
	PrimaryNS        string
	AdminEmail       string
	SOARefresh       uint32
	SOARetry         uint32
	SOAExpire        uint32
	SOAMinimum       uint32
	DefaultTTL       uint32
	FlattenMode      string
	ProxyIPv4Pool    []string
	ProxyIPv6Pool    []string
	ProxyCNAMETarget string
	CatalogEnabled   bool
	CatalogGroup     string
	DNSSECEnabled    bool
	Nameservers      []string
	SyncStatus       string
	SyncedNodes      int
	TotalNodes       int
	NodeStatusesJSON string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// DNSRecordEntity is a persisted DNS RR row.
type DNSRecordEntity struct {
	ID           string
	ZoneID       string
	Name         string
	RecordType   string
	Content      string
	TTL          uint32
	Proxied      bool
	Priority     *int
	DataJSON     string
	Comment      string
	Tags         []string
	Disabled     bool
	FlattenedIPs []string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// RevisionEntity captures an immutable zone change snapshot & IXFR diff.
type RevisionEntity struct {
	ID              string
	ZoneID          string
	OldSerial       uint32
	NewSerial       uint32
	Summary         string
	Actor           string
	RecordsJSON     string // full logical DNSRecordEntity list snapshot for rollback
	CompiledRRsJSON string // compiled dns.RR presentation lines
	DeletedRRs      []string
	AddedRRs        []string
	CreatedAt       time.Time
}

// DNSSECKeyEntity stores KSK/ZSK key material (private key sealed).
type DNSSECKeyEntity struct {
	ID               string
	ZoneID           string
	Role             string // "KSK" or "ZSK"
	Algorithm        uint8
	Flags            uint16
	KeyTag           uint16
	PublicKey        string
	DNSKEYRR         string
	PrivateKeySealed string
	DSRecord         string
	Digest           string
	DigestType       uint8
	Active           bool
	CreatedAt        time.Time
}

// AnalyticsSampleEntity stores periodic differential query traffic samples.
type AnalyticsSampleEntity struct {
	ID            string
	NodeID        string
	ZoneName      string // "" for global server counters
	Timestamp     time.Time
	Queries       int64
	QPS           float64
	NXDOMAIN      int64
	SERVFAIL      int64
	UDP           int64
	TCP           int64
	TLS           int64
	IPv4          int64
	IPv6          int64
	QTypesJSON    string
	RCodesJSON    string
}

// AuditLogEntity stores immutable control-plane audit entries.
type AuditLogEntity struct {
	ID           string
	ZoneID       string
	Action       string
	ResourceType string
	ResourceID   string
	Actor        string
	Summary      string
	DetailJSON   string
	CreatedAt    time.Time
}

// RecordFilter filters DNSRecordEntity queries.
type RecordFilter struct {
	ZoneID        string
	Search        string
	RecordType    string
	ProxiedFilter string // "", "proxied", "dns_only"
	Tag           string
	Page          int
	PageSize      int
}

// Store defines the persistence contract implemented by state.sqlite and state.memory.
type Store interface {
	Open(ctx context.Context) error
	Close() error

	// Nodes
	ListNodes(ctx context.Context) ([]NodeEntity, error)
	GetNode(ctx context.Context, id string) (*NodeEntity, error)
	SaveNode(ctx context.Context, node *NodeEntity) error
	DeleteNode(ctx context.Context, id string) error

	// Zones
	ListZones(ctx context.Context, search string) ([]ZoneEntity, error)
	GetZone(ctx context.Context, id string) (*ZoneEntity, error)
	GetZoneByName(ctx context.Context, name string) (*ZoneEntity, error)
	SaveZone(ctx context.Context, zone *ZoneEntity) error
	DeleteZone(ctx context.Context, id string) error

	// Records
	ListRecords(ctx context.Context, filter RecordFilter) ([]DNSRecordEntity, int64, error)
	ListAllZoneRecords(ctx context.Context, zoneID string) ([]DNSRecordEntity, error)
	GetRecord(ctx context.Context, id string) (*DNSRecordEntity, error)
	SaveRecord(ctx context.Context, rec *DNSRecordEntity) error
	ReplaceZoneRecords(ctx context.Context, zoneID string, recs []DNSRecordEntity) error
	DeleteRecord(ctx context.Context, zoneID, id string) error
	CountAllRecords(ctx context.Context) (int64, error)

	// Revisions
	AddRevision(ctx context.Context, rev *RevisionEntity) error
	ListRevisions(ctx context.Context, zoneID string, limit int) ([]RevisionEntity, error)
	GetRevision(ctx context.Context, id string) (*RevisionEntity, error)

	// DNSSEC
	ListDNSSECKeys(ctx context.Context, zoneID string) ([]DNSSECKeyEntity, error)
	SaveDNSSECKey(ctx context.Context, key *DNSSECKeyEntity) error
	DeleteZoneDNSSECKeys(ctx context.Context, zoneID string) error

	// Analytics & Audit
	AddAnalyticsSample(ctx context.Context, s *AnalyticsSampleEntity) error
	ListAnalyticsSamples(ctx context.Context, zoneName string, since time.Time) ([]AnalyticsSampleEntity, error)
	AddAuditLog(ctx context.Context, entry *AuditLogEntity) error
	ListAuditLogs(ctx context.Context, zoneID string, limit int) ([]AuditLogEntity, error)
}
