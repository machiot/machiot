package ota

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/httpserver"
)

func TestDownload(t *testing.T) {
	f := setup(t)
	image := []byte("firmware image")
	fw, err := f.s.Upload(ctx, f.org, "esp32-devkit", "1.2.0", f.sign(image), bytes.NewReader(image))
	if err != nil {
		t.Fatal(err)
	}
	other, err := f.s.Upload(ctx, f.org, "esp8266-nodemcu", "1.2.0", f.sign(image), bytes.NewReader(image))
	if err != nil {
		t.Fatal(err)
	}
	auth := func(_ context.Context, id, secret string) (devices.Device, error) {
		if id == "dev-1" && secret == "s" {
			return devices.Device{ID: id, OrgID: f.org, Board: "esp32-devkit"}, nil
		}
		return devices.Device{}, devices.ErrUnauthorized
	}
	r := chi.NewRouter()
	r.Method("GET", "/v1/device/firmware/{id}", f.s.Download(auth, httpserver.NewLimiter(100, 100), slog.New(slog.DiscardHandler)))
	srv := httptest.NewServer(r)
	defer srv.Close()

	get := func(id, cred, rng string) (*http.Response, []byte) {
		req, _ := http.NewRequest("GET", srv.URL+"/v1/device/firmware/"+id, nil)
		req.Header.Set("Authorization", "Device "+cred)
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, b
	}
	if res, b := get(fw.ID, "dev-1:s", ""); res.StatusCode != 200 || !bytes.Equal(b, image) || res.Header.Get("ETag") != `"`+fw.SHA256+`"` {
		t.Fatalf("download: %d %q %v", res.StatusCode, b, res.Header)
	}
	if res, b := get(fw.ID, "dev-1:s", "bytes=9-"); res.StatusCode != 206 || string(b) != "image" {
		t.Fatalf("resume: %d %q", res.StatusCode, b)
	}
	if res, _ := get(fw.ID, "dev-1:wrong", ""); res.StatusCode != 401 {
		t.Fatalf("bad secret: %d", res.StatusCode)
	}
	for _, id := range []string{other.ID, "nope"} {
		if res, _ := get(id, "dev-1:s", ""); res.StatusCode != 404 {
			t.Fatalf("%s: %d, want 404", id, res.StatusCode)
		}
	}
}
