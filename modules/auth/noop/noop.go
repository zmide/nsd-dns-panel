package noop

import (
	"net/http"

	"github.com/zmide/nsd-dns-panel/pkg/auth"
	"github.com/zmide/nsd-dns-panel/pkg/dnskernel"
)

func init() {
	dnskernel.RegisterModule(&Noop{})
}

// Noop permits requests without authentication (default subject: "local").
type Noop struct {
	Subject string `json:"subject,omitempty"`
}

func (*Noop) ModuleInfo() dnskernel.ModuleInfo {
	return dnskernel.ModuleInfo{ID: "auth.noop", New: func() dnskernel.Module { return new(Noop) }}
}

func (n *Noop) Authenticate(_ *http.Request) (*auth.Identity, error) {
	sub := n.Subject
	if sub == "" {
		sub = "admin"
	}
	return &auth.Identity{Subject: sub, Method: "noop"}, nil
}
