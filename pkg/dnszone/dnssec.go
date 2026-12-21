package dnszone

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/miekg/dns"
)

// DNSSECKeyMaterial holds a generated or stored DNSSEC KSK or ZSK keypair.
type DNSSECKeyMaterial struct {
	Role           string // "KSK" or "ZSK"
	Algorithm      uint8  // default dns.ECDSAP256SHA256 (13)
	Flags          uint16 // 257 for KSK, 256 for ZSK
	KeyTag         uint16
	PublicKey      string // base64 public key from DNSKEY
	DNSKEYRR       string // full DNSKEY RR presentation
	PrivateKeyPEM  []byte // PKCS#8 PEM private key
	DSRecord       string // full DS RR (SHA-256) for KSK
	Digest         string // hex SHA-256 DS digest
	DigestType     uint8  // dns.SHA256 (2)
	CreatedAt      time.Time
}

// DNSSECConfig provides active signing keys and validity window to CompileZone.
type DNSSECConfig struct {
	Enabled    bool
	KSK        *DNSSECKeyMaterial
	ZSK        *DNSSECKeyMaterial
	Inception  time.Time
	Expiration time.Time
}

// GenerateDNSSECKey generates a fresh ECDSAP256SHA256 KSK or ZSK for zone.
func GenerateDNSSECKey(zone string, role string) (*DNSSECKeyMaterial, error) {
	role = strings.ToUpper(strings.TrimSpace(role))
	var flags uint16
	switch role {
	case "KSK":
		flags = 257
	case "ZSK":
		flags = 256
	default:
		return nil, fmt.Errorf("dnssec role must be KSK or ZSK, got %q", role)
	}

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate ECDSA P-256 key: %w", err)
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return nil, fmt.Errorf("marshal PKCS8 key: %w", err)
	}
	privPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8})

	dk := &dns.DNSKEY{
		Hdr: dns.RR_Header{
			Name:   dns.Fqdn(NormalizeZoneName(zone)),
			Rrtype: dns.TypeDNSKEY,
			Class:  dns.ClassINET,
			Ttl:    3600,
		},
		Flags:     flags,
		Protocol:  3,
		Algorithm: dns.ECDSAP256SHA256,
	}
	// Populate PublicKey field from ECDSA public key (X || Y, 32 bytes each).
	pubBytes := make([]byte, 64)
	priv.PublicKey.X.FillBytes(pubBytes[:32])
	priv.PublicKey.Y.FillBytes(pubBytes[32:])
	// Encode using miekg/dns standard DNSKEY presentation.
	dk.PublicKey = encodeBase64(pubBytes)

	mat := &DNSSECKeyMaterial{
		Role:          role,
		Algorithm:     dk.Algorithm,
		Flags:         flags,
		KeyTag:        dk.KeyTag(),
		PublicKey:     dk.PublicKey,
		DNSKEYRR:      dk.String(),
		PrivateKeyPEM: privPEM,
		DigestType:    dns.SHA256,
		CreatedAt:     time.Now().UTC(),
	}
	if role == "KSK" {
		ds := dk.ToDS(dns.SHA256)
		mat.DSRecord = ds.String()
		mat.Digest = strings.ToUpper(ds.Digest)
	}
	return mat, nil
}

func encodeBase64(b []byte) string {
	const table = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	out := make([]byte, 0, ((len(b)+2)/3)*4)
	for i := 0; i < len(b); i += 3 {
		var val uint32
		rem := len(b) - i
		val |= uint32(b[i]) << 16
		if rem > 1 {
			val |= uint32(b[i+1]) << 8
		}
		if rem > 2 {
			val |= uint32(b[i+2])
		}
		out = append(out, table[(val>>18)&63], table[(val>>12)&63])
		if rem > 1 {
			out = append(out, table[(val>>6)&63])
		} else {
			out = append(out, '=')
		}
		if rem > 2 {
			out = append(out, table[val&63])
		} else {
			out = append(out, '=')
		}
	}
	return string(out)
}

func parseDNSSECKey(zone string, m *DNSSECKeyMaterial) (*dns.DNSKEY, crypto.Signer, error) {
	if m == nil {
		return nil, nil, errors.New("nil DNSSEC key material")
	}
	block, _ := pem.Decode(m.PrivateKeyPEM)
	if block == nil {
		return nil, nil, errors.New("invalid DNSSEC private key PEM")
	}
	raw, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, nil, fmt.Errorf("parse DNSSEC private key: %w", err)
	}
	signer, ok := raw.(crypto.Signer)
	if !ok {
		return nil, nil, errors.New("DNSSEC private key does not implement crypto.Signer")
	}
	dk := &dns.DNSKEY{
		Hdr: dns.RR_Header{
			Name:   dns.Fqdn(NormalizeZoneName(zone)),
			Rrtype: dns.TypeDNSKEY,
			Class:  dns.ClassINET,
			Ttl:    3600,
		},
		Flags:     m.Flags,
		Protocol:  3,
		Algorithm: m.Algorithm,
		PublicKey: m.PublicKey,
	}
	return dk, signer, nil
}

// SignZoneRRs appends DNSKEYs, builds a canonical NSEC chain, and signs all RRsets
// (DNSKEY signed with KSK+ZSK, all other RRsets signed with ZSK).
func SignZoneRRs(zone ZoneConfig, rrs []dns.RR, cfg *DNSSECConfig) ([]dns.RR, error) {
	if cfg == nil || !cfg.Enabled || cfg.KSK == nil || cfg.ZSK == nil {
		return rrs, nil
	}
	kskKey, kskSigner, err := parseDNSSECKey(zone.Name, cfg.KSK)
	if err != nil {
		return nil, fmt.Errorf("parse KSK: %w", err)
	}
	zskKey, zskSigner, err := parseDNSSECKey(zone.Name, cfg.ZSK)
	if err != nil {
		return nil, fmt.Errorf("parse ZSK: %w", err)
	}

	now := time.Now().UTC()
	inception := cfg.Inception
	if inception.IsZero() {
		inception = now.Add(-1 * time.Hour)
	}
	expiration := cfg.Expiration
	if expiration.IsZero() {
		expiration = now.Add(30 * 24 * time.Hour)
	}

	zoneFQDN := dns.Fqdn(NormalizeZoneName(zone.Name))
	all := make([]dns.RR, 0, len(rrs)+4)
	all = append(all, rrs...)
	all = append(all, kskKey, zskKey)

	// Build canonical NSEC chain across all owner names.
	typesByOwner := make(map[string]map[uint16]struct{})
	for _, rr := range all {
		owner := strings.ToLower(rr.Header().Name)
		if typesByOwner[owner] == nil {
			typesByOwner[owner] = make(map[uint16]struct{})
		}
		typesByOwner[owner][rr.Header().Rrtype] = struct{}{}
	}
	owners := make([]string, 0, len(typesByOwner))
	for owner := range typesByOwner {
		owners = append(owners, owner)
	}
	slices.Sort(owners)

	minTTL := zone.WithDefaults().SOAMinimum
	for i, owner := range owners {
		nextOwner := owners[(i+1)%len(owners)]
		tmap := typesByOwner[owner]
		tmap[dns.TypeNSEC] = struct{}{}
		tmap[dns.TypeRRSIG] = struct{}{}
		bitMap := make([]uint16, 0, len(tmap))
		for t := range tmap {
			bitMap = append(bitMap, t)
		}
		slices.Sort(bitMap)
		all = append(all, &dns.NSEC{
			Hdr: dns.RR_Header{
				Name:   owner,
				Rrtype: dns.TypeNSEC,
				Class:  dns.ClassINET,
				Ttl:    minTTL,
			},
			NextDomain: nextOwner,
			TypeBitMap: bitMap,
		})
	}

	// Group RRsets by (owner, type) and sign each RRset.
	type rrsetKey struct {
		owner  string
		rrtype uint16
	}
	groups := make(map[rrsetKey][]dns.RR)
	for _, rr := range all {
		k := rrsetKey{owner: strings.ToLower(rr.Header().Name), rrtype: rr.Header().Rrtype}
		groups[k] = append(groups[k], rr)
	}

	sigs := make([]dns.RR, 0, len(groups)+1)
	for k, set := range groups {
		if k.rrtype == dns.TypeRRSIG {
			continue
		}
		// Sign DNSKEY RRset with both KSK and ZSK; sign all other authoritative RRsets with ZSK.
		if k.rrtype == dns.TypeDNSKEY {
			sigKSK, err := signRRset(set, kskKey, kskSigner, zoneFQDN, inception, expiration)
			if err != nil {
				return nil, err
			}
			sigs = append(sigs, sigKSK)
		}
		sigZSK, err := signRRset(set, zskKey, zskSigner, zoneFQDN, inception, expiration)
		if err != nil {
			return nil, err
		}
		sigs = append(sigs, sigZSK)
	}

	return append(all, sigs...), nil
}

func signRRset(set []dns.RR, key *dns.DNSKEY, signer crypto.Signer, zoneFQDN string, inception, expiration time.Time) (*dns.RRSIG, error) {
	sig := &dns.RRSIG{
		Hdr: dns.RR_Header{
			Name:   set[0].Header().Name,
			Rrtype: dns.TypeRRSIG,
			Class:  dns.ClassINET,
			Ttl:    set[0].Header().Ttl,
		},
		Algorithm:  key.Algorithm,
		KeyTag:     key.KeyTag(),
		SignerName: zoneFQDN,
		Inception:  uint32(inception.Unix()),
		Expiration: uint32(expiration.Unix()),
	}
	if err := sig.Sign(signer, set); err != nil {
		return nil, fmt.Errorf("sign RRset %s/%s: %w", set[0].Header().Name, dns.TypeToString[set[0].Header().Rrtype], err)
	}
	return sig, nil
}
