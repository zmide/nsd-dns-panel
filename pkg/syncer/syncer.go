package syncer

import (
	"context"

	"github.com/miekg/dns"
	"github.com/zmide/nsd-dns-panel/pkg/dnszone"
)

// NodeEndpoint holds decrypted connection parameters for one target NSD node.
type NodeEndpoint struct {
	ID               string
	Name             string
	Transport        string // "tls" | "unix"
	ControlAddr      string
	DNSAddr          string
	MetricsURL       string
	SyncMode         string // "primary" | "zonefile"
	DefaultPattern   string
	ServerCertPEM    []byte
	ClientCertPEM    []byte
	ClientKeyPEM     []byte
	TSIGKeyName      string
	TSIGAlgorithm    string
	TSIGSecret       string
	ZonesDir         string
	ZonefileTemplate string
}

// PublishedZone bundles compiled zone RRs and IXFR diff payload for publication.
type PublishedZone struct {
	Zone        dnszone.ZoneConfig
	Pattern     string
	OldSerial   uint32
	NewSerial   uint32
	CompiledRRs []dns.RR
	DeletedRRs  []dns.RR
	AddedRRs    []dns.RR
	Comments    map[string]string
}

// NodeSyncOutcome reports synchronization status for one zone on one NSD node.
type NodeSyncOutcome struct {
	NodeID       string
	NodeName     string
	State        string
	ServedSerial uint32
	CommitSerial uint32
	Synced       bool
	Error        string
}

// Driver abstracts how compiled DNS zones propagate into NSD nodes
// (e.g. sync.primary Hidden Primary AXFR/IXFR+NOTIFY vs sync.zonefile atomic writer).
type Driver interface {
	Name() string
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
	PrimaryListenAddr() string
	CatalogZoneName() string
	PublishZone(ctx context.Context, pub PublishedZone, nodes []NodeEndpoint, force bool) []NodeSyncOutcome
	DeleteZone(ctx context.Context, zoneName string, nodes []NodeEndpoint) []NodeSyncOutcome
	VerifyNodeZone(ctx context.Context, zoneName string, expectedSerial uint32, node NodeEndpoint) NodeSyncOutcome
	UpdateCatalog(ctx context.Context, members []dnszone.CatalogMember, nodes []NodeEndpoint) error
}
