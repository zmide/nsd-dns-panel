package hooks

import (
	"context"
	"time"
)

// Event represents a DNS control-plane lifecycle event.
type Event struct {
	Name         string         `json:"name"`
	Actor        string         `json:"actor"`
	ResourceType string         `json:"resourceType"`
	ResourceID   string         `json:"resourceId"`
	Summary      string         `json:"summary"`
	Detail       map[string]any `json:"detail,omitempty"`
	Timestamp    time.Time      `json:"timestamp"`
}

// Hook receives control-plane lifecycle events.
type Hook interface {
	OnEvent(ctx context.Context, ev Event) error
}
