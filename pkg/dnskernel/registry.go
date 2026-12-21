package dnskernel

import (
	"fmt"
	"slices"
	"strings"
	"sync"
)

// Registry holds module registrations keyed by ModuleID.
type Registry struct {
	mu      sync.RWMutex
	modules map[ModuleID]ModuleInfo
}

// NewRegistry creates an isolated module Registry.
func NewRegistry() *Registry {
	return &Registry{
		modules: make(map[ModuleID]ModuleInfo),
	}
}

var defaultRegistry = NewRegistry()

// DefaultRegistry returns the process-wide default module Registry.
func DefaultRegistry() *Registry {
	return defaultRegistry
}

// RegisterModule registers mod into the default Registry.
func RegisterModule(mod Module) {
	if err := defaultRegistry.Register(mod); err != nil {
		panic(err)
	}
}

// Register registers a module into r.
func (r *Registry) Register(mod Module) error {
	if mod == nil {
		return fmt.Errorf("dnskernel: cannot register nil module")
	}
	info := mod.ModuleInfo()
	if !info.ID.Valid() {
		return fmt.Errorf("dnskernel: invalid module ID %q", info.ID)
	}
	if info.New == nil {
		return fmt.Errorf("dnskernel: module %q has nil constructor", info.ID)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.modules[info.ID]; exists {
		return fmt.Errorf("dnskernel: module %q already registered", info.ID)
	}
	r.modules[info.ID] = info
	return nil
}

// Get returns the ModuleInfo registered under id.
func (r *Registry) Get(id ModuleID) (ModuleInfo, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	info, ok := r.modules[id]
	if !ok {
		return ModuleInfo{}, fmt.Errorf("dnskernel: module %q is not registered", id)
	}
	return info, nil
}

// List returns all registered ModuleInfos sorted by ID, optionally filtered by namespace prefix.
func (r *Registry) List(namespace string) []ModuleInfo {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]ModuleInfo, 0, len(r.modules))
	prefix := strings.TrimSuffix(strings.TrimSpace(namespace), ".")
	for id, info := range r.modules {
		if prefix != "" && id.Namespace() != prefix && !strings.HasPrefix(string(id), prefix+".") {
			continue
		}
		out = append(out, info)
	}
	slices.SortFunc(out, func(a, b ModuleInfo) int {
		return strings.Compare(string(a.ID), string(b.ID))
	})
	return out
}
