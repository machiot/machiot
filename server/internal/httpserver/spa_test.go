package httpserver

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestSPA(t *testing.T) {
	dist := fstest.MapFS{
		"index.html":        {Data: []byte("<!doctype html><div id=root></div>")},
		"assets/index-1.js": {Data: []byte("console.log(1)")},
	}
	h := NewRouter(pinger{}, []Route{{Method: http.MethodGet, Pattern: "/api/v1/x", Handler: http.NotFoundHandler()}})
	h.NotFound(SPA(dist))

	for _, tc := range []struct {
		method, path string
		status       int
		want         string // body prefix
		cache        string
	}{
		{"GET", "/", 200, "<!doctype html>", "no-cache"},
		{"GET", "/devices/d1/pins", 200, "<!doctype html>", "no-cache"},
		{"HEAD", "/login", 200, "", "no-cache"},
		{"GET", "/assets/index-1.js", 200, "console.log", "public, max-age=31536000, immutable"},
		{"GET", "/assets/gone.js", 404, `{"code":"not_found"`, "no-store"},
		{"GET", "/api/v1/nope", 404, `{"code":"not_found"`, "no-store"},
		{"GET", "/api", 404, `{"code":"not_found"`, "no-store"},
		{"GET", "/v1/device/nope", 404, `{"code":"not_found"`, "no-store"},
		{"GET", "/healthz/x", 404, `{"code":"not_found"`, "no-store"},
		{"GET", "/metrics", 404, `{"code":"not_found"`, "no-store"},
		{"POST", "/devices", 404, `{"code":"not_found"`, "no-store"},
		{"POST", "/api/v1/x", 405, `{"code":"method_not_allowed"`, "no-store"},
		{"GET", "/healthz", 200, "ok", ""},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != tc.status || !strings.HasPrefix(rec.Body.String(), tc.want) || rec.Header().Get("Cache-Control") != tc.cache {
			t.Errorf("%s %s = %d %q cache %q", tc.method, tc.path, rec.Code, rec.Body.String(), rec.Header().Get("Cache-Control"))
		}
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Errorf("index CSP = %q", csp)
	}

	rec = httptest.NewRecorder()
	SPA(fstest.MapFS{".gitkeep": {}}).ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 404 || !strings.Contains(rec.Body.String(), "dashboard not built") {
		t.Errorf("unbuilt dashboard = %d %q", rec.Code, rec.Body.String())
	}
}
