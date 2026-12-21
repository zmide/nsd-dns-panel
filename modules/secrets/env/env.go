package env

import (
	"crypto/sha256"
	"errors"
	"os"
	"strings"

	"github.com/zmide/nsd-dns-panel/pkg/dnskernel"
	"github.com/zmide/nsd-dns-panel/pkg/secrets"
)

func init() {
	dnskernel.RegisterModule(&EnvSealer{})
}

type EnvSealer struct {
	Var    string `json:"var,omitempty"`
	sealer *secrets.AESGCMSealer
}

func (*EnvSealer) ModuleInfo() dnskernel.ModuleInfo {
	return dnskernel.ModuleInfo{ID: "secrets.env", New: func() dnskernel.Module { return new(EnvSealer) }}
}

func (e *EnvSealer) Provision(_ dnskernel.Context) error {
	if strings.TrimSpace(e.Var) == "" {
		e.Var = "NSD_DNS_SECRET_KEY"
	}
	raw := strings.TrimSpace(os.Getenv(e.Var))
	if raw == "" {
		return errors.New("secrets.env: environment variable " + e.Var + " is empty")
	}
	sum := sha256.Sum256([]byte(raw))
	s, err := secrets.NewAESGCMSealer(sum[:])
	if err != nil {
		return err
	}
	e.sealer = s
	return nil
}

func (e *EnvSealer) Seal(plaintext, aad []byte) (string, error) {
	return e.sealer.Seal(plaintext, aad)
}

func (e *EnvSealer) Open(encoded string, aad []byte) ([]byte, error) {
	return e.sealer.Open(encoded, aad)
}
