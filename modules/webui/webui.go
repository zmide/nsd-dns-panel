package webui

import (
	"io/fs"

	"github.com/zmide/nsd-dns-panel/pkg/dnskernel"
	"github.com/zmide/nsd-dns-panel/web"
)

func init() {
	dnskernel.RegisterModule(&WebUI{})
}

type WebUI struct{}

func (*WebUI) ModuleInfo() dnskernel.ModuleInfo {
	return dnskernel.ModuleInfo{ID: "webui.embedded", New: func() dnskernel.Module { return new(WebUI) }}
}

func (*WebUI) FS() fs.FS {
	return web.FS()
}
