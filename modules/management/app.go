package management

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/light-speak/luxo/pkg/lux/api"
	"github.com/zmide/nsd-dns-panel/modules/secrets/file"
	"github.com/zmide/nsd-dns-panel/modules/state/sqlite"
	"github.com/zmide/nsd-dns-panel/modules/sync/primary"
	"github.com/zmide/nsd-dns-panel/pkg/auth"
	"github.com/zmide/nsd-dns-panel/pkg/dnskernel"
	"github.com/zmide/nsd-dns-panel/pkg/hooks"
	"github.com/zmide/nsd-dns-panel/pkg/secrets"
	"github.com/zmide/nsd-dns-panel/pkg/state"
	"github.com/zmide/nsd-dns-panel/pkg/syncer"
)

func init() {
	dnskernel.RegisterModule(&App{})
}

type uiProvider interface {
	FS() fs.FS
}

type UIConfig struct {
	Enabled *bool `json:"enabled,omitempty"`
}

type FlatteningConfig struct {
	Resolvers       []string `json:"resolvers,omitempty"`
	IntervalSeconds int      `json:"interval_seconds,omitempty"`
}

// App is the top-level "apps.management" module (standalone or embeddable in host Go processes).
type App struct {
	Listen       string            `json:"listen,omitempty"`
	WorkDir      string            `json:"work_dir,omitempty"`
	Version      string            `json:"version,omitempty"`
	DnstapListen string            `json:"dnstap_listen,omitempty"`
	UI           UIConfig              `json:"ui,omitempty"`
	Flattening   FlatteningConfig      `json:"flattening,omitempty"`
	Nodes        []NodeBootstrapConfig `json:"nodes,omitempty"`
	AuthRaw      json.RawMessage       `json:"auth,omitempty" nsddns:"namespace=auth inline_key=driver"`
	StateRaw     json.RawMessage       `json:"state,omitempty" nsddns:"namespace=state inline_key=driver"`
	SecretsRaw   json.RawMessage       `json:"secrets,omitempty" nsddns:"namespace=secrets inline_key=driver"`
	SyncRaw      json.RawMessage       `json:"sync,omitempty" nsddns:"namespace=sync inline_key=driver"`
	HooksRaw     []json.RawMessage     `json:"hooks,omitempty" nsddns:"namespace=hooks inline_key=driver"`

	// Programmatic Go embedding overrides.
	Auth            auth.Authenticator `json:"-"`
	State           state.Store        `json:"-"`
	Sealer          secrets.Sealer     `json:"-"`
	Sync            syncer.Driver      `json:"-"`
	Hooks           []hooks.Hook       `json:"-"`
	StaticFS        fs.FS              `json:"-"`
	DisableUI       bool               `json:"-"`
	DisableEnvNodes bool               `json:"-"`
	Listener        net.Listener       `json:"-"`

	logger     *slog.Logger
	manager    *Manager
	luxoRouter *api.Router
	handler    http.Handler

	srvMu      sync.Mutex
	httpServer *http.Server
	ln         net.Listener
	boundAddr  string
}

var (
	_ dnskernel.Module       = (*App)(nil)
	_ dnskernel.Provisioner  = (*App)(nil)
	_ dnskernel.Validator    = (*App)(nil)
	_ dnskernel.App          = (*App)(nil)
	_ dnskernel.CleanerUpper = (*App)(nil)
)

func (*App) ModuleInfo() dnskernel.ModuleInfo {
	return dnskernel.ModuleInfo{ID: "apps.management", New: func() dnskernel.Module { return new(App) }}
}

type loopbackOnlyAuth struct{}

func (loopbackOnlyAuth) Authenticate(r *http.Request) (*auth.Identity, error) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip != nil && ip.IsLoopback() {
		return &auth.Identity{Subject: "local", Method: "loopback"}, nil
	}
	return nil, auth.ErrUnauthorized
}

func (a *App) Provision(ctx dnskernel.Context) error {
	a.logger = ctx.Logger()
	r := ctx.Replacer()
	a.Listen = strings.TrimSpace(r.ReplaceAll(a.Listen))
	a.WorkDir = strings.TrimSpace(r.ReplaceAll(a.WorkDir))
	a.Version = strings.TrimSpace(r.ReplaceAll(a.Version))
	a.DnstapListen = strings.TrimSpace(r.ReplaceAll(a.DnstapListen))
	if a.WorkDir == "" {
		a.WorkDir = "./data"
	}
	if a.Version == "" {
		a.Version = "dev"
	}

	// Expand placeholders in configured bootstrap nodes and merge env-provided nodes.
	for i := range a.Nodes {
		a.Nodes[i].expand(r)
	}
	if !a.DisableEnvNodes {
		envNodes, err := LoadBootstrapNodesFromEnv(os.LookupEnv)
		if err != nil {
			return fmt.Errorf("apps.management: load env nodes: %w", err)
		}
		a.Nodes = mergeBootstrapNodes(a.Nodes, envNodes)
	}

	// Auth
	if a.Auth == nil {
		if len(a.AuthRaw) > 0 {
			mod, err := ctx.LoadModule(a, "AuthRaw")
			if err != nil {
				return err
			}
			a.Auth = mod.(auth.Authenticator)
		} else {
			a.Auth = loopbackOnlyAuth{}
		}
	}

	// State
	if a.State == nil {
		if len(a.StateRaw) > 0 {
			mod, err := ctx.LoadModule(a, "StateRaw")
			if err != nil {
				return err
			}
			a.State = mod.(state.Store)
		} else {
			st := &sqlite.SQLiteStore{Path: filepath.Join(a.WorkDir, "nsd-dns.db")}
			a.State = st
		}
	}

	// Secrets
	if a.Sealer == nil {
		if len(a.SecretsRaw) > 0 {
			mod, err := ctx.LoadModule(a, "SecretsRaw")
			if err != nil {
				return err
			}
			a.Sealer = mod.(secrets.Sealer)
		} else {
			fs := &file.FileSealer{Path: filepath.Join(a.WorkDir, "secret.key")}
			a.Sealer = fs
		}
	}

	// Sync Driver
	if a.Sync == nil {
		if len(a.SyncRaw) > 0 {
			mod, err := ctx.LoadModule(a, "SyncRaw")
			if err != nil {
				return err
			}
			a.Sync = mod.(syncer.Driver)
		} else {
			drv := &primary.Driver{Listen: "127.0.0.1:5354", CatalogGroupDefault: "secondary"}
			if err := drv.Provision(ctx); err != nil {
				return err
			}
			a.Sync = drv
		}
	}

	// Hooks
	if len(a.Hooks) == 0 && len(a.HooksRaw) > 0 {
		mods, err := ctx.LoadModule(a, "HooksRaw")
		if err != nil {
			return err
		}
		for _, m := range mods.([]any) {
			a.Hooks = append(a.Hooks, m.(hooks.Hook))
		}
	}

	// Embedded WebUI
	uiEnabled := !a.DisableUI
	if a.UI.Enabled != nil {
		uiEnabled = *a.UI.Enabled
	}
	if uiEnabled && a.StaticFS == nil {
		if info, err := ctx.Registry().Get("webui.embedded"); err == nil {
			if prov, ok := info.New().(uiProvider); ok {
				a.StaticFS = prov.FS()
			}
		}
	}

	a.manager = NewManager(ManagerConfig{
		Version:          a.Version,
		Store:            a.State,
		Sealer:           a.Sealer,
		Sync:             a.Sync,
		Hooks:            a.Hooks,
		Logger:           a.logger,
		FlattenResolvers: a.Flattening.Resolvers,
		FlattenInterval:  time.Duration(a.Flattening.IntervalSeconds) * time.Second,
		DnstapListen:     a.DnstapListen,
	})

	router, err := newLuxoRouter(a.manager)
	if err != nil {
		return fmt.Errorf("apps.management: init luxo router: %w", err)
	}
	a.luxoRouter = router
	a.handler = a.buildHandler()
	return nil
}

func (a *App) Validate() error {
	if a.State == nil {
		return errors.New("apps.management: state store is nil")
	}
	if a.Sealer == nil {
		return errors.New("apps.management: secrets sealer is nil")
	}
	if a.Sync == nil {
		return errors.New("apps.management: sync driver is nil")
	}
	return nil
}

func (a *App) Start(ctx context.Context) error {
	if err := os.MkdirAll(a.WorkDir, 0o755); err != nil {
		return fmt.Errorf("apps.management: create work_dir: %w", err)
	}
	if err := a.State.Open(ctx); err != nil {
		return fmt.Errorf("apps.management: open state store: %w", err)
	}
	if err := a.Sync.Start(ctx); err != nil {
		return fmt.Errorf("apps.management: start sync driver: %w", err)
	}
	// Seed/update declarative and environment-configured NSD nodes BEFORE warming up zones
	// so Hidden Primary receives all node TSIG keys and Catalog notifications cleanly.
	if err := a.manager.BootstrapNodes(ctx, a.Nodes); err != nil {
		if a.logger != nil {
			a.logger.Warn("node bootstrap completed with warnings", "error", err)
		}
	}
	// Warm up Hidden Primary with all persisted zones on boot.
	if err := a.manager.BootstrapZones(ctx); err != nil {
		if a.logger != nil {
			a.logger.Warn("zone bootstrap completed with warnings", "error", err)
		}
	}
	a.manager.StartWorkers()

	if a.Listener == nil && a.Listen == "" {
		return nil // Embedded mode: caller mounts Handler() or RegisterLuxo().
	}

	ln := a.Listener
	if ln == nil {
		var err error
		ln, err = net.Listen("tcp", a.Listen)
		if err != nil {
			return fmt.Errorf("apps.management: listen %s: %w", a.Listen, err)
		}
	}
	srv := &http.Server{
		Handler:           a.handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	a.srvMu.Lock()
	a.ln = ln
	a.httpServer = srv
	a.boundAddr = ln.Addr().String()
	a.srvMu.Unlock()

	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			if a.logger != nil {
				a.logger.Error("http server stopped", "error", err)
			}
		}
	}()
	if a.logger != nil {
		a.logger.Info("nsd-dns management server started",
			"addr", ln.Addr().String(),
			"sync_driver", a.Sync.Name(),
			"primary_dns", a.Sync.PrimaryListenAddr(),
		)
	}
	return nil
}

func (a *App) Stop(ctx context.Context) error {
	if a.manager != nil {
		a.manager.StopWorkers()
	}
	var errs []error
	a.srvMu.Lock()
	srv := a.httpServer
	a.httpServer = nil
	a.srvMu.Unlock()
	if srv != nil {
		errs = append(errs, srv.Shutdown(ctx))
	}
	if a.Sync != nil {
		errs = append(errs, a.Sync.Stop(ctx))
	}
	if a.State != nil {
		errs = append(errs, a.State.Close())
	}
	return errors.Join(errs...)
}

func (a *App) Cleanup() error { return nil }

func (a *App) Manager() *Manager        { return a.manager }
func (a *App) Handler() http.Handler    { return a.handler }
func (a *App) LuxoRouter() *api.Router  { return a.luxoRouter }
func (a *App) BoundAddr() string {
	a.srvMu.Lock()
	defer a.srvMu.Unlock()
	return a.boundAddr
}

// RegisterLuxo attaches this app's Luxo schema, handlers, and streams onto an external Router.
func (a *App) RegisterLuxo(router *api.Router) error {
	return registerLuxoInto(router, a.manager)
}
