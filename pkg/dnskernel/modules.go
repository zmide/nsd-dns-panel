package dnskernel

import (
	"context"
	"encoding/json"
	"strings"
)

// ModuleID uniquely identifies a pluggable module using dot-separated
// lowercase segments, such as "sync.primary", "auth.token", or "apps.management".
type ModuleID string

// Namespace returns the dot-delimited prefix before the final segment.
func (id ModuleID) Namespace() string {
	s := string(id)
	i := strings.LastIndexByte(s, '.')
	if i < 0 {
		return ""
	}
	return s[:i]
}

// Name returns the final segment of the module ID.
func (id ModuleID) Name() string {
	s := string(id)
	i := strings.LastIndexByte(s, '.')
	if i < 0 {
		return s
	}
	return s[i+1:]
}

// Valid reports whether id consists of one or more non-empty lowercase
// identifier segments separated by dots.
func (id ModuleID) Valid() bool {
	s := string(id)
	if s == "" {
		return false
	}
	for seg := range strings.SplitSeq(s, ".") {
		if !validSegment(seg) {
			return false
		}
	}
	return true
}

func validSegment(seg string) bool {
	if seg == "" {
		return false
	}
	for i := 0; i < len(seg); i++ {
		c := seg[i]
		alnum := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
		if i == 0 && !alnum {
			return false
		}
		if !alnum && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

// Module is implemented by every pluggable component.
type Module interface {
	ModuleInfo() ModuleInfo
}

// ModuleInfo describes a module's unique ID and zero-value constructor.
type ModuleInfo struct {
	ID  ModuleID
	New func() Module
}

// Provisioner initializes module state after configuration unmarshaling.
type Provisioner interface {
	Provision(Context) error
}

// Validator validates provisioned configuration before Runtime.Start.
type Validator interface {
	Validate() error
}

// CleanerUpper releases allocated resources on shutdown or rollback.
type CleanerUpper interface {
	Cleanup() error
}

// App is a top-level runnable subsystem hosted by a Runtime.
type App interface {
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
}

// ModuleMap maps module names to raw JSON configurations.
type ModuleMap map[string]json.RawMessage
