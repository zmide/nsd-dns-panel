package ephemeral

import (
	"crypto/rand"
	"io"
	"sync"

	"github.com/zmide/nsd-dns-panel/pkg/dnskernel"
	"github.com/zmide/nsd-dns-panel/pkg/secrets"
)

func init() {
	dnskernel.RegisterModule(&EphemeralSealer{})
}

type EphemeralSealer struct {
	mu     sync.Mutex
	sealer *secrets.AESGCMSealer
}

func (*EphemeralSealer) ModuleInfo() dnskernel.ModuleInfo {
	return dnskernel.ModuleInfo{ID: "secrets.ephemeral", New: func() dnskernel.Module { return new(EphemeralSealer) }}
}

func (e *EphemeralSealer) Provision(_ dnskernel.Context) error {
	_, err := e.ensure()
	return err
}

func (e *EphemeralSealer) ensure() (*secrets.AESGCMSealer, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.sealer != nil {
		return e.sealer, nil
	}
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, err
	}
	s, err := secrets.NewAESGCMSealer(key)
	if err != nil {
		return nil, err
	}
	e.sealer = s
	return s, nil
}

func (e *EphemeralSealer) Seal(plaintext, aad []byte) (string, error) {
	s, err := e.ensure()
	if err != nil {
		return "", err
	}
	return s.Seal(plaintext, aad)
}

func (e *EphemeralSealer) Open(encoded string, aad []byte) ([]byte, error) {
	s, err := e.ensure()
	if err != nil {
		return nil, err
	}
	return s.Open(encoded, aad)
}
