package dnskernel

import (
	"context"
	"encoding/json"
	"testing"
)

type testSubMod struct {
	Value string `json:"value"`
}

func (*testSubMod) ModuleInfo() ModuleInfo {
	return ModuleInfo{ID: "demo.sub", New: func() Module { return new(testSubMod) }}
}

func (m *testSubMod) Provision(ctx Context) error {
	m.Value = ctx.Replacer().ReplaceAll(m.Value)
	return nil
}

type testApp struct {
	SubRaw  json.RawMessage `json:"sub" nsddns:"namespace=demo inline_key=driver"`
	Sub     *testSubMod     `json:"-"`
	started bool
	stopped bool
	cleaned bool
}

func (*testApp) ModuleInfo() ModuleInfo {
	return ModuleInfo{ID: "apps.demo", New: func() Module { return new(testApp) }}
}

func (a *testApp) Provision(ctx Context) error {
	m, err := ctx.LoadModule(a, "SubRaw")
	if err != nil {
		return err
	}
	a.Sub = m.(*testSubMod)
	return nil
}

func (a *testApp) Start(context.Context) error { a.started = true; return nil }
func (a *testApp) Stop(context.Context) error  { a.stopped = true; return nil }
func (a *testApp) Cleanup() error              { a.cleaned = true; return nil }

func TestRuntimeLifecycleAndReplacer(t *testing.T) {
	t.Setenv("DEMO_SECRET", "top-secret")
	reg := NewRegistry()
	if err := reg.Register(&testSubMod{}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(&testApp{}); err != nil {
		t.Fatal(err)
	}

	raw := []byte(`{"apps":{"demo":{"sub":{"driver":"sub","value":"hello-{env.DEMO_SECRET}"}}}}`)
	rt, err := Load(raw, WithRegistry(reg))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if err := rt.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	app := rt.App("demo").(*testApp)
	if !app.started || app.Sub == nil || app.Sub.Value != "hello-top-secret" {
		t.Fatalf("unexpected app state: %+v sub=%+v", app, app.Sub)
	}
	if err := rt.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if !app.stopped || !app.cleaned {
		t.Fatalf("expected stopped and cleaned: %+v", app)
	}
}
