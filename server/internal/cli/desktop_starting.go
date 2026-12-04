package cli

import (
	_ "embed"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/machiot/machiot/server/internal/progress"
)

//go:embed desktop_starting.html
var startingHTML []byte

// browserOpened is set when the starting page already opened the dashboard, so serve does not again.
var browserOpened bool

// startingPage serves a page with progress on the dashboard address (server.local_addr) while the first
// start downloads PostgreSQL, and opens it in the browser. The page reloads into the dashboard once the
// real server answers. stop frees the address for it.
// ponytail: reads local_addr from the environment only; a config file's value is ignored here.
func startingPage() (stop func()) {
	addr := os.Getenv("MACHIOT_SERVER_LOCAL_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8444"
	}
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
	browserOpened = true
	return func() { srv.Close() }
}

// jarProgress reports embedded-postgres's download (a .jar from Maven, through http.DefaultTransport) to
// the "database" task.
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
