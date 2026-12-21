package file

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/zmide/nsd-dns-panel/pkg/dnskernel"
	"github.com/zmide/nsd-dns-panel/pkg/secrets"
)

func init() {
	dnskernel.RegisterModule(&FileSealer{})
}

// FileSealer loads or generates a 32-byte AES-256-GCM key stored with 0600 permissions.
type FileSealer struct {
	Path   string `json:"path"`
	sealer *secrets.AESGCMSealer
}

func (*FileSealer) ModuleInfo() dnskernel.ModuleInfo {
	return dnskernel.ModuleInfo{ID: "secrets.file", New: func() dnskernel.Module { return new(FileSealer) }}
}

func (f *FileSealer) Provision(ctx dnskernel.Context) error {
	f.Path = strings.TrimSpace(ctx.Replacer().ReplaceAll(f.Path))
	if f.Path == "" {
		f.Path = "./data/secret.key"
	}
	return nil
}

func (f *FileSealer) ensure() (*secrets.AESGCMSealer, error) {
	if f.sealer != nil {
		return f.sealer, nil
	}
	var key []byte
	data, err := os.ReadFile(f.Path)
	if err == nil {
		key, err = hex.DecodeString(strings.TrimSpace(string(data)))
		if err != nil || len(key) != 32 {
			return nil, fmt.Errorf("secrets.file: invalid key file %s", f.Path)
		}
	} else if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(f.Path), 0o700); err != nil {
			return nil, err
		}
		key = make([]byte, 32)
		if _, err := io.ReadFull(rand.Reader, key); err != nil {
			return nil, err
		}
		if err := os.WriteFile(f.Path, []byte(hex.EncodeToString(key)+"\n"), 0o600); err != nil {
			return nil, err
		}
	} else {
		return nil, err
	}
	s, err := secrets.NewAESGCMSealer(key)
	if err != nil {
		return nil, err
	}
	f.sealer = s
	return s, nil
}

func (f *FileSealer) Seal(plaintext, aad []byte) (string, error) {
	s, err := f.ensure()
	if err != nil {
		return "", err
	}
	return s.Seal(plaintext, aad)
}

func (f *FileSealer) Open(encoded string, aad []byte) ([]byte, error) {
	s, err := f.ensure()
	if err != nil {
		return nil, err
	}
	return s.Open(encoded, aad)
}
