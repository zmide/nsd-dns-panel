package nsdctl

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"time"
)

// BuildTLSConfig builds a mutual-TLS configuration compatible with NSD's
// remote-control server (server.c:server_tls_ctx_setup).
//
// Important NSD protocol constraints handled here:
//  1. When built against OpenSSL 1.1.1+/3.x, NSD sets SSL_OP_NO_TLSv1_2 and ONLY
//     accepts TLS 1.3. We keep MaxVersion unset so Go negotiates TLS 1.3 by default
//     while retaining TLS 1.2 fallback for older OpenSSL builds.
//  2. nsd-control-setup generates self-signed nsd_server.pem certs with either
//     X.509 v3 SAN=DNS:nsd (no IP SAN!) or legacy X.509 v1 CN=nsd (no SAN at all).
//     C nsd-control.c verifies the server certificate against nsd_server.pem without
//     hostname/IP SAN checking. We mirror that exact trust model securely via
//     VerifyPeerCertificate: pinned exact match (with validity window check) or
//     full CA chain verification against ServerCertPEM.
//  3. NextProtos is left nil because NSD's server_alpn_cb only negotiates "dot".
func BuildTLSConfig(serverCertPEM, clientCertPEM, clientKeyPEM []byte) (*tls.Config, error) {
	if len(bytes.TrimSpace(serverCertPEM)) == 0 {
		return nil, errors.New("nsdctl: server certificate PEM (nsd_server.pem) is required for TLS")
	}
	if len(bytes.TrimSpace(clientCertPEM)) == 0 || len(bytes.TrimSpace(clientKeyPEM)) == 0 {
		return nil, errors.New("nsdctl: client certificate and private key PEM (nsd_control.pem/key) are required for TLS")
	}

	clientCert, err := tls.X509KeyPair(clientCertPEM, clientKeyPEM)
	if err != nil {
		return nil, fmt.Errorf("nsdctl: load client keypair: %w", err)
	}

	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(serverCertPEM) {
		return nil, errors.New("nsdctl: failed to parse server certificate PEM into trust pool")
	}

	pinnedCerts, err := parseAllPEMCerts(serverCertPEM)
	if err != nil {
		return nil, fmt.Errorf("nsdctl: parse server certificate PEM: %w", err)
	}

	return &tls.Config{
		MinVersion:         tls.VersionTLS12,
		Certificates:       []tls.Certificate{clientCert},
		InsecureSkipVerify: true, // Hostname/IP SAN check bypassed; full verification runs in VerifyPeerCertificate.
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			return verifyNSDPeerCert(rawCerts, pinnedCerts, roots, time.Now())
		},
	}, nil
}

func parseAllPEMCerts(pemData []byte) ([]*x509.Certificate, error) {
	var certs []*x509.Certificate
	rest := pemData
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, err
		}
		certs = append(certs, cert)
	}
	if len(certs) == 0 {
		return nil, errors.New("no CERTIFICATE PEM blocks found")
	}
	return certs, nil
}

func verifyNSDPeerCert(rawCerts [][]byte, pinned []*x509.Certificate, roots *x509.CertPool, now time.Time) error {
	if len(rawCerts) == 0 {
		return errors.New("nsdctl: server presented no peer certificate")
	}
	peer, err := x509.ParseCertificate(rawCerts[0])
	if err != nil {
		return fmt.Errorf("nsdctl: parse peer certificate: %w", err)
	}
	if now.Before(peer.NotBefore) || now.After(peer.NotAfter) {
		return fmt.Errorf("nsdctl: server certificate not valid at %s (valid %s..%s)",
			now.Format(time.RFC3339), peer.NotBefore.Format(time.RFC3339), peer.NotAfter.Format(time.RFC3339))
	}

	// Direct pinned match handles both legacy X.509 v1 certs (no SAN/BasicConstraints)
	// and v3 self-signed nsd_server.pem certs with full cryptographic authenticity.
	for _, p := range pinned {
		if bytes.Equal(peer.Raw, p.Raw) {
			return nil
		}
	}

	// Fallback: verify certificate chain against trusted CA pool without hostname matching.
	intermediates := x509.NewCertPool()
	for _, raw := range rawCerts[1:] {
		if ic, err := x509.ParseCertificate(raw); err == nil {
			intermediates.AddCert(ic)
		}
	}
	opts := x509.VerifyOptions{
		Roots:         roots,
		Intermediates: intermediates,
		CurrentTime:   now,
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	}
	if _, err := peer.Verify(opts); err != nil {
		return fmt.Errorf("nsdctl: server certificate verification failed: %w", err)
	}
	return nil
}
