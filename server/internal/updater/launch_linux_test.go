//go:build linux

package updater

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// On Linux nothing is launched: install needs sudo, so the user gets the command.
func TestLaunchInstallerLinux(t *testing.T) {
	for path, want := range map[string]string{
		"/u/machiot_1.0.0_amd64.deb":          "sudo apt install",
		"/u/machiot_1.0.0_x86_64.rpm":         "sudo dnf install",
		"/u/machiot_1.0.0_linux_amd64.tar.gz": "Extract machiot_1.0.0_linux_amd64.tar.gz",
	} {
		launched, hint, err := launchInstaller(path, AssetInstaller)
		if launched || err != nil || !strings.Contains(hint, want) {
			t.Errorf("launchInstaller(%q) = %v %q %v, want hint %q", path, launched, hint, err, want)
		}
	}
}

func TestInstallLinuxReturnsCommand(t *testing.T) {
	path := filepath.Join(t.TempDir(), "machiot_0.2.0_amd64.deb")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	shutdowns := 0
	svc := New(Options{Desktop: true, CurrentVersion: "0.1.0", Shutdown: func() { shutdowns++ }})
	defer svc.Close()
	svc.release = &Release{Version: "0.2.0", AssetKind: AssetInstaller}
	svc.downloaded = path

	res, err := svc.Install()
	if err != nil || res.Launched || res.Restarting || !strings.Contains(res.Command, "sudo apt install") || res.Path != path {
		t.Fatalf("Install = %+v, %v", res, err)
	}
	if shutdowns != 0 || svc.Status().State == StateInstalling {
		t.Fatal("Linux install must not shut the server down")
	}
}
