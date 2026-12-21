package local

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestToolingCheckConfAndCheckZone(t *testing.T) {
	dir := t.TempDir()
	okScript := filepath.Join(dir, "mock-checkconf")
	failScript := filepath.Join(dir, "mock-checkzone")

	if err := os.WriteFile(okScript, []byte("#!/bin/sh\necho \"ok $1\"\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(failScript, []byte("#!/bin/sh\necho \"syntax error in $2\" >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	tl := Tooling{CheckConfBin: okScript, CheckZoneBin: failScript}

	res, err := tl.CheckConf(context.Background(), "/etc/nsd/nsd.conf")
	if err != nil || !res.OK || res.Output != "ok /etc/nsd/nsd.conf" {
		t.Fatalf("unexpected CheckConf result: res=%+v err=%v", res, err)
	}

	res2, err := tl.CheckZone(context.Background(), "example.test", "/tmp/bad.zone")
	if err != nil || res2.OK || res2.Output != "syntax error in /tmp/bad.zone" {
		t.Fatalf("unexpected CheckZone result: res=%+v err=%v", res2, err)
	}
}
