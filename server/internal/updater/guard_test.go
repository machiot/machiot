package updater

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A release that publishes no digest and no checksums.txt is never accepted:
// the installer runs elevated.
func TestDownloadRefusesUnverified(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/setup.exe" {
			_, _ = w.Write([]byte("SETUP"))
			return
		}
		fmt.Fprintf(w, `[{"tag_name":"v0.2.0","assets":[{"name":"machiot-0.2.0-windows-setup.exe","browser_download_url":"%s/setup.exe"}]}]`, srv.URL)
	}))
	defer srv.Close()
	defer func(u string) { ReleasesURL = u }(ReleasesURL)
	ReleasesURL = srv.URL

	dir := t.TempDir()
	svc := New(Options{Enabled: true, Desktop: true, Dir: dir, CurrentVersion: "0.1.0",
		Platform: Platform{GOOS: "windows", GOARCH: "amd64"}})
	defer svc.Close()

	st, err := svc.Download(context.Background())
	if err == nil || !strings.Contains(err.Error(), "no checksum") || st.State != StateError {
		t.Fatalf("Download: state=%s err=%v, want error about the missing checksum", st.State, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "machiot-0.2.0-windows-setup.exe")); err == nil {
		t.Fatal("unverified installer was saved")
	}
}

func TestDownloadHTTPError(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/setup.exe" {
			http.Error(w, "gone", http.StatusInternalServerError)
			return
		}
		fmt.Fprintf(w, `[{"tag_name":"v0.2.0","assets":[{"name":"machiot-0.2.0-windows-setup.exe","browser_download_url":"%s/setup.exe","digest":"sha256:%064d"}]}]`, srv.URL, 0)
	}))
	defer srv.Close()
	defer func(u string) { ReleasesURL = u }(ReleasesURL)
	ReleasesURL = srv.URL

	svc := New(Options{Enabled: true, Dir: t.TempDir(), CurrentVersion: "0.1.0", Platform: Platform{GOOS: "windows", GOARCH: "amd64"}})
	defer svc.Close()
	st, err := svc.Download(context.Background())
	if err == nil || !strings.Contains(err.Error(), "http 500") || st.State != StateError || st.Error == "" {
		t.Fatalf("Download: %+v %v", st, err)
	}
}

// While a check runs it may replace the release, so no download may start.
func TestNoDownloadDuringCheck(t *testing.T) {
	svc := New(Options{CurrentVersion: "0.1.0", Platform: Platform{GOOS: "windows", GOARCH: "amd64"}})
	defer svc.Close()
	svc.release = &Release{Version: "0.2.0", Asset: Asset{Name: "x.exe"}}
	svc.checking = true
	if svc.StartDownload() {
		t.Fatal("StartDownload ran during a check")
	}
	if _, err := svc.Download(context.Background()); err == nil {
		t.Fatal("Download ran during a check")
	}
}

func TestInstallNotReady(t *testing.T) {
	svc := New(Options{CurrentVersion: "0.1.0"})
	defer svc.Close()
	if _, err := svc.Install(); err == nil {
		t.Fatal("Install with nothing downloaded succeeded")
	}
	svc.release = &Release{Version: "0.2.0", AssetKind: AssetInstaller}
	svc.downloaded = filepath.Join(t.TempDir(), "gone.exe")
	if _, err := svc.Install(); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("Install of a missing file: %v", err)
	}
}

// The loop checks once after startDelay, then every CheckEvery, until ctx ends;
// disabled, it never contacts GitHub.
func TestStartLoop(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	defer func(u string, d time.Duration) { ReleasesURL, startDelay = u, d }(ReleasesURL, startDelay)
	ReleasesURL, startDelay = srv.URL, time.Millisecond

	off := New(Options{Enabled: false, CheckEvery: 5 * time.Millisecond})
	off.StartLoop(context.Background())

	svc := New(Options{Enabled: true, CheckEvery: 5 * time.Millisecond, CurrentVersion: "0.1.0"})
	ctx, cancel := context.WithCancel(context.Background())
	svc.StartLoop(ctx)
	deadline := time.Now().Add(5 * time.Second)
	for hits.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	if hits.Load() < 3 {
		t.Fatalf("checks = %d, want the first and periodic ones", hits.Load())
	}
	// A periodic check may still be in flight (state checking): after cancel it ends, as an error.
	st := svc.Status()
	for st.State == StateChecking && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
		st = svc.Status()
	}
	if st.State != StateError || st.CheckedAt == nil {
		t.Fatalf("an empty release list is an error: %+v", st)
	}
}

func TestInstallHint(t *testing.T) {
	for _, c := range []struct {
		path string
		kind AssetKind
		goos string
		want string
	}{
		{"/u/machiot_1.0.0_amd64.deb", AssetInstaller, "linux", "sudo apt install"},
		{"/u/machiot_1.0.0_x86_64.rpm", AssetInstaller, "linux", "sudo dnf install"},
		{"/u/machiot_1.0.0_linux_amd64.tar.gz", AssetArchive, "linux", "Extract machiot_1.0.0_linux_amd64.tar.gz"},
		{`C:\u\setup.exe`, AssetInstaller, "windows", "Run "},
	} {
		if got := installHint(c.path, c.kind, c.goos); !strings.Contains(got, c.want) {
			t.Errorf("installHint(%q) = %q, want it to contain %q", c.path, got, c.want)
		}
	}
}
