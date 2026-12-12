package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/updater"
)

func TestUpdateHandlers(t *testing.T) {
	var gh *httptest.Server
	gh = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/setup.exe" {
			_, _ = w.Write([]byte("SETUP"))
			return
		}
		fmt.Fprintf(w, `[{"tag_name":"v0.2.0","published_at":"2026-12-01T00:00:00Z","assets":[{"name":"machiot-0.2.0-windows-setup.exe","browser_download_url":"%s/setup.exe","digest":"sha256:%x"}]}]`, gh.URL, sha256.Sum256([]byte("SETUP")))
	}))
	defer gh.Close()

	defer func(u string) { updater.ReleasesURL = u }(updater.ReleasesURL)
	updater.ReleasesURL = gh.URL

	svc := updater.New(updater.Options{
		Enabled:        true,
		Desktop:        true,
		AutoDownload:   false,
		Dir:            t.TempDir(),
		CurrentVersion: "0.1.0",
		Platform:       updater.Platform{GOOS: "windows", GOARCH: "amd64"},
	})
	defer svc.Close()

	d := Deps{
		Cfg:     config.Config{Server: config.Server{LocalAddr: "127.0.0.1:8444"}},
		Updater: svc,
	}

	rec := httptest.NewRecorder()
	checkUpdates(d).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/updates/check", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("check status = %d: %s", rec.Code, rec.Body.String())
	}
	var st updater.Status
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.LatestVersion != "0.2.0" || st.State != updater.StateAvailable {
		t.Fatalf("after check: %+v", st)
	}

	rec = httptest.NewRecorder()
	patchReq := httptest.NewRequest(http.MethodPatch, "/api/v1/updates", strings.NewReader(`{"auto_download":true}`))
	patchReq.Header.Set("Content-Type", "application/json")
	patchUpdates(d).ServeHTTP(rec, patchReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch status = %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if !st.AutoDownload {
		t.Fatal("expected auto_download=true")
	}

	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "https://lan.example/api/v1/updates/install", nil)
	installUpdate(d).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-local install status = %d, want 403", rec.Code)
	}

	for i := 0; svc.Status().State != updater.StateDownloaded; i++ {
		if i > 200 {
			t.Fatalf("download did not finish: %+v", svc.Status())
		}
		time.Sleep(10 * time.Millisecond)
	}
	rec = httptest.NewRecorder()
	getUpdates(d).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "https://lan.example/api/v1/updates", nil))
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.State != updater.StateDownloaded || st.CanInstall {
		t.Fatalf("LAN status: %+v", st)
	}
}

func TestDownloadRefusesSameVersion(t *testing.T) {
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"tag_name":"v0.2.0","assets":[{"name":"machiot-0.2.0-windows-setup.exe","browser_download_url":"http://x/setup.exe"}]}]`))
	}))
	defer gh.Close()
	defer func(u string) { updater.ReleasesURL = u }(updater.ReleasesURL)
	updater.ReleasesURL = gh.URL

	svc := updater.New(updater.Options{Enabled: true, Desktop: true, Dir: t.TempDir(), CurrentVersion: "0.2.0",
		Platform: updater.Platform{GOOS: "windows", GOARCH: "amd64"}})
	defer svc.Close()
	if _, err := svc.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	gh.Close()
	_, _ = svc.Check(t.Context())

	rec := httptest.NewRecorder()
	downloadUpdate(Deps{Updater: svc}).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/updates/download", nil))
	if rec.Code != http.StatusConflict {
		t.Fatalf("download status = %d, want 409: %s", rec.Code, rec.Body.String())
	}
}

func TestUpdatesOffIsReadOnly(t *testing.T) {
	svc := updater.New(updater.Options{Enabled: false, Dir: t.TempDir(), CurrentVersion: "0.1.0"})
	defer svc.Close()
	d := Deps{Updater: svc}

	rec := httptest.NewRecorder()
	getUpdates(d).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/updates", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"current_version":"0.1.0"`) {
		t.Fatalf("get = %d %s", rec.Code, rec.Body.String())
	}
	for name, h := range map[string]http.Handler{"check": checkUpdates(d), "download": downloadUpdate(d), "patch": patchUpdates(d)} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"auto_download":true}`)))
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "updates_off") {
			t.Errorf("%s = %d %s, want 409 updates_off", name, rec.Code, rec.Body.String())
		}
	}

	rec = httptest.NewRecorder()
	getUpdates(Deps{Cfg: config.Config{Version: "0.3.0"}}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/updates", nil))
	if !strings.Contains(rec.Body.String(), `"current_version":"0.3.0"`) {
		t.Fatalf("nil updater get: %s", rec.Body.String())
	}
}

func TestDownloadHandlerAndPatchValidation(t *testing.T) {
	var gh *httptest.Server
	gh = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/setup.exe" {
			_, _ = w.Write([]byte("SETUP"))
			return
		}
		fmt.Fprintf(w, `[{"tag_name":"v0.2.0","assets":[{"name":"machiot-0.2.0-windows-setup.exe","browser_download_url":"%s/setup.exe","digest":"sha256:%x"}]}]`, gh.URL, sha256.Sum256([]byte("SETUP")))
	}))
	defer gh.Close()
	defer func(u string) { updater.ReleasesURL = u }(updater.ReleasesURL)
	updater.ReleasesURL = gh.URL

	svc := updater.New(updater.Options{Enabled: true, Desktop: true, Dir: t.TempDir(), CurrentVersion: "0.1.0",
		Platform: updater.Platform{GOOS: "windows", GOARCH: "amd64"}})
	defer svc.Close()
	d := Deps{Updater: svc}

	rec := httptest.NewRecorder()
	patch := httptest.NewRequest(http.MethodPatch, "/api/v1/updates", strings.NewReader(`{}`))
	patch.Header.Set("Content-Type", "application/json")
	patchUpdates(d).ServeHTTP(rec, patch)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("patch without auto_download = %d, want 400", rec.Code)
	}

	if _, err := svc.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	downloadUpdate(d).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/updates/download", nil))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("download = %d, want 202: %s", rec.Code, rec.Body.String())
	}
	for i := 0; svc.Status().State != updater.StateDownloaded; i++ {
		if i > 200 {
			t.Fatalf("download did not finish: %+v", svc.Status())
		}
		time.Sleep(10 * time.Millisecond)
	}
	rec = httptest.NewRecorder()
	downloadUpdate(d).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/updates/download", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("cached download = %d, want 200", rec.Code)
	}
}

func TestInstallLocalNotReady(t *testing.T) {
	svc := updater.New(updater.Options{Enabled: true, Desktop: true, Dir: t.TempDir(), CurrentVersion: "0.1.0"})
	defer svc.Close()
	d := Deps{Cfg: config.Config{Server: config.Server{LocalAddr: "127.0.0.1:8444"}}, Updater: svc}

	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8444/api/v1/updates/install", nil)
	req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8444}))
	rec := httptest.NewRecorder()
	installUpdate(d).ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "update_not_ready") {
		t.Fatalf("install = %d %s, want 409 update_not_ready", rec.Code, rec.Body.String())
	}
}
