package token

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"

	"github.com/zmide/nsd-dns-panel/pkg/auth"
	"github.com/zmide/nsd-dns-panel/pkg/dnskernel"
)

func init() {
	dnskernel.RegisterModule(&Token{})
}

type Entry struct {
	Subject string `json:"subject"`
	Token   string `json:"token"`
}

type Token struct {
	Tokens []Entry `json:"tokens"`
}

func (*Token) ModuleInfo() dnskernel.ModuleInfo {
	return dnskernel.ModuleInfo{ID: "auth.token", New: func() dnskernel.Module { return new(Token) }}
}

func (t *Token) Provision(ctx dnskernel.Context) error {
	r := ctx.Replacer()
	for i := range t.Tokens {
		t.Tokens[i].Subject = strings.TrimSpace(r.ReplaceAll(t.Tokens[i].Subject))
		t.Tokens[i].Token = strings.TrimSpace(r.ReplaceAll(t.Tokens[i].Token))
	}
	return nil
}

func (t *Token) Validate() error {
	if len(t.Tokens) == 0 {
		return errors.New("auth.token requires at least one token entry")
	}
	return nil
}

func (t *Token) Challenge() string {
	return `Bearer realm="nsd-dns-panel"`
}

func (t *Token) Authenticate(r *http.Request) (*auth.Identity, error) {
	raw := strings.TrimSpace(r.Header.Get("Authorization"))
	tok, ok := strings.CutPrefix(raw, "Bearer ")
	if !ok || tok == "" {
		return nil, auth.ErrUnauthorized
	}
	for _, item := range t.Tokens {
		if item.Token != "" && subtle.ConstantTimeCompare([]byte(tok), []byte(item.Token)) == 1 {
			sub := item.Subject
			if sub == "" {
				sub = "token"
			}
			return &auth.Identity{Subject: sub, Method: "token"}, nil
		}
	}
	return nil, auth.ErrUnauthorized
}
