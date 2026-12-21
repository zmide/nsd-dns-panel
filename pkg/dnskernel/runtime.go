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
	"slices"
	"sync"
	"time"
)

type runtimeState int

const (
	stateNew runtimeState = iota
	stateProvisioned
	stateValidated
	stateRunning
	stateStopped
)

// Runtime hosts one isolated instance of apps and pluggable modules.
type Runtime struct {
	mu           sync.Mutex
	state        runtimeState
	cfg          Config
	registry     *Registry
	logger       *slog.Logger
	loggerCustom bool
	replacer     *Replacer
	adapterName  string
	adapterOpts  map[string]any
	injectedApps map[string]App

	apps     map[string]App
	appOrder []string
	started  []string
	ctx      Context
	cleanup  func() error
}

// Option configures a Runtime instance.
type Option func(*Runtime)

func WithRegistry(r *Registry) Option {
	return func(rt *Runtime) {
		if r != nil {
			rt.registry = r
		}
	}
}

func WithLogger(l *slog.Logger) Option {
	return func(rt *Runtime) {
		if l != nil {
			rt.logger = l
			rt.loggerCustom = true
		}
	}
}

func WithReplacer(r *Replacer) Option {
	return func(rt *Runtime) {
		if r != nil {
			rt.replacer = r
		}
	}
}

func WithConfig(cfg Config) Option {
	return func(rt *Runtime) {
		rt.cfg = cfg
	}
}

func WithApp(name string, app App) Option {
	return func(rt *Runtime) {
		if rt.injectedApps == nil {
			rt.injectedApps = make(map[string]App)
		}
		rt.injectedApps[name] = app
	}
}

func WithAdapter(name string) Option {
	return func(rt *Runtime) {
		rt.adapterName = name
	}
}

func WithAdapterOptions(opts map[string]any) Option {
	return func(rt *Runtime) {
		rt.adapterOpts = opts
	}
}

// New constructs a Runtime from programmatic options.
func New(opts ...Option) (*Runtime, error) {
	rt := &Runtime{
		registry: DefaultRegistry(),
		replacer: DefaultReplacer(),
		apps:     make(map[string]App),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(rt)
		}
	}
	if !rt.loggerCustom {
		l, err := BuildLogger(rt.cfg.Logging, nil)
		if err != nil {
			return nil, err
		}
		rt.logger = l
	}
	return rt, nil
}

// Load constructs a Runtime from raw JSON or an adapted config format.
func Load(raw []byte, opts ...Option) (*Runtime, error) {
	rt := &Runtime{
		registry: DefaultRegistry(),
		replacer: DefaultReplacer(),
		apps:     make(map[string]App),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(rt)
		}
	}
	adapted, _, err := AdaptConfig(rt.adapterName, raw, rt.adapterOpts)
	if err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(adapted)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		var cfg Config
		dec := json.NewDecoder(bytes.NewReader(trimmed))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&cfg); err != nil {
			return nil, fmt.Errorf("decode config: %w", err)
		}
		var extra any
		if err := dec.Decode(&extra); err != io.EOF {
			return nil, fmt.Errorf("decode config: trailing data")
		}
		rt.cfg = cfg
	}
	if !rt.loggerCustom {
		l, err := BuildLogger(rt.cfg.Logging, nil)
		if err != nil {
			return nil, err
		}
		rt.logger = l
	}
	return rt, nil
}

func (rt *Runtime) Provision(ctx context.Context) error {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.state != stateNew {
		return fmt.Errorf("runtime cannot provision from state %d", rt.state)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	rctx, cleanup := NewContext(
		ctx,
		WithContextRegistry(rt.registry),
		WithContextLogger(rt.logger),
		WithContextReplacer(rt.replacer),
	)
	rctx.apps = make(map[string]App)

	appNames := make(map[string]struct{}, len(rt.cfg.AppsRaw)+len(rt.injectedApps))
	for name := range rt.cfg.AppsRaw {
		appNames[name] = struct{}{}
	}
	for name := range rt.injectedApps {
		appNames[name] = struct{}{}
	}
	order := slices.Sorted(maps.Keys(appNames))

	fail := func(err error) error {
		_ = cleanup()
		return err
	}

	for _, name := range order {
		if app, injected := rt.injectedApps[name]; injected {
			if app == nil {
				return fail(fmt.Errorf("injected app %q is nil", name))
			}
			id := qualifyModuleID("apps", name)
			if m, ok := app.(Module); ok {
				id = m.ModuleInfo().ID
			}
			if err := provisionOnly(rctx, id, app); err != nil {
				return fail(err)
			}
			rctx.apps[name] = app
			continue
		}
		id := qualifyModuleID("apps", name)
		info, err := rctx.Registry().Get(id)
		if err != nil {
			return fail(err)
		}
		mod := info.New()
		if mod == nil {
			return fail(fmt.Errorf("app module %q constructor returned nil", id))
		}
		if err := decodeModuleJSON(id, rt.cfg.AppsRaw[name], mod); err != nil {
			return fail(err)
		}
		app, ok := mod.(App)
		if !ok {
			return fail(fmt.Errorf("module %q does not implement dnskernel.App", id))
		}
		if err := provisionOnly(rctx, id, app); err != nil {
			return fail(err)
		}
		rctx.apps[name] = app
	}

	rt.apps = rctx.apps
	rt.appOrder = order
	rt.ctx = rctx
	rt.cleanup = cleanup
	rt.state = stateProvisioned
	return nil
}

func provisionOnly(parent Context, id ModuleID, mod any) error {
	local := &cleanupStack{}
	child := parent
	child.cleanups = local
	if id != "" {
		child.logger = parent.Logger().With(slog.String("module", string(id)))
	}
	if p, ok := mod.(Provisioner); ok {
		if err := p.Provision(child); err != nil {
			_ = local.run()
			return fmt.Errorf("provision %s: %w", id, err)
		}
	}
	if cu, ok := mod.(CleanerUpper); ok {
		local.add(cu.Cleanup)
	}
	if parent.cleanups != nil {
		parent.cleanups.merge(local)
	}
	return nil
}

func (rt *Runtime) Validate() error {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.state != stateProvisioned {
		return fmt.Errorf("runtime cannot validate from state %d", rt.state)
	}
	for _, name := range rt.appOrder {
		if v, ok := rt.apps[name].(Validator); ok {
			if err := v.Validate(); err != nil {
				return fmt.Errorf("validate app %q: %w", name, err)
			}
		}
	}
	rt.state = stateValidated
	return nil
}

func (rt *Runtime) Start(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	rt.mu.Lock()
	st := rt.state
	rt.mu.Unlock()

	if st == stateNew {
		if err := rt.Provision(ctx); err != nil {
			return err
		}
		st = stateProvisioned
	}
	if st == stateProvisioned {
		if err := rt.Validate(); err != nil {
			_ = rt.Stop(ctx)
			return err
		}
	}

	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.state != stateValidated {
		return fmt.Errorf("runtime cannot start from state %d", rt.state)
	}

	for _, name := range rt.appOrder {
		if err := rt.apps[name].Start(ctx); err != nil {
			stopErr := rt.stopLocked(context.WithoutCancel(ctx))
			return errors.Join(fmt.Errorf("start app %q: %w", name, err), stopErr)
		}
		rt.started = append(rt.started, name)
	}
	rt.state = stateRunning
	return nil
}

func (rt *Runtime) Stop(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.stopLocked(ctx)
}

func (rt *Runtime) stopLocked(ctx context.Context) error {
	if rt.state == stateStopped {
		return nil
	}
	var errs []error
	for i := len(rt.started) - 1; i >= 0; i-- {
		name := rt.started[i]
		if err := rt.apps[name].Stop(ctx); err != nil {
			errs = append(errs, fmt.Errorf("stop app %q: %w", name, err))
		}
	}
	rt.started = nil
	if rt.cleanup != nil {
		if err := rt.cleanup(); err != nil {
			errs = append(errs, err)
		}
		rt.cleanup = nil
	}
	rt.state = stateStopped
	return errors.Join(errs...)
}

func (rt *Runtime) Run(ctx context.Context) error {
	if err := rt.Start(ctx); err != nil {
		return err
	}
	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return rt.Stop(shutdownCtx)
}

func (rt *Runtime) App(name string) App {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.apps[name]
}

func (rt *Runtime) Apps() map[string]App {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	out := make(map[string]App, len(rt.apps))
	maps.Copy(out, rt.apps)
	return out
}

func (rt *Runtime) Logger() *slog.Logger { return rt.logger }
func (rt *Runtime) Registry() *Registry  { return rt.registry }
func (rt *Runtime) Config() Config       { return rt.cfg }
