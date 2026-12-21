package dnskernel

import (
	"fmt"
	"slices"
	"strings"
	"sync"
)

// Warning represents a non-fatal notice emitted by a config adapter.
type Warning struct {
	File    string
	Line    int
	Message string
}

// Adapter converts an input configuration format (e.g. YAML) into canonical JSON.
type Adapter interface {
	Adapt(body []byte, options map[string]any) ([]byte, []Warning, error)
}

var (
	adaptersMu sync.RWMutex
	adapters   = map[string]Adapter{}
)

// RegisterAdapter registers a named configuration adapter (e.g. "yaml").
func RegisterAdapter(name string, adapter Adapter) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" || adapter == nil {
		panic("dnskernel: adapter name and implementation are required")
	}
	adaptersMu.Lock()
	defer adaptersMu.Unlock()
	adapters[name] = adapter
}

// ListAdapters returns sorted adapter names.
func ListAdapters() []string {
	adaptersMu.RLock()
	defer adaptersMu.RUnlock()
	names := make([]string, 0, len(adapters))
	for name := range adapters {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// AdaptConfig converts raw config bytes to JSON using the named adapter.
// An empty name or "json" returns raw unchanged.
func AdaptConfig(name string, raw []byte, options map[string]any) ([]byte, []Warning, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" || name == "json" {
		return raw, nil, nil
	}
	adaptersMu.RLock()
	a, ok := adapters[name]
	adaptersMu.RUnlock()
	if !ok {
		return nil, nil, fmt.Errorf("config adapter %q is not registered", name)
	}
	return a.Adapt(raw, options)
}
