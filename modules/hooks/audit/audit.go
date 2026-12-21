package audit

import (
	"context"
	"log/slog"

	"github.com/zmide/nsd-dns-panel/pkg/dnskernel"
	"github.com/zmide/nsd-dns-panel/pkg/hooks"
)

func init() {
	dnskernel.RegisterModule(&AuditHook{})
}

type AuditHook struct {
	logger *slog.Logger
}

func (*AuditHook) ModuleInfo() dnskernel.ModuleInfo {
	return dnskernel.ModuleInfo{ID: "hooks.audit", New: func() dnskernel.Module { return new(AuditHook) }}
}

func (a *AuditHook) Provision(ctx dnskernel.Context) error {
	a.logger = ctx.Logger()
	return nil
}

func (a *AuditHook) OnEvent(_ context.Context, ev hooks.Event) error {
	if a.logger != nil {
		a.logger.Info("dns audit event",
			"event", ev.Name,
			"actor", ev.Actor,
			"resource_type", ev.ResourceType,
			"resource_id", ev.ResourceID,
			"summary", ev.Summary,
		)
	}
	return nil
}
