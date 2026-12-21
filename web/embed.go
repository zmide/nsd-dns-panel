//go:build embedweb

// Package web embeds the built Vue 3 frontend assets into the single Go binary.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var files embed.FS

func FS() fs.FS {
	site, err := fs.Sub(files, "dist")
	if err != nil {
		panic(err)
	}
	return site
}
