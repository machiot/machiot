package cli

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/machiot/machiot/server/internal/updater"
)

// fakeReleases serves one v0.2.0 release with a verified asset for every platform.
func fakeReleases(t *testing.T) {
	t.Helper()
	payload := []byte("RELEASE")
	sum := fmt.Sprintf("sha256:%x", sha256.Sum256(payload))
	a := runtime.GOARCH
	names := []string{
		"machiot-0.2.0-windows-setup.exe", "machiot-0.2.0-macos.pkg",
		"machiot_0.2.0_" + a + ".deb", "machiot_0.2.0_" + a + ".rpm",
		"machiot_0.2.0_x86_64.rpm", "machiot_0.2.0_aarch64.rpm",
		"machiot_0.2.0_windows_" + a + ".zip", "machiot_0.2.0_darwin_" + a + ".tar.gz",
		"machiot_0.2.0_linux_" + a + ".tar.gz",
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/asset" {
			_, _ = w.Write(payload)
			return
		}
		assets := make([]string, len(names))
		for i, n := range names {
			assets[i] = fmt.Sprintf(`{"name":%q,"browser_download_url":"%s/asset","size":%d,"digest":%q}`, n, srv.URL, len(payload), sum)
		}
		fmt.Fprintf(w, `[{"tag_name":"v0.2.0","html_url":"https://example/r","assets":[%s]}]`, strings.Join(assets, ","))
	}))
	t.Cleanup(srv.Close)
	old := updater.ReleasesURL
	updater.ReleasesURL = srv.URL
	t.Cleanup(func() { updater.ReleasesURL = old })
}

func TestUpdateCheckAndDownload(t *testing.T) {
	fakeReleases(t)
	old := Version
	Version = "0.1.0"
	t.Cleanup(func() { Version = old })
	dir := t.TempDir()

	out, err := run(t, "update", "check", "--dir", dir)
	if err != nil || !strings.Contains(out, "Latest release:  0.2.0") || !strings.Contains(out, "newer version is available") {
		t.Fatalf("check: %v\n%s", err, out)
	}

	out, err = run(t, "update", "download", "--dir", dir)
	if err != nil || !strings.Contains(out, "Downloaded to "+dir) {
		t.Fatalf("download: %v\n%s", err, out)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "machiot*"))
	if len(files) != 1 {
		t.Fatalf("files in %s: %v", dir, files)
	}
	if b, _ := os.ReadFile(files[0]); string(b) != "RELEASE" {
		t.Fatalf("downloaded bytes = %q", b)
	}

	// Now cached: check reports it ready.
	out, err = run(t, "update", "check", "--dir", dir)
	if err != nil || !strings.Contains(out, "Update ready at") {
		t.Fatalf("recheck: %v\n%s", err, out)
	}
}

// --data-dir puts downloads under <data dir>/updates; declining the prompt launches nothing.
func TestUpdateInstallDeclined(t *testing.T) {
	fakeReleases(t)
	old := Version
	Version = "0.1.0"
	t.Cleanup(func() { Version = old })
	dataDir := t.TempDir()

	root := NewRoot()
	var out strings.Builder
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetIn(strings.NewReader("n\n"))
	root.SetArgs([]string{"--data-dir", dataDir, "update", "install"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Download and install? [y/N]") || strings.Contains(out.String(), "Downloading") {
		t.Fatalf("install prompt:\n%s", out.String())
	}
	if got := resolveUpdateDir(root, ""); got != filepath.Join(dataDir, "updates") {
		t.Fatalf("resolveUpdateDir = %q", got)
	}
	if got := resolveUpdateDir(NewRoot(), ""); !strings.HasSuffix(got, filepath.Join("machiot", "updates")) {
		t.Fatalf("default resolveUpdateDir = %q", got)
	}
}

func TestUpdateUpToDate(t *testing.T) {
	fakeReleases(t)
	old := Version
	Version = "0.2.0"
	t.Cleanup(func() { Version = old })
	dir := t.TempDir()

	for _, sub := range []string{"check", "download", "install"} {
		out, err := run(t, "update", sub, "--dir", dir)
		if err != nil || !(strings.Contains(out, "up to date") || strings.Contains(out, "Already up to date")) {
			t.Fatalf("%s: %v\n%s", sub, err, out)
		}
	}
}
