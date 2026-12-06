//go:build !windows

package updater

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// launchInstaller opens a macOS .pkg with Installer.app, or returns the package
// install command on Linux (where elevation via sudo is required).
func launchInstaller(path string, kind AssetKind) (launched bool, hint string, err error) {
	switch runtime.GOOS {
	case "darwin":
		if kind == AssetInstaller {
			cmd := exec.Command("open", path)
			if err := cmd.Start(); err != nil {
				return false, "", fmt.Errorf("open installer: %w", err)
			}
			go cmd.Wait() //nolint:errcheck // detached UI installer
			return true, "", nil
		}
		return false, fmt.Sprintf("Extract %s and replace machiotd.", path), nil
	case "linux":
		if strings.HasSuffix(path, ".deb") {
			return false, fmt.Sprintf("sudo apt install %q", path), nil
		}
		if strings.HasSuffix(path, ".rpm") {
			return false, fmt.Sprintf("sudo dnf install %q", path), nil
		}
		return false, fmt.Sprintf("Extract %s to update machiotd.", filepath.Base(path)), nil
	default:
		return false, fmt.Sprintf("Downloaded to %s.", path), nil
	}
}
