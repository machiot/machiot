package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/machiot/machiot/server/internal/config"
)

type pinger struct{ err error }

func (p pinger) Ping(context.Context) error { return p.err }

func status(h http.Handler, method, path string) int {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec.Code
}

func TestHealthz(t *testing.T) {
	if got := status(NewRouter(pinger{}, nil), http.MethodGet, "/healthz"); got != http.StatusOK {
		t.Errorf("healthy: %d", got)
	}
	if got := status(NewRouter(pinger{errors.New("down")}, nil), http.MethodGet, "/healthz"); got != http.StatusServiceUnavailable {
		t.Errorf("database down: %d, want 503", got)
	}
}

func TestRoutesAreMounted(t *testing.T) {
	created := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusCreated) })
	h := NewRouter(pinger{}, []Route{{Method: http.MethodPost, Pattern: "/x", Handler: created}})
	if got := status(h, http.MethodPost, "/x"); got != http.StatusCreated {
		t.Errorf("POST /x: %d", got)
	}
	if got := status(h, http.MethodGet, "/x"); got != http.StatusMethodNotAllowed {
		t.Errorf("GET /x: %d, want 405", got)
	}
	if got := status(h, http.MethodGet, "/nope"); got != http.StatusNotFound {
		t.Errorf("GET /nope: %d, want 404", got)
	}
}

func TestDevModeServesPlainHTTP(t *testing.T) {
	ln, err := listen(config.Config{Server: config.Server{Addr: "127.0.0.1:0", DevMode: true}})
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: NewRouter(pinger{}, nil)}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()
	resp, err := http.Get("http://" + ln.Addr().String() + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(body) != "ok" {
		t.Fatalf("got %d %q", resp.StatusCode, body)
	}
}

func TestTLSNeedsReadableCertificate(t *testing.T) {
	_, err := listen(config.Config{Server: config.Server{
		Addr: "127.0.0.1:0",
		TLS:  config.TLS{CertFile: "missing.pem", KeyFile: "missing.key"},
	}})
	if err == nil || !strings.Contains(err.Error(), "tls") {
		t.Fatalf("got %v, want a tls error", err)
	}
}

func TestErrorsAreJSON(t *testing.T) {
	boom := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") })
	h := NewRouter(pinger{}, []Route{
		{Method: http.MethodPost, Pattern: "/x", Handler: boom},
	})
	cases := []struct {
		method, path string
		status       int
		code         string
	}{
		{http.MethodGet, "/nope", http.StatusNotFound, "not_found"},
		{http.MethodGet, "/x", http.StatusMethodNotAllowed, "method_not_allowed"},
		{http.MethodPost, "/x", http.StatusInternalServerError, "internal"},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, nil))
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if rec.Code != c.status || body["code"] != c.code || body["details"] == nil {
			t.Errorf("%s %s: %d %q, want %d with code %q", c.method, c.path, rec.Code, rec.Body, c.status, c.code)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
			t.Errorf("%s %s: Content-Type %q", c.method, c.path, ct)
		}
	}
}

func TestAbortHandlerStillAborts(t *testing.T) {
	abort := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })
	h := NewRouter(pinger{}, []Route{{Method: http.MethodGet, Pattern: "/a", Handler: abort}})
	defer func() {
		if rec := recover(); rec != http.ErrAbortHandler {
			t.Fatalf("recovered %v, want http.ErrAbortHandler re-panicked", rec)
		}
	}()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/a", nil))
}
