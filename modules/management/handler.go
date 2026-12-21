package management

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/zmide/nsd-dns-panel/pkg/auth"
)

func (a *App) buildHandler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":      "ok",
			"version":     a.Version,
			"sync_driver": a.Sync.Name(),
		})
	})

	// Luxo unified Binary / JSON / WebSocket RPC endpoint.
	mux.Handle("/luvia", a.withAuth(a.luxoRouter))

	// HTTP download endpoint for BIND zonefile export.
	mux.Handle("/api/zones/", a.withAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		trimmed := strings.TrimPrefix(r.URL.Path, "/api/zones/")
		zoneID, action, ok := strings.Cut(trimmed, "/")
		if !ok || action != "export" || r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		z, err := a.manager.GetZone(r.Context(), zoneID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		text, err := a.manager.ExportBindZone(r.Context(), zoneID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", z.Name+".zone"))
		_, _ = w.Write([]byte(text))
	})))

	// Embedded Vue 3 SPA static asset handler.
	if a.StaticFS != nil {
		fileServer := http.FileServer(http.FS(a.StaticFS))
		mux.Handle("/", a.withAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			clean := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
			if clean == "" {
				clean = "index.html"
			}
			if _, err := fs.Stat(a.StaticFS, clean); err == nil {
				fileServer.ServeHTTP(w, r)
				return
			}
			// SPA history fallback to index.html.
			index, err := fs.ReadFile(a.StaticFS, "index.html")
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(index)
		})))
	} else {
		mux.Handle("/", a.withAuth(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = fmt.Fprintln(w, "nsd-dns-panel API running (build with -tags embedweb for embedded UI, or run Vite dev server)")
		})))
	}

	return mux
}

func (a *App) withAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.Auth != nil {
			id, err := a.Auth.Authenticate(r)
			if err != nil {
				if ch, ok := a.Auth.(auth.Challenger); ok {
					if val := strings.TrimSpace(ch.Challenge()); val != "" {
						w.Header().Set("WWW-Authenticate", val)
					}
				}
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			if id != nil {
				r = r.WithContext(WithActor(r.Context(), id.Subject))
			}
		}
		next.ServeHTTP(w, r)
	})
}
