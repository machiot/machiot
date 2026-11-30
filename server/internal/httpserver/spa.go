package httpserver

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// csp allows only the dashboard's own scripts and the same-origin API and
// live socket. Inline styles are allowed for Radix positioning.
const csp = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

// SPA serves the dashboard as the router's NotFound handler: files from
// dist as they are, and index.html for every other GET, so client routes
// survive a reload. API, device, health and metrics paths, and non-GET
// requests, keep the JSON 404.
func SPA(dist fs.FS) http.HandlerFunc {
	files := http.FileServerFS(dist)
	return func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if (r.Method != http.MethodGet && r.Method != http.MethodHead) || reserved(p) {
			WriteError(w, http.StatusNotFound, "not_found", "no such endpoint")
			return
		}
		name := strings.TrimPrefix(path.Clean(p), "/")
		if st, err := fs.Stat(dist, name); err == nil && !st.IsDir() && name != "index.html" {
			if strings.HasPrefix(name, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable") // hashed names
			}
			files.ServeHTTP(w, r)
			return
		}
		// A hashed asset that is gone must not load index.html as a script.
		if strings.HasPrefix(name, "assets/") {
			WriteError(w, http.StatusNotFound, "not_found", "no such file")
			return
		}
		index, err := fs.ReadFile(dist, "index.html")
		if err != nil {
			http.Error(w, "dashboard not built: run npm --prefix web ci && npm --prefix web run build", http.StatusNotFound)
			return
		}
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Cache-Control", "no-cache")
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		if r.Method == http.MethodGet {
			_, _ = w.Write(index)
		}
	}
}

// reserved reports paths the dashboard must never answer for.
func reserved(p string) bool {
	for _, pre := range []string{"/api/", "/v1/", "/healthz/", "/metrics/"} {
		if strings.HasPrefix(p+"/", pre) {
			return true
		}
	}
	return false
}
