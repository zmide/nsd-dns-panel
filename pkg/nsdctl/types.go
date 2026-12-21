package nsdctl

import (
	"fmt"
	"time"
)

const (
	DefaultPort           = 8952
	ProtocolVersion       = 1
	ProtocolPrefix        = "NSDCT1 "
	MaxCommandLineBytes   = 1023
	MaxStreamLineBytes    = 2047
	NSDServerMaxActive    = 10
	DefaultMaxConcurrency = 8
	DefaultConnectTimeout = 5 * time.Second
	DefaultCommandTimeout = 30 * time.Second
)

// Transport selects how nsdctl communicates with NSD.
type Transport string

const (
	TransportTLS  Transport = "tls"
	TransportUnix Transport = "unix"
)

// Config configures a Client targeting one NSD instance.
type Config struct {
	Transport      Transport
	Addr           string // host:port for TLS (default port 8952), or /path/to/nsd.sock for Unix
	ServerCertPEM  []byte // nsd_server.pem (CA & pinned server cert)
	ClientCertPEM  []byte // nsd_control.pem
	ClientKeyPEM   []byte // nsd_control.key
	ConnectTimeout time.Duration
	CommandTimeout time.Duration
	MaxConcurrency int64 // clamped to [1, NSDServerMaxActive], default DefaultMaxConcurrency
}

// ControlError is returned when NSD replies with an error or warning condition.
type ControlError struct {
	Command string
	Output  string
}

func (e *ControlError) Error() string {
	return fmt.Sprintf("nsdctl %s: %s", e.Command, e.Output)
}

// ServerStatus represents the response from `status`.
type ServerStatus struct {
	Version   string
	Verbosity int
	Ratelimit int
	Raw       string
}

// ZoneStatus represents one zone block returned by `zonestatus [<zone>]`.
type ZoneStatus struct {
	Zone            string
	Pattern         string
	State           string // primary, ok, expired, refreshing, old-serial, future-serial
	Role            string // primary or secondary
	ServedSerial    uint32
	ServedSince     string
	CommitSerial    uint32
	CommitSince     string
	NotifiedSerial  uint32
	NotifiedSince   string
	Wait            string
	Transfer        string
	Notify          string
	CatalogRole     string // consumer, producer, or ""
	CatalogSerial   uint32
	CatalogMembers  int
	CatalogInvalid  string
	CatalogMemberID string
}

// StatBlock holds query counters for either the whole server or a zonestats group.
type StatBlock struct {
	TotalQueries uint64
	QTypes       map[string]uint64
	Opcodes      map[string]uint64
	QClasses     map[string]uint64
	RCodes       map[string]uint64
	EDNS         uint64
	EDNSErr      uint64
	UDP          uint64
	UDP6         uint64
	TCP          uint64
	TCP6         uint64
	TLS          uint64
	TLS6         uint64
	AnswerWoAA   uint64
	RxErr        uint64
	TxErr        uint64
	RAXFR        uint64
	RIXFR        uint64
	Truncated    uint64
	Dropped      uint64
}

// StatsReport represents the parsed output of `stats` or `stats_noreset`.
type StatsReport struct {
	Raw           map[string]string
	ServerQueries []uint64
	UptimeSec     float64
	ElapsedSec    float64
	SizeDBDisk    uint64
	SizeDBMem     uint64
	SizeXfrdMem   uint64
	SizeCfgDisk   uint64
	SizeCfgMem    uint64
	ZonePrimary   uint64
	ZoneSecondary uint64
	Total         StatBlock
	Zones         map[string]*StatBlock
}

// TSIGKey represents one entry from `print_tsig`.
type TSIGKey struct {
	Name      string
	Secret    string
	Algorithm string
}

// CookieSecret represents one active or staging secret from `print_cookie_secrets`.
type CookieSecret struct {
	Status string // active, staging, staging[N]
	Secret string
}

// CookieSecretState represents the response from `print_cookie_secrets`.
type CookieSecretState struct {
	Source  string
	Secrets []CookieSecret
}

// ZoneSpec is one input row for `addzones`.
type ZoneSpec struct {
	Zone    string
	Pattern string
}

// BatchResult represents the outcome of `addzones` or `delzones`.
type BatchResult struct {
	Succeeded     []string
	Errors        []string
	ReportedCount int
	Raw           string
}
