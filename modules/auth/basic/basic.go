package basic

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"

	"github.com/zmide/nsd-dns-panel/pkg/auth"
	"github.com/zmide/nsd-dns-panel/pkg/dnskernel"
)

func init() {
	dnskernel.RegisterModule(&Basic{})
}

type Basic struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (*Basic) ModuleInfo() dnskernel.ModuleInfo {
	return dnskernel.ModuleInfo{ID: "auth.basic", New: func() dnskernel.Module { return new(Basic) }}
}

func (b *Basic) Provision(ctx dnskernel.Context) error {
	r := ctx.Replacer()
	b.Username = strings.TrimSpace(r.ReplaceAll(b.Username))
	b.Password = r.ReplaceAll(b.Password)
	return nil
}

func (b *Basic) Validate() error {
	if b.Username == "" || b.Password == "" {
		return errors.New("auth.basic requires username and password")
	}
	return nil
}

func (b *Basic) Challenge() string {
	return `Basic realm="nsd-dns-panel"`
}

func (b *Basic) Authenticate(r *http.Request) (*auth.Identity, error) {
	u, p, ok := r.BasicAuth()
	if !ok {
		return nil, auth.ErrUnauthorized
	}
	if subtle.ConstantTimeCompare([]byte(u), []byte(b.Username)) != 1 ||
		subtle.ConstantTimeCompare([]byte(p), []byte(b.Password)) != 1 {
		return nil, auth.ErrUnauthorized
	}
	return &auth.Identity{Subject: u, Method: "basic"}, nil
}
