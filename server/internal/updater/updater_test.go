package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseAndCompareVersion(t *testing.T) {
	if _, ok := ParseVersion("dev"); ok {
		t.Fatal("dev must not parse as semver")
	}
	if _, ok := ParseVersion(""); ok {
		t.Fatal("empty must not parse")
	}
	cases := []struct {
		cur, cand string
		want      bool
	}{
		{"0.1.0", "0.2.0", true},
		{"0.2.0", "0.10.0", true},
		{"0.2.0", "0.2.0", false},
		{"0.2.1", "0.2.0", false},
		{"0.2.0-rc.1", "0.2.0", true},
		{"0.2.0-rc.1", "0.2.0-rc.2", true},
		{"dev", "0.2.0", false},
		{"0.1.0", "0.2.0-rc.1", true},
		{"0.2.0-rc.2", "0.2.0-rc.10", true},     // numeric identifiers compare as numbers
		{"0.2.0-alpha", "0.2.0-beta", true},     // alphanumeric: lexical
		{"0.2.0-rc.1", "0.2.0-rc.alpha", true},  // numeric < alphanumeric
		{"0.2.0-rc.alpha", "0.2.0-rc.1", false}, // and the reverse
		{"0.2.0-rc", "0.2.0-rc.1", true},        // more fields wins when equal so far
		{"0.2.0-rc.1", "0.2.0-rc.1", false},
		{"1.0.0", "v1.0.1+build.5", true},
		{"1.x.0", "2.0.0", false},
		{"1.0", "2.0.0", false},
	}
	for _, c := range cases {
		if got := IsNewer(c.cur, c.cand); got != c.want {
			t.Errorf("IsNewer(%q, %q) = %v, want %v", c.cur, c.cand, got, c.want)
		}
	}
}

func TestSelectAsset(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	assets := []Asset{
		{Name: "machiot-0.2.0-windows-setup.exe", URL: "https://example/win.exe"},
		{Name: "machiot_0.2.0_windows_amd64.zip", URL: "https://example/win.zip"},
		{Name: "machiot-0.2.0-macos.pkg", URL: "https://example/mac.pkg"},
		{Name: "machiot_0.2.0_amd64.deb", URL: "https://example/amd64.deb"},
		{Name: "machiot_0.2.0_amd64.rpm", URL: "https://example/amd64.rpm"},
		{Name: "machiot_0.2.0_linux_amd64.tar.gz", URL: "https://example/linux.tar.gz"},
	}

	win, kind, ok := selectAsset(assets, "0.2.0", Platform{GOOS: "windows", GOARCH: "amd64"}, now.Add(-time.Hour), now)
	if !ok || kind != AssetInstaller || win.Name != "machiot-0.2.0-windows-setup.exe" {
		t.Fatalf("windows = %+v (%v, %v)", win, kind, ok)
	}
	mac, kind, ok := selectAsset(assets, "0.2.0", Platform{GOOS: "darwin", GOARCH: "arm64"}, now.Add(-time.Hour), now)
	if !ok || kind != AssetInstaller || mac.Name != "machiot-0.2.0-macos.pkg" {
		t.Fatalf("darwin = %+v (%v, %v)", mac, kind, ok)
	}
	deb, kind, ok := selectAsset(assets, "0.2.0", Platform{GOOS: "linux", GOARCH: "amd64", Linux: "deb"}, now.Add(-time.Hour), now)
	if !ok || kind != AssetInstaller || deb.Name != "machiot_0.2.0_amd64.deb" {
		t.Fatalf("linux deb = %+v (%v, %v)", deb, kind, ok)
	}
	rpm, kind, ok := selectAsset(assets, "0.2.0", Platform{GOOS: "linux", GOARCH: "amd64", Linux: "rpm"}, now.Add(-time.Hour), now)
	if !ok || kind != AssetInstaller || rpm.Name != "machiot_0.2.0_amd64.rpm" {
		t.Fatalf("linux rpm = %+v (%v, %v)", rpm, kind, ok)
	}

	// Brand-new release with only the zip (installers.yml still running) waits on Windows.
	onlyZip := []Asset{{Name: "machiot_0.2.0_windows_amd64.zip", URL: "https://example/win.zip"}}
	if _, _, ok := selectAsset(onlyZip, "0.2.0", Platform{GOOS: "windows", GOARCH: "amd64"}, now.Add(-2*time.Minute), now); ok {
		t.Fatal("expected grace window to skip zip-only release right after creation")
	}
	if a, k, ok := selectAsset(onlyZip, "0.2.0", Platform{GOOS: "windows", GOARCH: "amd64"}, now.Add(-30*time.Minute), now); !ok || k != AssetArchive || a.Name != "machiot_0.2.0_windows_amd64.zip" {
		t.Fatalf("after grace window = %+v (%v, %v)", a, k, ok)
	}
}

func TestCheckFiltersFirmwareAndAutoDownloads(t *testing.T) {
	payload := []byte("FAKE-WINDOWS-SETUP-BINARY")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	downloads := 0
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/setup.exe":
			downloads++
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
			_, _ = w.Write(payload)
		default:
			fmt.Fprintf(w, `[
				{"tag_name":"firmware/v9.9.9","assets":[{"name":"machiot-9.9.9-windows-setup.exe","browser_download_url":"%s/setup.exe"}]},
				{"tag_name":"v0.3.0-rc1","prerelease":true,"assets":[{"name":"machiot-0.3.0-rc1-windows-setup.exe","browser_download_url":"%s/setup.exe"}]},
				{"tag_name":"v0.2.0","html_url":"https://github.com/machiot/machiot/releases/tag/v0.2.0","body":"Bug fixes","published_at":"2026-12-01T00:00:00Z","assets":[{"name":"machiot-0.2.0-windows-setup.exe","browser_download_url":"%s/setup.exe","size":%d,"digest":"sha256:%s"}]}
			]`, srv.URL, srv.URL, srv.URL, len(payload), hexSum)
		}
	}))
	defer srv.Close()

	defer func(u string) { ReleasesURL = u }(ReleasesURL)
	ReleasesURL = srv.URL

	dir := t.TempDir()
	svc := New(Options{
		Enabled:        true,
		Desktop:        true,
		AutoDownload:   true,
		Dir:            dir,
		CurrentVersion: "0.1.0",
		Platform:       Platform{GOOS: "windows", GOARCH: "amd64"},
	})
	defer svc.Close()

	st, err := svc.Check(context.Background())
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if st.LatestVersion != "0.2.0" {
		t.Fatalf("LatestVersion = %q, want 0.2.0", st.LatestVersion)
	}

	// Wait for the background auto-download to finish.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st = svc.Status()
		if st.State == StateDownloaded {
			break
		}
		if st.State == StateError {
			t.Fatalf("download failed: %s", st.Error)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if st.State != StateDownloaded {
		t.Fatalf("state = %s, want downloaded", st.State)
	}
	wantPath := filepath.Join(dir, "machiot-0.2.0-windows-setup.exe")
	if st.DownloadedPath != wantPath {
		t.Fatalf("DownloadedPath = %q, want %q", st.DownloadedPath, wantPath)
	}
	if !st.CanInstall {
		t.Fatal("expected CanInstall=true on Windows desktop mode")
	}
	gotBytes, err := os.ReadFile(wantPath)
	if err != nil || string(gotBytes) != string(payload) {
		t.Fatalf("downloaded file mismatch: %v", err)
	}

	// Re-checking uses the cached file without re-downloading.
	st, err = svc.Check(context.Background())
	if err != nil || st.State != StateDownloaded || downloads != 1 {
		t.Fatalf("recheck: state=%s downloads=%d err=%v", st.State, downloads, err)
	}
}

func TestCheckAskModeAndChecksumFailure(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bad.exe":
			_, _ = w.Write([]byte("CORRUPTED"))
		case "/checksums.txt":
			fmt.Fprintf(w, "%s  machiot-0.2.0-windows-setup.exe\n", "0000000000000000000000000000000000000000000000000000000000000000")
		default:
			fmt.Fprintf(w, `[{"tag_name":"v0.2.0","published_at":"2026-12-01T00:00:00Z","assets":[
				{"name":"machiot-0.2.0-windows-setup.exe","browser_download_url":"%s/bad.exe"},
				{"name":"checksums.txt","browser_download_url":"%s/checksums.txt"}
			]}]`, srv.URL, srv.URL)
		}
	}))
	defer srv.Close()

	defer func(u string) { ReleasesURL = u }(ReleasesURL)
	ReleasesURL = srv.URL

	dir := t.TempDir()
	svc := New(Options{
		Enabled:        true,
		Desktop:        true,
		AutoDownload:   false,
		Dir:            dir,
		CurrentVersion: "0.1.0",
		Platform:       Platform{GOOS: "windows", GOARCH: "amd64"},
	})
	defer svc.Close()

	st, err := svc.Check(context.Background())
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if st.State != StateAvailable {
		t.Fatalf("state = %s, want available (ask before downloading)", st.State)
	}

	// Explicit Download verifies checksums.txt and rejects corrupted bytes.
	st, err = svc.Download(context.Background())
	if err == nil {
		t.Fatal("expected checksum mismatch error")
	}
	if st.State != StateError {
		t.Fatalf("state = %s, want error", st.State)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "machiot-0.2.0-windows-setup.exe")); !os.IsNotExist(statErr) {
		t.Fatal("corrupted file must not remain at destination")
	}

	// Preference persistence survives Service restart.
	if _, err := svc.SetAutoDownload(true); err != nil {
		t.Fatalf("SetAutoDownload: %v", err)
	}
	svc2 := New(Options{Dir: dir, AutoDownload: false})
	defer svc2.Close()
	if !svc2.Status().AutoDownload {
		t.Fatal("expected AutoDownload=true loaded from prefs.json")
	}
}
