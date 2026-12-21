package dnskernel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
)

type cleanupStack struct {
	mu  sync.Mutex
	fns []func() error
}

func (s *cleanupStack) add(fn func() error) {
	if fn == nil {
		return
	}
	s.mu.Lock()
	s.fns = append(s.fns, fn)
	s.mu.Unlock()
}

func (s *cleanupStack) merge(other *cleanupStack) {
	if other == nil {
		return
	}
	other.mu.Lock()
	fns := other.fns
	other.fns = nil
	other.mu.Unlock()
	if len(fns) == 0 {
		return
	}
	s.mu.Lock()
	s.fns = append(s.fns, fns...)
	s.mu.Unlock()
}

func (s *cleanupStack) run() error {
	s.mu.Lock()
	fns := s.fns
	s.fns = nil
	s.mu.Unlock()
	var errs []error
	for i := len(fns) - 1; i >= 0; i-- {
		if err := fns[i](); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Context carries runtime dependencies, scoped logging, placeholder expansion,
// and resource cleanup registration during module provisioning.
type Context struct {
	context.Context
	registry *Registry
	logger   *slog.Logger
	replacer *Replacer
	cleanups *cleanupStack
	apps     map[string]App
}

// ContextOption configures a standalone Context created by NewContext.
type ContextOption func(*Context)

func WithContextRegistry(r *Registry) ContextOption {
	return func(c *Context) {
		if r != nil {
			c.registry = r
		}
	}
}

func WithContextLogger(l *slog.Logger) ContextOption {
	return func(c *Context) {
		if l != nil {
			c.logger = l
		}
	}
}

func WithContextReplacer(r *Replacer) ContextOption {
	return func(c *Context) {
		if r != nil {
			c.replacer = r
		}
	}
}

// NewContext creates a standalone provisioning Context along with its LIFO cleanup function.
func NewContext(parent context.Context, opts ...ContextOption) (Context, func() error) {
	if parent == nil {
		parent = context.Background()
	}
	c := Context{
		Context:  parent,
		registry: DefaultRegistry(),
		logger:   slog.Default(),
		replacer: DefaultReplacer(),
		cleanups: &cleanupStack{},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&c)
		}
	}
	return c, c.cleanups.run
}

func (c Context) Registry() *Registry {
	if c.registry == nil {
		return DefaultRegistry()
	}
	return c.registry
}

func (c Context) Logger() *slog.Logger {
	if c.logger == nil {
		return slog.Default()
	}
	return c.logger
}

func (c Context) WithLogger(l *slog.Logger) Context {
	if l != nil {
		c.logger = l
	}
	return c
}

func (c Context) Replacer() *Replacer {
	if c.replacer == nil {
		return DefaultReplacer()
	}
	return c.replacer
}

func (c Context) OnCleanup(fn func() error) {
	if c.cleanups != nil {
		c.cleanups.add(fn)
	}
}

func (c Context) App(name string) (App, bool) {
	if c.apps == nil {
		return nil, false
	}
	a, ok := c.apps[name]
	return a, ok
}

// LoadModuleByID instantiates, decodes, provisions, and validates a module by ID.
func (c Context) LoadModuleByID(id ModuleID, raw json.RawMessage) (any, error) {
	info, err := c.Registry().Get(id)
	if err != nil {
		return nil, err
	}
	mod := info.New()
	if mod == nil {
		return nil, fmt.Errorf("module %q constructor returned nil", id)
	}
	if err := decodeModuleJSON(id, raw, mod); err != nil {
		return nil, err
	}
	return c.provisionModule(id, mod)
}

func (c Context) provisionModule(id ModuleID, mod any) (any, error) {
	localCleanups := &cleanupStack{}
	child := c
	child.cleanups = localCleanups
	if id != "" {
		child.logger = c.Logger().With(slog.String("module", string(id)))
	}
	if p, ok := mod.(Provisioner); ok {
		if err := p.Provision(child); err != nil {
			_ = localCleanups.run()
			return nil, fmt.Errorf("provision %s: %w", id, err)
		}
	}
	if cu, ok := mod.(CleanerUpper); ok {
		localCleanups.add(cu.Cleanup)
	}
	if v, ok := mod.(Validator); ok {
		if err := v.Validate(); err != nil {
			_ = localCleanups.run()
			return nil, fmt.Errorf("validate %s: %w", id, err)
		}
	}
	if c.cleanups != nil {
		c.cleanups.merge(localCleanups)
	}
	return mod, nil
}

func decodeModuleJSON(id ModuleID, raw json.RawMessage, dst any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("decode module %q config: %w", id, err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fmt.Errorf("decode module %q config: trailing data", id)
	}
	return nil
}

// LoadModule decodes, provisions, and validates child modules from structPtr's
// field tagged with `nsddns:"namespace=... inline_key=..."`.
func (c Context) LoadModule(structPtr any, fieldName string) (any, error) {
	rv := reflect.ValueOf(structPtr)
	if rv.Kind() != reflect.Pointer || rv.IsNil() || rv.Elem().Kind() != reflect.Struct {
		return nil, fmt.Errorf("LoadModule requires a non-nil pointer to struct")
	}
	sv := rv.Elem()
	st := sv.Type()
	field, ok := st.FieldByName(fieldName)
	if !ok {
		return nil, fmt.Errorf("struct %s has no field %q", st.Name(), fieldName)
	}
	ns, inlineKey, err := parseModuleTag(field.Tag.Get("nsddns"))
	if err != nil {
		return nil, fmt.Errorf("field %s.%s: %w", st.Name(), fieldName, err)
	}
	val := sv.FieldByIndex(field.Index)
	switch raw := val.Interface().(type) {
	case json.RawMessage:
		if len(bytes.TrimSpace(raw)) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return nil, nil
		}
		if inlineKey == "" {
			return nil, fmt.Errorf("field %s.%s requires inline_key tag", st.Name(), fieldName)
		}
		return c.loadInlineObject(ns, inlineKey, raw)
	case []json.RawMessage:
		if len(raw) == 0 {
			return nil, nil
		}
		if inlineKey == "" {
			return nil, fmt.Errorf("field %s.%s requires inline_key tag", st.Name(), fieldName)
		}
		local := &cleanupStack{}
		sub := c
		sub.cleanups = local
		out := make([]any, 0, len(raw))
		for i, item := range raw {
			mod, err := sub.loadInlineObject(ns, inlineKey, item)
			if err != nil {
				_ = local.run()
				return nil, fmt.Errorf("%s[%d]: %w", fieldName, i, err)
			}
			out = append(out, mod)
		}
		if c.cleanups != nil {
			c.cleanups.merge(local)
		}
		return out, nil
	case ModuleMap:
		return c.loadModuleMap(ns, raw)
	case map[string]json.RawMessage:
		return c.loadModuleMap(ns, raw)
	default:
		return nil, fmt.Errorf("unsupported module field type %T on %s.%s", raw, st.Name(), fieldName)
	}
}

func (c Context) loadModuleMap(namespace string, m map[string]json.RawMessage) (map[string]any, error) {
	if len(m) == 0 {
		return map[string]any{}, nil
	}
	local := &cleanupStack{}
	sub := c
	sub.cleanups = local
	out := make(map[string]any, len(m))
	for _, key := range slices.Sorted(maps.Keys(m)) {
		id := qualifyModuleID(namespace, key)
		mod, err := sub.LoadModuleByID(id, m[key])
		if err != nil {
			_ = local.run()
			return nil, err
		}
		out[key] = mod
	}
	if c.cleanups != nil {
		c.cleanups.merge(local)
	}
	return out, nil
}

func (c Context) loadInlineObject(namespace, inlineKey string, raw json.RawMessage) (any, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, fmt.Errorf("invalid module JSON object: %w", err)
	}
	keyRaw, ok := obj[inlineKey]
	if !ok {
		return nil, fmt.Errorf("missing module selector key %q", inlineKey)
	}
	var name string
	if err := json.Unmarshal(keyRaw, &name); err != nil || strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("module selector %q must be a non-empty string", inlineKey)
	}
	delete(obj, inlineKey)
	stripped, err := json.Marshal(obj)
	if err != nil {
		return nil, err
	}
	id := qualifyModuleID(namespace, strings.TrimSpace(name))
	return c.LoadModuleByID(id, stripped)
}

func qualifyModuleID(namespace, name string) ModuleID {
	if namespace == "" || strings.Contains(name, ".") {
		return ModuleID(name)
	}
	return ModuleID(namespace + "." + name)
}

func parseModuleTag(tag string) (namespace, inlineKey string, err error) {
	if strings.TrimSpace(tag) == "" {
		return "", "", errors.New("missing nsddns struct tag")
	}
	for part := range strings.FieldsSeq(tag) {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			return "", "", fmt.Errorf("invalid nsddns tag directive %q", part)
		}
		switch k {
		case "namespace":
			namespace = v
		case "inline_key":
			inlineKey = v
		default:
			return "", "", fmt.Errorf("unknown nsddns tag key %q", k)
		}
	}
	return namespace, inlineKey, nil
}
