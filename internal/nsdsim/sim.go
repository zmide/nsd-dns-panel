// Package nsdsim implements a protocol-faithful NSD simulator speaking genuine
// TLS 1.3 mTLS NSDCT1 control protocol + authoritative UDP/TCP DNS + AXFR/IXFR/NOTIFY
// secondary transfers + live stats_noreset counters for end-to-end integration tests
// and local live-dig demonstrations.
package nsdsim

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/miekg/dns"
	"github.com/zmide/nsd-dns-panel/pkg/dnszone"
	"github.com/zmide/nsd-dns-panel/pkg/nsdctl"
	"github.com/zmide/nsd-dns-panel/pkg/nsdctl/dnstap"
)

// CertBundle holds freshly generated NSD-compatible mTLS certificates
// matching `nsd-control-setup` (nsd_server.pem with SAN=DNS:nsd, nsd_control.pem signed by it).
type CertBundle struct {
	ServerCertPEM []byte
	ServerKeyPEM  []byte
	ClientCertPEM []byte
	ClientKeyPEM  []byte
}

// GenerateCerts creates NSD-compatible self-signed mTLS certificates.
func GenerateCerts() (*CertBundle, error) {
	srvKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	srvTpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "nsd"},
		DNSNames:              []string{"nsd"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
	}
	srvDER, err := x509.CreateCertificate(rand.Reader, srvTpl, srvTpl, &srvKey.PublicKey, srvKey)
	if err != nil {
		return nil, err
	}
	srvCert, err := x509.ParseCertificate(srvDER)
	if err != nil {
		return nil, err
	}
	cliKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	cliTpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "nsd-control"},
		DNSNames:     []string{"nsd-control"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	cliDER, err := x509.CreateCertificate(rand.Reader, cliTpl, srvCert, &cliKey.PublicKey, srvKey)
	if err != nil {
		return nil, err
	}
	return &CertBundle{
		ServerCertPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srvDER}),
		ServerKeyPEM:  pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(srvKey)}),
		ClientCertPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cliDER}),
		ClientKeyPEM:  pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(cliKey)}),
	}, nil
}

type simZone struct {
	name         string
	pattern      string
	role         string // "primary" or "secondary"
	rrs          []dns.RR
	serial       uint32
	acquiredAt   time.Time
	queryCount   uint64
	qtypes       map[string]uint64
	rcodes       map[string]uint64
}

// Config configures a protocol-faithful NSD simulator instance.
type Config struct {
	ControlAddr  string
	DNSAddr      string
	PrimaryAddr  string // Upstream Hidden Primary for AXFR/IXFR
	MetricsAddr  string // Optional Prometheus HTTP /metrics listen addr
	DnstapTarget string // Optional dnstap collector target (Unix socket or host:port)
	TSIGKeyName  string
	TSIGSecret   string
	ZonesDir     string
	Certs        *CertBundle
}

// Simulator is a live NSD protocol simulator for end-to-end testing and demos.
type Simulator struct {
	cfg         Config
	bootTime    time.Time
	ctrlLn      net.Listener
	udpSrv      *dns.Server
	tcpSrv      *dns.Server
	metricsSrv  *http.Server
	metricsAddr string
	dtEmitter   *dnstap.Emitter
	ctrlAddr    string
	dnsAddr     string
	active      atomic.Int32

	mu            sync.RWMutex
	verbosity     int
	ratelimit     int
	zones         map[string]*simZone
	tsigKeys      map[string]nsdctl.TSIGKey
	cookieSecrets []string // index 0 = active, index 1 = staging
	udpQueries    uint64
	tcpQueries    uint64
	qtypes        map[string]uint64
	rcodes        map[string]uint64
}

// Start launches both the TLS 1.3 mTLS NSDCT1 control server and authoritative UDP/TCP DNS server.
func Start(cfg Config) (*Simulator, error) {
	if cfg.Certs == nil {
		var err error
		cfg.Certs, err = GenerateCerts()
		if err != nil {
			return nil, err
		}
	}
	if cfg.ControlAddr == "" {
		cfg.ControlAddr = "127.0.0.1:0"
	}
	if cfg.DNSAddr == "" {
		cfg.DNSAddr = "127.0.0.1:0"
	}

	srvCert, err := tls.X509KeyPair(cfg.Certs.ServerCertPEM, cfg.Certs.ServerKeyPEM)
	if err != nil {
		return nil, err
	}
	clientCAs := x509.NewCertPool()
	clientCAs.AppendCertsFromPEM(cfg.Certs.ServerCertPEM)
	tlsCfg := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{srvCert},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    clientCAs,
	}
	ctrlLn, err := tls.Listen("tcp", cfg.ControlAddr, tlsCfg)
	if err != nil {
		return nil, fmt.Errorf("nsdsim control listen: %w", err)
	}

	tcpLn, err := net.Listen("tcp", cfg.DNSAddr)
	if err != nil {
		_ = ctrlLn.Close()
		return nil, fmt.Errorf("nsdsim dns tcp listen: %w", err)
	}
	dnsAddr := tcpLn.Addr().String()
	udpPC, err := net.ListenPacket("udp", dnsAddr)
	if err != nil {
		_ = ctrlLn.Close()
		_ = tcpLn.Close()
		return nil, fmt.Errorf("nsdsim dns udp listen: %w", err)
	}

	sim := &Simulator{
		cfg:           cfg,
		bootTime:      time.Now(),
		ctrlLn:        ctrlLn,
		ctrlAddr:      ctrlLn.Addr().String(),
		dnsAddr:       dnsAddr,
		verbosity:     1,
		ratelimit:     200,
		zones:         make(map[string]*simZone),
		tsigKeys:      make(map[string]nsdctl.TSIGKey),
		cookieSecrets: []string{"0123456789abcdef0123456789abcdef"},
		qtypes:        make(map[string]uint64),
		rcodes:        make(map[string]uint64),
	}
	if cfg.TSIGKeyName != "" && cfg.TSIGSecret != "" {
		sim.tsigKeys[cfg.TSIGKeyName] = nsdctl.TSIGKey{
			Name:      cfg.TSIGKeyName,
			Secret:    cfg.TSIGSecret,
			Algorithm: "hmac-sha256",
		}
	}

	if cfg.DnstapTarget != "" {
		sim.dtEmitter = dnstap.NewEmitter(cfg.DnstapTarget)
	}
	if cfg.MetricsAddr != "" {
		mln, err := net.Listen("tcp", cfg.MetricsAddr)
		if err != nil {
			_ = ctrlLn.Close()
			_ = tcpLn.Close()
			_ = udpPC.Close()
			return nil, fmt.Errorf("nsdsim metrics listen: %w", err)
		}
		sim.metricsAddr = mln.Addr().String()
		mux := http.NewServeMux()
		mux.HandleFunc("/metrics", sim.handleMetricsHTTP)
		sim.metricsSrv = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
		go func(srv *http.Server, ln net.Listener) { _ = srv.Serve(ln) }(sim.metricsSrv, mln)
	}

	tcpReady := make(chan struct{})
	udpReady := make(chan struct{})
	sim.tcpSrv = &dns.Server{Listener: tcpLn, Handler: dns.HandlerFunc(sim.handleDNS), NotifyStartedFunc: func() { close(tcpReady) }}
	sim.udpSrv = &dns.Server{PacketConn: udpPC, Handler: dns.HandlerFunc(sim.handleDNS), NotifyStartedFunc: func() { close(udpReady) }}
	go func(s *dns.Server) { _ = s.ActivateAndServe() }(sim.tcpSrv)
	go func(s *dns.Server) { _ = s.ActivateAndServe() }(sim.udpSrv)
	<-tcpReady
	<-udpReady

	go sim.serveControl()
	return sim, nil
}

func (s *Simulator) ControlAddr() string { return s.ctrlAddr }
func (s *Simulator) DNSAddr() string     { return s.dnsAddr }
func (s *Simulator) MetricsAddr() string { return s.metricsAddr }
func (s *Simulator) Certs() *CertBundle  { return s.cfg.Certs }

func (s *Simulator) Stop(ctx context.Context) {
	_ = s.ctrlLn.Close()
	if s.metricsSrv != nil {
		_ = s.metricsSrv.Shutdown(ctx)
	}
	if s.dtEmitter != nil {
		_ = s.dtEmitter.Close()
	}
	if s.tcpSrv != nil {
		_ = s.tcpSrv.ShutdownContext(ctx)
	}
	if s.udpSrv != nil {
		_ = s.udpSrv.ShutdownContext(ctx)
	}
}

func (s *Simulator) serveControl() {
	for {
		conn, err := s.ctrlLn.Accept()
		if err != nil {
			return
		}
		if s.active.Add(1) > nsdctl.NSDServerMaxActive {
			s.active.Add(-1)
			_ = conn.Close()
			continue
		}
		go s.handleControlConn(conn)
	}
}

func (s *Simulator) handleControlConn(conn net.Conn) {
	defer func() {
		s.active.Add(-1)
		_ = conn.Close()
	}()
	magic := make([]byte, 7)
	n, err := conn.Read(magic)
	if err != nil || n != 7 || string(magic) != "NSDCT1 " {
		return
	}
	br := bufio.NewReader(conn)
	line, err := br.ReadString('\n')
	if err != nil {
		return
	}
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) == 0 {
		_, _ = fmt.Fprint(conn, "error empty command\n")
		return
	}
	cmd := fields[0]
	args := fields[1:]

	switch cmd {
	case "status":
		s.mu.RLock()
		_, _ = fmt.Fprintf(conn, "version: 4.11.0-nsdsim\nverbosity: %d\nratelimit: %d\n", s.verbosity, s.ratelimit)
		s.mu.RUnlock()
	case "serverpid":
		_, _ = fmt.Fprintf(conn, "%d\n", os.Getpid())
	case "verbosity":
		if len(args) == 0 {
			s.mu.RLock()
			_, _ = fmt.Fprintf(conn, "verbosity %d\n", s.verbosity)
			s.mu.RUnlock()
			return
		}
		var v int
		if _, err := fmt.Sscanf(args[0], "%d", &v); err != nil {
			_, _ = fmt.Fprintf(conn, "error in verbosity number syntax: %s\n", args[0])
			return
		}
		s.mu.Lock()
		s.verbosity = v
		s.mu.Unlock()
		_, _ = fmt.Fprint(conn, "ok\n")
	case "addzone":
		if len(args) < 2 {
			_, _ = fmt.Fprint(conn, "error could not find next argument\n")
			return
		}
		zn := dnszone.NormalizeZoneName(args[0])
		pat := args[1]
		role := "secondary"
		if strings.Contains(strings.ToLower(pat), "primary") || strings.Contains(strings.ToLower(pat), "master") {
			role = "primary"
		}
		s.mu.Lock()
		if _, exists := s.zones[zn]; exists {
			s.mu.Unlock()
			_, _ = fmt.Fprintf(conn, "zone %s already exists\nok\n", zn)
			return
		}
		s.zones[zn] = &simZone{
			name:   zn,
			pattern: pat,
			role:   role,
			qtypes: make(map[string]uint64),
			rcodes: make(map[string]uint64),
		}
		s.mu.Unlock()
		if role == "secondary" && s.cfg.PrimaryAddr != "" {
			go s.pullZone(zn, true)
		} else if role == "primary" {
			_ = s.loadZonefile(zn)
		}
		_, _ = fmt.Fprint(conn, "ok\n")
	case "delzone":
		if len(args) < 1 {
			_, _ = fmt.Fprint(conn, "error missing zone\n")
			return
		}
		zn := dnszone.NormalizeZoneName(args[0])
		s.mu.Lock()
		if _, ok := s.zones[zn]; !ok {
			s.mu.Unlock()
			_, _ = fmt.Fprintf(conn, "warning zone %s not present\n", zn)
			return
		}
		delete(s.zones, zn)
		s.mu.Unlock()
		_, _ = fmt.Fprint(conn, "ok\n")
	case "changezone":
		if len(args) < 2 {
			_, _ = fmt.Fprint(conn, "error missing argument\n")
			return
		}
		zn := dnszone.NormalizeZoneName(args[0])
		s.mu.Lock()
		if z, ok := s.zones[zn]; ok {
			z.pattern = args[1]
		} else {
			s.zones[zn] = &simZone{name: zn, pattern: args[1], role: "secondary", qtypes: make(map[string]uint64), rcodes: make(map[string]uint64)}
		}
		s.mu.Unlock()
		_, _ = fmt.Fprint(conn, "ok\n")
	case "addzones":
		added := 0
		for {
			l, rerr := br.ReadString('\n')
			if rerr != nil {
				break
			}
			l = strings.TrimRight(l, "\r\n")
			if strings.HasPrefix(l, "\x04") {
				break
			}
			parts := strings.Fields(l)
			if len(parts) < 2 {
				_, _ = fmt.Fprintf(conn, "error for input line '%s'\n", l)
				continue
			}
			zn := dnszone.NormalizeZoneName(parts[0])
			pat := parts[1]
			role := "secondary"
			if strings.Contains(strings.ToLower(pat), "primary") || strings.Contains(strings.ToLower(pat), "master") {
				role = "primary"
			}
			s.mu.Lock()
			if _, exists := s.zones[zn]; !exists {
				s.zones[zn] = &simZone{name: zn, pattern: pat, role: role, qtypes: make(map[string]uint64), rcodes: make(map[string]uint64)}
			}
			s.mu.Unlock()
			_, _ = fmt.Fprintf(conn, "added: %s %s\n", zn, pat)
			added++
		}
		_, _ = fmt.Fprintf(conn, "added %d zones\n", added)
	case "delzones":
		deleted := 0
		for {
			l, rerr := br.ReadString('\n')
			if rerr != nil {
				break
			}
			l = strings.TrimRight(l, "\r\n")
			if strings.HasPrefix(l, "\x04") {
				break
			}
			zn := dnszone.NormalizeZoneName(strings.TrimSpace(l))
			s.mu.Lock()
			_, ok := s.zones[zn]
			if ok {
				delete(s.zones, zn)
			}
			s.mu.Unlock()
			if !ok {
				_, _ = fmt.Fprintf(conn, "warning zone %s not present\n", zn)
				continue
			}
			_, _ = fmt.Fprintf(conn, "removed: %s\n", zn)
			deleted++
		}
		_, _ = fmt.Fprintf(conn, "deleted %d zones\n", deleted)
	case "transfer", "force_transfer":
		force := cmd == "force_transfer"
		if len(args) > 0 {
			zn := dnszone.NormalizeZoneName(args[0])
			s.pullZone(zn, force)
			_, _ = fmt.Fprint(conn, "ok\n")
			return
		}
		s.mu.RLock()
		names := make([]string, 0, len(s.zones))
		for k := range s.zones {
			names = append(names, k)
		}
		s.mu.RUnlock()
		for _, zn := range names {
			s.pullZone(zn, force)
		}
		_, _ = fmt.Fprintf(conn, "ok, %d zones\n", len(names))
	case "reload":
		if len(args) > 0 {
			_ = s.loadZonefile(dnszone.NormalizeZoneName(args[0]))
		} else {
			s.mu.RLock()
			names := make([]string, 0, len(s.zones))
			for k := range s.zones {
				names = append(names, k)
			}
			s.mu.RUnlock()
			for _, zn := range names {
				_ = s.loadZonefile(zn)
			}
		}
		_, _ = fmt.Fprint(conn, "ok\n")
	case "write", "notify", "log_reopen", "reconfig", "repattern":
		_, _ = fmt.Fprint(conn, "ok\n")
	case "zonestatus":
		s.writeZoneStatus(conn, args)
	case "stats_noreset", "stats":
		s.writeStats(conn)
	case "print_tsig":
		s.mu.RLock()
		for _, k := range s.tsigKeys {
			if len(args) == 0 || args[0] == k.Name {
				_, _ = fmt.Fprintf(conn, "key: name: %q secret: %q algorithm: %s\n", k.Name, k.Secret, k.Algorithm)
			}
		}
		s.mu.RUnlock()
	case "add_tsig":
		if len(args) < 2 {
			_, _ = fmt.Fprint(conn, "error: missing argument\n")
			return
		}
		algo := "hmac-sha256"
		if len(args) >= 3 {
			algo = args[2]
		}
		s.mu.Lock()
		s.tsigKeys[args[0]] = nsdctl.TSIGKey{Name: args[0], Secret: args[1], Algorithm: algo}
		s.mu.Unlock()
		_, _ = fmt.Fprint(conn, "ok\n")
	case "update_tsig":
		if len(args) < 2 {
			_, _ = fmt.Fprint(conn, "error: missing argument\n")
			return
		}
		s.mu.Lock()
		k, ok := s.tsigKeys[args[0]]
		if !ok {
			s.mu.Unlock()
			_, _ = fmt.Fprintf(conn, "error: no such key with name: %s\n", args[0])
			return
		}
		k.Secret = args[1]
		s.tsigKeys[args[0]] = k
		s.mu.Unlock()
		_, _ = fmt.Fprint(conn, "ok\n")
	case "del_tsig":
		if len(args) < 1 {
			_, _ = fmt.Fprint(conn, "error: missing argument\n")
			return
		}
		s.mu.Lock()
		delete(s.tsigKeys, args[0])
		s.mu.Unlock()
		_, _ = fmt.Fprint(conn, "ok\n")
	case "assoc_tsig":
		_, _ = fmt.Fprint(conn, "ok\n")
	case "print_cookie_secrets":
		s.mu.RLock()
		_, _ = fmt.Fprint(conn, "source : \"/var/db/nsd/nsd_cookiesecrets.txt\"\n")
		for i, sec := range s.cookieSecrets {
			if i == 0 {
				_, _ = fmt.Fprintf(conn, "active : %s\n", sec)
			} else {
				_, _ = fmt.Fprintf(conn, "staging: %s\n", sec)
			}
		}
		s.mu.RUnlock()
	case "add_cookie_secret":
		if len(args) < 1 || len(args[0]) != 32 {
			_, _ = fmt.Fprint(conn, "invalid cookie secret: invalid argument length\n")
			return
		}
		s.mu.Lock()
		if len(s.cookieSecrets) == 0 {
			s.cookieSecrets = []string{args[0]}
		} else if len(s.cookieSecrets) == 1 {
			s.cookieSecrets = append(s.cookieSecrets, args[0])
		} else {
			s.cookieSecrets[1] = args[0]
		}
		s.mu.Unlock()
		_, _ = fmt.Fprint(conn, "ok\n")
	case "activate_cookie_secret":
		s.mu.Lock()
		if len(s.cookieSecrets) < 2 {
			s.mu.Unlock()
			_, _ = fmt.Fprint(conn, "error: no staging cookie secret to activate\n")
			return
		}
		s.cookieSecrets[0], s.cookieSecrets[1] = s.cookieSecrets[1], s.cookieSecrets[0]
		s.mu.Unlock()
		_, _ = fmt.Fprint(conn, "ok\n")
	case "drop_cookie_secret":
		s.mu.Lock()
		if len(s.cookieSecrets) < 2 {
			s.mu.Unlock()
			_, _ = fmt.Fprint(conn, "error: can not drop the currently active cookie secret\n")
			return
		}
		s.cookieSecrets = s.cookieSecrets[:1]
		s.mu.Unlock()
		_, _ = fmt.Fprint(conn, "ok\n")
	default:
		_, _ = fmt.Fprintf(conn, "error unknown command '%s'\n", cmd)
	}
}

func (s *Simulator) writeZoneStatus(conn net.Conn, args []string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var list []*simZone
	if len(args) > 0 {
		zn := dnszone.NormalizeZoneName(args[0])
		z, ok := s.zones[zn]
		if !ok {
			_, _ = fmt.Fprintf(conn, "error zone %s not configured\n", args[0])
			return
		}
		list = []*simZone{z}
	} else {
		for _, z := range s.zones {
			list = append(list, z)
		}
		slices.SortFunc(list, func(a, b *simZone) int { return strings.Compare(a.name, b.name) })
	}
	for _, z := range list {
		_, _ = fmt.Fprintf(conn, "zone:\t%s\n\tpattern: %s\n", z.name, z.pattern)
		if z.role == "primary" {
			_, _ = fmt.Fprint(conn, "\tstate: primary\n")
			continue
		}
		_, _ = fmt.Fprint(conn, "\tstate: ok\n")
		if z.serial > 0 {
			ts := z.acquiredAt.UTC().Format("2006-01-02T15:04:05")
			_, _ = fmt.Fprintf(conn, "\tserved-serial: \"%d since %s\"\n\tcommit-serial: \"%d since %s\"\n", z.serial, ts, z.serial, ts)
		} else {
			_, _ = fmt.Fprint(conn, "\tserved-serial: none\n\tcommit-serial: none\n")
		}
	}
}

func (s *Simulator) writeStats(conn net.Conn) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	total := s.udpQueries + s.tcpQueries
	uptime := time.Since(s.bootTime).Seconds()
	_, _ = fmt.Fprintf(conn, "server0.queries=%d\nnum.queries=%d\ntime.boot=%.6f\ntime.elapsed=1.000000\n", total, total, uptime)
	for qt, cnt := range s.qtypes {
		_, _ = fmt.Fprintf(conn, "num.type.%s=%d\n", qt, cnt)
	}
	for rc, cnt := range s.rcodes {
		_, _ = fmt.Fprintf(conn, "num.rcode.%s=%d\n", rc, cnt)
	}
	_, _ = fmt.Fprintf(conn, "num.udp=%d\nnum.udp6=0\nnum.tcp=%d\nnum.tcp6=0\nnum.tls=0\nnum.tls6=0\n", s.udpQueries, s.tcpQueries)
	var pri, sec uint64
	for _, z := range s.zones {
		if z.role == "primary" {
			pri++
		} else {
			sec++
		}
	}
	_, _ = fmt.Fprintf(conn, "zone.primary=%d\nzone.secondary=%d\n", pri, sec)
	for _, z := range s.zones {
		_, _ = fmt.Fprintf(conn, "%s.num.queries=%d\n", z.name, z.queryCount)
		for qt, cnt := range z.qtypes {
			_, _ = fmt.Fprintf(conn, "%s.num.type.%s=%d\n", z.name, qt, cnt)
		}
		for rc, cnt := range z.rcodes {
			_, _ = fmt.Fprintf(conn, "%s.num.rcode.%s=%d\n", z.name, rc, cnt)
		}
	}
}

func (s *Simulator) pullZone(zoneName string, forceAXFR bool) {
	if s.cfg.PrimaryAddr == "" {
		return
	}
	tr := new(dns.Transfer)
	msg := new(dns.Msg)
	fqdn := dns.Fqdn(zoneName)
	msg.SetAxfr(fqdn)
	if !forceAXFR {
		s.mu.RLock()
		z := s.zones[zoneName]
		var curSerial uint32
		if z != nil {
			curSerial = z.serial
		}
		s.mu.RUnlock()
		if curSerial > 0 {
			msg.SetIxfr(fqdn, curSerial, "ns1."+fqdn, "hostmaster."+fqdn)
		}
	}
	if s.cfg.TSIGKeyName != "" && s.cfg.TSIGSecret != "" {
		keyFQDN := dns.Fqdn(strings.ToLower(s.cfg.TSIGKeyName))
		tr.TsigSecret = map[string]string{keyFQDN: s.cfg.TSIGSecret}
		msg.SetTsig(keyFQDN, dns.HmacSHA256, 300, time.Now().Unix())
	}

	ch, err := tr.In(msg, s.cfg.PrimaryAddr)
	if err != nil {
		return
	}
	var raw []dns.RR
	for env := range ch {
		if env.Error != nil {
			return
		}
		raw = append(raw, env.RR...)
	}
	if len(raw) == 0 {
		return
	}
	s.applyTransfer(zoneName, raw)
}

func (s *Simulator) applyTransfer(zoneName string, raw []dns.RR) {
	soaFirst, ok := raw[0].(*dns.SOA)
	if !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	z, exists := s.zones[zoneName]
	if !exists {
		return
	}
	// If single SOA returned, already up-to-date.
	if len(raw) == 1 {
		z.serial = soaFirst.Serial
		z.acquiredAt = time.Now().UTC()
		return
	}
	// Detect IXFR (second RR is an older SOA) vs AXFR.
	if len(raw) >= 4 {
		if oldSOA, isIXFR := raw[1].(*dns.SOA); isIXFR && oldSOA.Serial == z.serial {
			// Apply incremental IXFR sequence: [newSOA, (oldSOA, dels..., stepSOA, adds...)..., newSOA]
			curMap := make(map[string]dns.RR, len(z.rrs))
			for _, rr := range z.rrs {
				if rr.Header().Rrtype != dns.TypeSOA {
					curMap[dnszone.CanonicalRRKey(rr)] = rr
				}
			}
			i := 1
			for i < len(raw)-1 {
				if _, ok := raw[i].(*dns.SOA); !ok {
					break
				}
				i++ // skip oldSOA -> read deletions until next SOA
				for i < len(raw)-1 {
					if _, isSOA := raw[i].(*dns.SOA); isSOA {
						break
					}
					delete(curMap, dnszone.CanonicalRRKey(raw[i]))
					i++
				}
				if i < len(raw)-1 {
					i++ // skip new step SOA -> read additions until next SOA
				}
				for i < len(raw)-1 {
					if _, isSOA := raw[i].(*dns.SOA); isSOA {
						break
					}
					curMap[dnszone.CanonicalRRKey(raw[i])] = raw[i]
					i++
				}
			}
			nextRRs := make([]dns.RR, 0, len(curMap)+1)
			nextRRs = append(nextRRs, soaFirst)
			for _, rr := range curMap {
				nextRRs = append(nextRRs, rr)
			}
			z.rrs = nextRRs
			z.serial = soaFirst.Serial
			z.acquiredAt = time.Now().UTC()
			return
		}
	}

	// AXFR replacement: strip trailing duplicate SOA.
	rrs := raw
	if len(rrs) > 1 {
		if _, isSOA := rrs[len(rrs)-1].(*dns.SOA); isSOA {
			rrs = rrs[:len(rrs)-1]
		}
	}
	z.rrs = rrs
	z.serial = soaFirst.Serial
	z.acquiredAt = time.Now().UTC()
}

func (s *Simulator) loadZonefile(zoneName string) error {
	if s.cfg.ZonesDir == "" {
		return nil
	}
	p := filepath.Join(s.cfg.ZonesDir, zoneName+".zone")
	data, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	zp := dns.NewZoneParser(strings.NewReader(string(data)), dns.Fqdn(zoneName), p)
	var rrs []dns.RR
	var serial uint32
	for rr, ok := zp.Next(); ok; rr, ok = zp.Next() {
		rrs = append(rrs, rr)
		if soa, isSOA := rr.(*dns.SOA); isSOA {
			serial = soa.Serial
		}
	}
	if err := zp.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	if z, ok := s.zones[zoneName]; ok {
		z.rrs = rrs
		z.serial = serial
		z.acquiredAt = time.Now().UTC()
	}
	s.mu.Unlock()
	return nil
}

func (s *Simulator) handleDNS(w dns.ResponseWriter, r *dns.Msg) {
	m := new(dns.Msg)
	m.SetReply(r)
	if len(r.Question) == 0 {
		m.SetRcode(r, dns.RcodeFormatError)
		_ = w.WriteMsg(m)
		return
	}
	q := r.Question[0]
	if r.Opcode == dns.OpcodeNotify {
		zn := dnszone.NormalizeZoneName(q.Name)
		go s.pullZone(zn, false)
		m.Authoritative = true
		_ = w.WriteMsg(m)
		return
	}
	if r.Opcode == dns.OpcodeUpdate {
		m.SetRcode(r, dns.RcodeNotImplemented)
		_ = w.WriteMsg(m)
		return
	}

	s.mu.Lock()
	if w.LocalAddr().Network() == "tcp" {
		s.tcpQueries++
	} else {
		s.udpQueries++
	}
	qtName := dns.TypeToString[q.Qtype]
	if qtName == "" {
		qtName = fmt.Sprintf("TYPE%d", q.Qtype)
	}
	s.qtypes[qtName]++

	z := s.findZoneLocked(strings.ToLower(q.Name))
	if z == nil {
		s.rcodes["REFUSED"]++
		s.mu.Unlock()
		m.SetRcode(r, dns.RcodeRefused)
		_ = w.WriteMsg(m)
		return
	}

	m.Authoritative = true
	var soa *dns.SOA
	var answers []dns.RR
	nameExists := false
	for _, rr := range z.rrs {
		if s0, ok := rr.(*dns.SOA); ok {
			soa = s0
		}
		if strings.EqualFold(rr.Header().Name, q.Name) {
			nameExists = true
			if q.Qtype == dns.TypeANY || rr.Header().Rrtype == q.Qtype || rr.Header().Rrtype == dns.TypeCNAME {
				answers = append(answers, rr)
			}
		}
	}
	var rcodeStr string
	if len(answers) > 0 {
		m.Answer = answers
		rcodeStr = "NOERROR"
	} else if nameExists {
		if soa != nil {
			m.Ns = []dns.RR{soa}
		}
		rcodeStr = "NOERROR"
	} else {
		m.SetRcode(r, dns.RcodeNameError)
		if soa != nil {
			m.Ns = []dns.RR{soa}
		}
		rcodeStr = "NXDOMAIN"
	}
	z.queryCount++
	z.qtypes[qtName]++
	z.rcodes[rcodeStr]++
	s.rcodes[rcodeStr]++
	s.mu.Unlock()

	_ = w.WriteMsg(m)

	if s.dtEmitter != nil {
		proto := "UDP"
		if w.LocalAddr().Network() == "tcp" {
			proto = "TCP"
		}
		clientIP := ""
		var clientPort uint32
		if h, p, err := net.SplitHostPort(w.RemoteAddr().String()); err == nil {
			clientIP = h
			var pv int
			_, _ = fmt.Sscanf(p, "%d", &pv)
			clientPort = uint32(pv)
		}
		_ = s.dtEmitter.Send(context.Background(), dnstap.QueryEvent{
			Timestamp:   time.Now().UTC(),
			Identity:    "nsdsim",
			Version:     "4.11.0-nsdsim",
			MessageType: "AUTH_RESPONSE",
			Protocol:    proto,
			ClientIP:    clientIP,
			ClientPort:  clientPort,
		}, m)
	}
}

func (s *Simulator) handleMetricsHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	s.mu.RLock()
	defer s.mu.RUnlock()

	total := s.udpQueries + s.tcpQueries
	_, _ = fmt.Fprintf(w, "# TYPE nsd_queries_total counter\nnsd_queries_total{server=\"0\"} %d\n", total)
	for qt, cnt := range s.qtypes {
		_, _ = fmt.Fprintf(w, "nsd_queries_by_type_total{type=%q} %d\n", qt, cnt)
	}
	for rc, cnt := range s.rcodes {
		_, _ = fmt.Fprintf(w, "nsd_queries_by_rcode_total{rcode=%q} %d\n", rc, cnt)
	}
	_, _ = fmt.Fprintf(w, "nsd_queries_by_transport_total{transport=\"udp\"} %d\n", s.udpQueries)
	_, _ = fmt.Fprintf(w, "nsd_connections_total{transport=\"tcp\"} %d\n", s.tcpQueries)
	_, _ = fmt.Fprintf(w, "nsd_time_up_seconds_total %.6f\n", time.Since(s.bootTime).Seconds())

	var pri, sec int
	for _, z := range s.zones {
		if z.role == "primary" {
			pri++
		} else {
			sec++
		}
		_, _ = fmt.Fprintf(w, "nsd_zonestats_queries_total{zone=%q} %d\n", z.name, z.queryCount)
		for qt, cnt := range z.qtypes {
			_, _ = fmt.Fprintf(w, "nsd_zonestats_queries_by_type_total{zone=%q,type=%q} %d\n", z.name, qt, cnt)
		}
		for rc, cnt := range z.rcodes {
			_, _ = fmt.Fprintf(w, "nsd_zonestats_queries_by_rcode_total{zone=%q,rcode=%q} %d\n", z.name, rc, cnt)
		}
	}
	_, _ = fmt.Fprintf(w, "nsd_zones_primary %d\nnsd_zones_secondary %d\n", pri, sec)
}

func (s *Simulator) findZoneLocked(qname string) *simZone {
	cur := strings.TrimSuffix(strings.ToLower(qname), ".")
	for {
		if z, ok := s.zones[cur]; ok {
			return z
		}
		idx := strings.IndexByte(cur, '.')
		if idx < 0 {
			return nil
		}
		cur = cur[idx+1:]
	}
}
