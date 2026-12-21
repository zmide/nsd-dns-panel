package nsdctl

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
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type testCertBundle struct {
	serverCertPEM []byte
	serverKeyPEM  []byte
	clientCertPEM []byte
	clientKeyPEM  []byte
}

func generateTestCerts(t *testing.T, withSAN bool) testCertBundle {
	t.Helper()
	srvKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	srvTpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "nsd"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: withSAN,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
	}
	if withSAN {
		srvTpl.DNSNames = []string{"nsd"}
	}
	srvDER, err := x509.CreateCertificate(rand.Reader, srvTpl, srvTpl, &srvKey.PublicKey, srvKey)
	if err != nil {
		t.Fatal(err)
	}
	srvParsed, err := x509.ParseCertificate(srvDER)
	if err != nil {
		t.Fatal(err)
	}

	cliKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	cliTpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "nsd-control"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	if withSAN {
		cliTpl.DNSNames = []string{"nsd-control"}
	}
	cliDER, err := x509.CreateCertificate(rand.Reader, cliTpl, srvParsed, &cliKey.PublicKey, srvKey)
	if err != nil {
		t.Fatal(err)
	}

	return testCertBundle{
		serverCertPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srvDER}),
		serverKeyPEM:  pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(srvKey)}),
		clientCertPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cliDER}),
		clientKeyPEM:  pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(cliKey)}),
	}
}

// startMockNSDServer mimics remote.c's exact wire behavior:
// TLS 1.3-only mTLS, max_active=10 drop, single 7-byte read for "NSDCT1 ",
// synchronous echo inside addzones/delzones, and short-lived connection close.
func startMockNSDServer(t *testing.T, certs *testCertBundle, unixPath string) (string, *atomic.Int32) {
	t.Helper()
	var ln net.Listener
	var err error
	if unixPath != "" {
		ln, err = net.Listen("unix", unixPath)
		if err != nil {
			t.Fatal(err)
		}
	} else {
		srvCert, err := tls.X509KeyPair(certs.serverCertPEM, certs.serverKeyPEM)
		if err != nil {
			t.Fatal(err)
		}
		srvParsed, err := parseAllPEMCerts(certs.serverCertPEM)
		if err != nil {
			t.Fatal(err)
		}
		tlsCfg := &tls.Config{
			MinVersion:   tls.VersionTLS13, // Mirror NSD's SSL_OP_NO_TLSv1_2 on OpenSSL 3.x!
			Certificates: []tls.Certificate{srvCert},
			ClientAuth:   tls.RequireAnyClientCert,
			VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
				if len(rawCerts) == 0 {
					return fmt.Errorf("missing client cert")
				}
				cliCert, err := x509.ParseCertificate(rawCerts[0])
				if err != nil {
					return err
				}
				// Mirror OpenSSL verifying nsd_control.pem signed by nsd_server.pem (supports v1 & v3 CAs).
				return srvParsed[0].CheckSignature(cliCert.SignatureAlgorithm, cliCert.RawTBSCertificate, cliCert.Signature)
			},
		}
		ln, err = tls.Listen("tcp", "127.0.0.1:0", tlsCfg)
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = ln.Close() })

	var active atomic.Int32
	var peak atomic.Int32

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			cur := active.Add(1)
			for {
				p := peak.Load()
				if cur <= p || peak.CompareAndSwap(p, cur) {
					break
				}
			}
			if cur > NSDServerMaxActive {
				active.Add(-1)
				_ = conn.Close()
				continue
			}
			go func(c net.Conn) {
				defer func() {
					active.Add(-1)
					_ = c.Close()
				}()
				// Mirror remote.c:2854 single read of 7 bytes!
				magic := make([]byte, 7)
				n, err := c.Read(magic)
				if err != nil || n != 7 || string(magic) != "NSDCT1 " {
					return
				}
				br := bufio.NewReader(c)
				line, err := br.ReadString('\n')
				if err != nil {
					return
				}
				cmd := strings.TrimSpace(line)
				switch {
				case cmd == "status":
					time.Sleep(15 * time.Millisecond)
					_, _ = fmt.Fprint(c, "version: 4.11.0\nverbosity: 1\nratelimit: 200\n")
				case cmd == "serverpid":
					_, _ = fmt.Fprint(c, "4242\n")
				case cmd == "stats_noreset":
					_, _ = fmt.Fprint(c,
						"server0.queries=120\nserver1.queries=80\nnum.queries=200\n"+
							"time.boot=3600.500000\ntime.elapsed=60.000000\n"+
							"num.type.A=150\nnum.type.AAAA=50\nnum.rcode.NOERROR=190\nnum.rcode.NXDOMAIN=10\n"+
							"num.udp=180\nnum.tcp=15\nnum.tls=5\nzone.primary=1\nzone.secondary=2\n"+
							"example.com.num.queries=140\nexample.com.num.type.A=100\nexample.com.num.rcode.NOERROR=135\n")
				case strings.HasPrefix(cmd, "zonestatus"):
					_, _ = fmt.Fprint(c,
						"zone:\texample.com\n\tpattern: secondary\n\tstate: ok\n"+
							"\tserved-serial: \"2026122103 since 2026-12-21T16:00:00\"\n"+
							"\tcommit-serial: \"2026122103 since 2026-12-21T16:00:00\"\n"+
							"zone:\tstatic.test\n\tstate: primary\n")
				case cmd == "addzones":
					count := 0
					for {
						l, err := br.ReadString('\n')
						if err != nil {
							break
						}
						l = strings.TrimSuffix(l, "\n")
						if l == "\x04" {
							break
						}
						// Synchronous write back inside read loop (triggers deadlock if client doesn't read concurrently!)
						_, _ = fmt.Fprintf(c, "added: %s\n", l)
						count++
					}
					_, _ = fmt.Fprintf(c, "added %d zones\n", count)
				case cmd == "delzone missing.test":
					_, _ = fmt.Fprint(c, "warning zone missing.test not present\n")
				case cmd == "print_tsig":
					_, _ = fmt.Fprint(c, "key: name: \"sync-key\" secret: \"dGVzdA==\" algorithm: hmac-sha256\n")
				case cmd == "print_cookie_secrets":
					_, _ = fmt.Fprint(c, "source : \"/var/db/nsd/nsd_cookiesecrets.txt\"\nactive : 00112233445566778899aabbccddeeff\nstaging: ffeeddccbbaa99887766554433221100\n")
				default:
					_, _ = fmt.Fprint(c, "ok\n")
				}
			}(conn)
		}
	}()
	return ln.Addr().String(), &peak
}

func TestMTLSv3Andv1CertsAndConcurrencyAndStreaming(t *testing.T) {
	for _, tc := range []struct {
		name    string
		withSAN bool
	}{
		{"x509v3-dns-san-no-ip-san", true},
		{"x509v1-legacy-no-san", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			certs := generateTestCerts(t, tc.withSAN)
			addr, peak := startMockNSDServer(t, &certs, "")

			client, err := NewClient(Config{
				Transport:      TransportTLS,
				Addr:           addr,
				ServerCertPEM:  certs.serverCertPEM,
				ClientCertPEM:  certs.clientCertPEM,
				ClientKeyPEM:   certs.clientKeyPEM,
				MaxConcurrency: 6,
			})
			if err != nil {
				t.Fatalf("NewClient: %v", err)
			}

			ctx := context.Background()
			st, err := client.Status(ctx)
			if err != nil {
				t.Fatalf("Status: %v", err)
			}
			if st.Version != "4.11.0" || st.Ratelimit != 200 {
				t.Fatalf("unexpected status: %+v", st)
			}

			// Verify 20 concurrent calls stay strictly <= MaxConcurrency (6) < NSD max_active (10).
			var wg sync.WaitGroup
			errCh := make(chan error, 20)
			for range 20 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					if _, err := client.Status(ctx); err != nil {
						errCh <- err
					}
				}()
			}
			wg.Wait()
			close(errCh)
			for err := range errCh {
				t.Fatalf("concurrent status error: %v", err)
			}
			if p := peak.Load(); p > 6 {
				t.Fatalf("expected peak concurrency <= 6, got %d", p)
			}

			// Verify 600-zone streaming addzones does not deadlock!
			specs := make([]ZoneSpec, 600)
			for i := range specs {
				specs[i] = ZoneSpec{Zone: fmt.Sprintf("zone-%04d.example.com", i), Pattern: "secondary"}
			}
			batch, err := client.AddZones(ctx, specs)
			if err != nil {
				t.Fatalf("AddZones: %v", err)
			}
			if batch.ReportedCount != 600 || len(batch.Succeeded) != 600 {
				t.Fatalf("unexpected batch result: count=%d succeeded=%d", batch.ReportedCount, len(batch.Succeeded))
			}

			// Verify non-"error" warning prefix is surfaced as error.
			if err := client.DelZone(ctx, "missing.test"); err == nil {
				t.Fatal("expected error for warning zone missing.test not present")
			}

			// Verify parsers: zonestatus, stats_noreset, print_tsig, print_cookie_secrets.
			zs, err := client.ZoneStatus(ctx, "")
			if err != nil || len(zs) != 2 || zs[0].ServedSerial != 2026122103 || zs[1].Role != "primary" {
				t.Fatalf("unexpected zonestatus: %+v err=%v", zs, err)
			}
			stats, err := client.StatsNoReset(ctx)
			if err != nil || stats.Total.TotalQueries != 200 || stats.Zones["example.com"].TotalQueries != 140 {
				t.Fatalf("unexpected stats: %+v err=%v", stats, err)
			}
			tsigs, err := client.PrintTSIG(ctx, "")
			if err != nil || len(tsigs) != 1 || tsigs[0].Name != "sync-key" {
				t.Fatalf("unexpected tsig: %+v err=%v", tsigs, err)
			}
			cookies, err := client.PrintCookieSecrets(ctx)
			if err != nil || len(cookies.Secrets) != 2 || cookies.Secrets[0].Status != "active" {
				t.Fatalf("unexpected cookies: %+v err=%v", cookies, err)
			}
		})
	}
}

func TestUnixSocketPlaintext(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "nsd.sock")
	startMockNSDServer(t, nil, sock)
	client, err := NewClient(Config{
		Transport: TransportUnix,
		Addr:      sock,
	})
	if err != nil {
		t.Fatalf("NewClient unix: %v", err)
	}
	pid, err := client.ServerPID(context.Background())
	if err != nil || pid != 4242 {
		t.Fatalf("unexpected pid=%d err=%v", pid, err)
	}
}
