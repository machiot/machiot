package fwbuild

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/machiot/machiot/server/internal/config"
)

type fake struct {
	version  string
	versions atomic.Int32
	body     map[string]any
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer s3cret" {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":"unauthorized"}`)
		return
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/version":
		f.versions.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]string{"version": f.version})
	case r.Method == http.MethodPost && r.URL.Path == "/builds":
		_ = json.NewDecoder(r.Body).Decode(&f.body)
		if f.body["version"] == "bad" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":"version must be 1.2.0+<8 lowercase hex>"}`)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"id":"b1"}`)
	case r.URL.Path == "/builds/b1":
		_, _ = io.WriteString(w, `{"state":"done","log_tail":"linked"}`)
	case r.URL.Path == "/builds/b1/image":
		_, _ = w.Write([]byte("IMG"))
	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error":"no such build"}`)
	}
}

func client(t *testing.T, f *fake) *Client {
	t.Helper()
	s := httptest.NewServer(f)
	t.Cleanup(s.Close)
	return New(config.Config{Version: "1.2.0", FWBuild: config.FWBuild{URL: s.URL, Token: "s3cret"}})
}

func TestOff(t *testing.T) {
	c := New(config.Config{})
	if c != nil {
		t.Fatal("want nil client when fwbuild.url is empty")
	}
	if _, err := c.Start(context.Background(), Request{}); !errors.Is(err, ErrOff) {
		t.Fatalf("err = %v", err)
	}
}

func TestReadyChecksTheVersionOnce(t *testing.T) {
	f := &fake{version: "1.1.0"}
	c := client(t, f)
	var mm *MismatchError
	if err := c.Ready(context.Background()); !errors.As(err, &mm) || mm.Builder != "1.1.0" || mm.Server != "1.2.0" {
		t.Fatalf("err = %v", err)
	}
	f.version = "1.2.0" // fwbuild upgraded: the next call sees it
	for range 3 {
		if err := c.Ready(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if n := f.versions.Load(); n != 2 {
		t.Fatalf("GET /version called %d times, want 2", n)
	}
}

func TestBuild(t *testing.T) {
	f := &fake{version: "1.2.0"}
	c := client(t, f)
	ctx := context.Background()
	src := "// gen"
	id, err := c.Start(ctx, Request{Recipe: json.RawMessage(`{"board":"esp32-devkit"}`), LoopCPP: &src, Version: "1.2.0+0a1b2c3d"})
	if err != nil || id != "b1" {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	if f.body["loop_cpp"] != "// gen" || f.body["version"] != "1.2.0+0a1b2c3d" {
		t.Fatalf("body = %v", f.body)
	}
	st, err := c.Status(ctx, "b1")
	if err != nil || st != (Status{State: "done", LogTail: "linked"}) {
		t.Fatalf("status = %+v, err = %v", st, err)
	}
	img, err := c.Image(ctx, "b1")
	if err != nil || string(img) != "IMG" {
		t.Fatalf("image = %q, err = %v", img, err)
	}
}

func TestErrors(t *testing.T) {
	c := client(t, &fake{version: "1.2.0"})
	var he *HTTPError
	if _, err := c.Start(context.Background(), Request{Version: "bad"}); !errors.As(err, &he) || he.Status != 400 || he.Msg == "" {
		t.Fatalf("err = %v", err)
	}
	if _, err := c.Status(context.Background(), "nope"); !errors.As(err, &he) || he.Status != 404 {
		t.Fatalf("err = %v", err)
	}
}
