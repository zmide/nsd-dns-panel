package gormstore

import (
	"time"
)

type NodeRow struct {
	ID               string    `gorm:"primaryKey;size:64"`
	Name             string    `gorm:"size:128;not null"`
	Transport        string    `gorm:"size:16;not null"`
	ControlAddr      string    `gorm:"size:255;not null"`
	DNSAddr          string    `gorm:"size:255"`
	MetricsURL       string    `gorm:"size:512"`
	SyncMode         string    `gorm:"size:32;not null"`
	DefaultPattern   string    `gorm:"size:128"`
	ServerCertPEM    string    `gorm:"type:text"`
	ClientCertPEM    string    `gorm:"type:text"`
	ClientKeySealed  string    `gorm:"type:text"`
	TSIGKeyName      string    `gorm:"size:255"`
	TSIGAlgorithm    string    `gorm:"size:64"`
	TSIGSecretSealed string    `gorm:"type:text"`
	ZonesDir         string    `gorm:"size:512"`
	ZonefileTemplate string    `gorm:"size:255"`
	Healthy          bool      `gorm:"not null;default:false"`
	NSDVersion       string    `gorm:"size:64"`
	Verbosity        int       `gorm:"not null;default:0"`
	Ratelimit        int       `gorm:"not null;default:0"`
	ZoneCount        int       `gorm:"not null;default:0"`
	LastError        string    `gorm:"type:text"`
	LastCheckedAt    time.Time
	CreatedAt        time.Time `gorm:"not null"`
	UpdatedAt        time.Time `gorm:"not null"`
}

func (NodeRow) TableName() string { return "nsd_nodes" }

type ZoneRow struct {
	ID               string    `gorm:"primaryKey;size:64"`
	Name             string    `gorm:"uniqueIndex;size:255;not null"`
	Pattern          string    `gorm:"size:128"`
	Paused           bool      `gorm:"not null;default:false"`
	Serial           uint32    `gorm:"not null;default:1"`
	PrimaryNS        string    `gorm:"size:255"`
	AdminEmail       string    `gorm:"size:255"`
	SOARefresh       uint32    `gorm:"not null;default:10000"`
	SOARetry         uint32    `gorm:"not null;default:2400"`
	SOAExpire        uint32    `gorm:"not null;default:604800"`
	SOAMinimum       uint32    `gorm:"not null;default:1800"`
	DefaultTTL       uint32    `gorm:"not null;default:300"`
	FlattenMode      string    `gorm:"size:32;not null;default:'apex'"`
	ProxyIPv4JSON    string    `gorm:"type:text"`
	ProxyIPv6JSON    string    `gorm:"type:text"`
	ProxyCNAMETarget string    `gorm:"size:255"`
	CatalogEnabled   bool      `gorm:"not null;default:false"`
	CatalogGroup     string    `gorm:"size:128"`
	DNSSECEnabled    bool      `gorm:"not null;default:false"`
	NameserversJSON  string    `gorm:"type:text"`
	SyncStatus       string    `gorm:"size:32;not null;default:'synced'"`
	SyncedNodes      int       `gorm:"not null;default:0"`
	TotalNodes       int       `gorm:"not null;default:0"`
	NodeStatusesJSON string    `gorm:"type:text"`
	CreatedAt        time.Time `gorm:"not null"`
	UpdatedAt        time.Time `gorm:"not null"`
}

func (ZoneRow) TableName() string { return "zones" }

type DNSRecordRow struct {
	ID               string    `gorm:"primaryKey;size:64"`
	ZoneID           string    `gorm:"index;size:64;not null"`
	Name             string    `gorm:"index;size:255;not null"`
	RecordType       string    `gorm:"index;size:32;not null"`
	Content          string    `gorm:"type:text;not null"`
	TTL              uint32    `gorm:"not null;default:1"`
	Proxied          bool      `gorm:"not null;default:false"`
	Priority         *int
	DataJSON         string    `gorm:"type:text"`
	Comment          string    `gorm:"type:text"`
	TagsJSON         string    `gorm:"type:text"`
	Disabled         bool      `gorm:"not null;default:false"`
	FlattenedIPsJSON string    `gorm:"type:text"`
	CreatedAt        time.Time `gorm:"not null"`
	UpdatedAt        time.Time `gorm:"not null"`
}

func (DNSRecordRow) TableName() string { return "dns_records" }

type RevisionRow struct {
	ID              string    `gorm:"primaryKey;size:64"`
	ZoneID          string    `gorm:"index;size:64;not null"`
	OldSerial       uint32    `gorm:"not null"`
	NewSerial       uint32    `gorm:"not null"`
	Summary         string    `gorm:"size:512"`
	Actor           string    `gorm:"size:128"`
	RecordsJSON     string    `gorm:"type:text"`
	CompiledRRsJSON string    `gorm:"type:text"`
	DeletedRRsJSON  string    `gorm:"type:text"`
	AddedRRsJSON    string    `gorm:"type:text"`
	CreatedAt       time.Time `gorm:"index;not null"`
}

func (RevisionRow) TableName() string { return "zone_revisions" }

type DNSSECKeyRow struct {
	ID               string    `gorm:"primaryKey;size:64"`
	ZoneID           string    `gorm:"index;size:64;not null"`
	Role             string    `gorm:"size:16;not null"`
	Algorithm        uint8     `gorm:"not null"`
	Flags            uint16    `gorm:"not null"`
	KeyTag           uint16    `gorm:"not null"`
	PublicKey        string    `gorm:"type:text;not null"`
	DNSKEYRR         string    `gorm:"type:text;not null"`
	PrivateKeySealed string    `gorm:"type:text;not null"`
	DSRecord         string    `gorm:"type:text"`
	Digest           string    `gorm:"size:256"`
	DigestType       uint8     `gorm:"not null"`
	Active           bool      `gorm:"not null;default:true"`
	CreatedAt        time.Time `gorm:"not null"`
}

func (DNSSECKeyRow) TableName() string { return "dnssec_keys" }

type AnalyticsSampleRow struct {
	ID         string    `gorm:"primaryKey;size:64"`
	NodeID     string    `gorm:"index;size:64;not null"`
	ZoneName   string    `gorm:"index;size:255"`
	Timestamp  time.Time `gorm:"index;not null"`
	Queries    int64     `gorm:"not null"`
	QPS        float64   `gorm:"not null"`
	NXDOMAIN   int64     `gorm:"not null"`
	SERVFAIL   int64     `gorm:"not null"`
	UDP        int64     `gorm:"not null"`
	TCP        int64     `gorm:"not null"`
	TLS        int64     `gorm:"not null"`
	IPv4       int64     `gorm:"not null"`
	IPv6       int64     `gorm:"not null"`
	QTypesJSON string    `gorm:"type:text"`
	RCodesJSON string    `gorm:"type:text"`
}

func (AnalyticsSampleRow) TableName() string { return "analytics_samples" }

type AuditLogRow struct {
	ID           string    `gorm:"primaryKey;size:64"`
	ZoneID       string    `gorm:"index;size:64"`
	Action       string    `gorm:"size:128;not null"`
	ResourceType string    `gorm:"size:64;not null"`
	ResourceID   string    `gorm:"size:128"`
	Actor        string    `gorm:"size:128"`
	Summary      string    `gorm:"size:512"`
	DetailJSON   string    `gorm:"type:text"`
	CreatedAt    time.Time `gorm:"index;not null"`
}

func (AuditLogRow) TableName() string { return "audit_logs" }

// AllModels returns all GORM schema models for migration drift testing.
func AllModels() []any {
	return []any{
		&NodeRow{},
		&ZoneRow{},
		&DNSRecordRow{},
		&RevisionRow{},
		&DNSSECKeyRow{},
		&AnalyticsSampleRow{},
		&AuditLogRow{},
	}
}
