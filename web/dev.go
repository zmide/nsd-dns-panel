//go:build !embedweb

package web

import "io/fs"

// FS returns nil in headless / dev builds (Vite serves the UI).
func FS() fs.FS {
	return nil
}
