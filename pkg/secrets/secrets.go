package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
)

// Sealer encrypts and decrypts sensitive material (mTLS keys, TSIG secrets, DNSSEC private keys) at rest.
type Sealer interface {
	Seal(plaintext, aad []byte) (string, error)
	Open(encoded string, aad []byte) ([]byte, error)
}

// AESGCMSealer implements Sealer using a 256-bit key with AES-256-GCM + AAD.
type AESGCMSealer struct {
	aead cipher.AEAD
}

// NewAESGCMSealer constructs a Sealer from a 32-byte key.
func NewAESGCMSealer(key []byte) (*AESGCMSealer, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("secrets: expected 32-byte key, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &AESGCMSealer{aead: aead}, nil
}

func (s *AESGCMSealer) Seal(plaintext, aad []byte) (string, error) {
	if len(plaintext) == 0 {
		return "", nil
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ct := s.aead.Seal(nonce, nonce, plaintext, aad)
	return "v1:" + base64.StdEncoding.EncodeToString(ct), nil
}

func (s *AESGCMSealer) Open(encoded string, aad []byte) ([]byte, error) {
	if encoded == "" {
		return nil, nil
	}
	if len(encoded) < 3 || encoded[:3] != "v1:" {
		return nil, errors.New("secrets: unsupported ciphertext version")
	}
	raw, err := base64.StdEncoding.DecodeString(encoded[3:])
	if err != nil {
		return nil, fmt.Errorf("secrets: decode ciphertext: %w", err)
	}
	ns := s.aead.NonceSize()
	if len(raw) < ns {
		return nil, errors.New("secrets: ciphertext too short")
	}
	return s.aead.Open(nil, raw[:ns], raw[ns:], aad)
}
