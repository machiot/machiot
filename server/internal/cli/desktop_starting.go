package cli

import (
	_ "embed"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/machiot/machiot/server/internal/progress"
)

//go:embed desktop_starting.html
var startingHTML []byte

func (d *Desktop) startingPage() (stop func()) {
	addr := d.localAddr
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return func() {}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/desktop/status", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ready": false, "tasks": progress.Snapshot()})
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(startingHTML)
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln) //nolint:errcheck // ends with Close
	openBrowser(addr)
	d.browserOpened = true
	return func() { srv.Close() }
}

type jarProgress struct{ http.RoundTripper }

func (t jarProgress) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := t.RoundTripper.RoundTrip(r)
	if err == nil && res.StatusCode == http.StatusOK && strings.HasSuffix(r.URL.Path, ".jar") {
		progress.Update("database", "Downloading the database (one time)", 0, res.ContentLength)
		res.Body = struct {
			io.Reader
			io.Closer
		}{progress.Reader("database", res.Body), res.Body}
	}
	return res, err
}
