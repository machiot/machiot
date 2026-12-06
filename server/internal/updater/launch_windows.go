//go:build windows

package updater

import (
	"fmt"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// launchInstaller starts the Windows setup executable via ShellExecuteW so UAC
// elevation is handled cleanly without ERROR_ELEVATION_REQUIRED.
func launchInstaller(path string, kind AssetKind) (launched bool, hint string, err error) {
	if kind != AssetInstaller {
		return false, fmt.Sprintf("Extract %s and replace machiotd.exe.", path), openFolder(filepath.Dir(path))
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false, "", err
	}
	if err := windows.ShellExecute(0, nil, p, nil, nil, windows.SW_SHOWNORMAL); err != nil {
		return false, "", fmt.Errorf("launch installer: %w", err)
	}
	return true, "", nil
}

func openFolder(dir string) error {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, p, nil, nil, windows.SW_SHOWNORMAL)
}
