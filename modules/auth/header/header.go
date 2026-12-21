package header

import (
	"net/http"
	"strings"

	"github.com/zmide/nsd-dns-panel/pkg/auth"
	"github.com/zmide/nsd-dns-panel/pkg/dnskernel"
)

func init() {
	dnskernel.RegisterModule(&Header{})
}

type Header struct {
	HeaderName string `json:"header,omitempty"`
}

func (*Header) ModuleInfo() dnskernel.ModuleInfo {
	return dnskernel.ModuleInfo{ID: "auth.header", New: func() dnskernel.Module { return new(Header) }}
}

func (h *Header) Provision(_ dnskernel.Context) error {
	if strings.TrimSpace(h.HeaderName) == "" {
		h.HeaderName = "X-Forwarded-User"
	}
	return nil
}

func (h *Header) Authenticate(r *http.Request) (*auth.Identity, error) {
	user := strings.TrimSpace(r.Header.Get(h.HeaderName))
	if user == "" {
		return nil, auth.ErrUnauthorized
	}
	return &auth.Identity{Subject: user, Method: "header"}, nil
}
