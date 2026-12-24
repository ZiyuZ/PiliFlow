//go:build !windows

package installer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

func unsupported(op string) error {
	return fmt.Errorf("installer: %s is not supported on %s", op, runtime.GOOS)
}

// DefaultInstallDir returns a per-user directory for non-Windows builds.
func DefaultInstallDir() string {
	if dir, err := os.UserCacheDir(); err == nil && dir != "" {
		return filepath.Join(dir, "PiliFlow")
	}
	return filepath.Join(os.TempDir(), "PiliFlow")
}

// StartMenuShortcutPath returns a placeholder shortcut path on non-Windows.
func StartMenuShortcutPath() string {
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		return filepath.Join(dir, "PiliFlow", "Start Menu", "Programs", "PiliFlow.lnk")
	}
	return ""
}

// DesktopShortcutPath returns a placeholder shortcut path on non-Windows.
func DesktopShortcutPath() string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, "Desktop", "PiliFlow.lnk")
	}
	return ""
}

// CreateShortcut is only implemented on Windows.
func CreateShortcut(lnkPath, targetPath, workingDir, description, iconPath string) error {
	return unsupported("creating Windows shortcuts")
}

// RemoveShortcut removes a shortcut file, ignoring a missing file.
func RemoveShortcut(lnkPath string) error {
	if lnkPath == "" {
		return nil
	}
	if err := os.Remove(lnkPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("installer: remove shortcut %s: %w", lnkPath, err)
	}
	return nil
}

// RegisterUninstall is only implemented on Windows.
func RegisterUninstall(meta InstallMeta) error {
	return unsupported("Windows uninstall registration")
}

// UnregisterUninstall is a no-op on non-Windows.
func UnregisterUninstall() error {
	return nil
}

// ReadInstalledInfo always reports "not installed" on non-Windows.
func ReadInstalledInfo() (InstallMeta, bool) {
	return InstallMeta{}, false
}

// LaunchDetached is only implemented on Windows.
func LaunchDetached(exePath string) error {
	return unsupported("detached process launch")
}

// ScheduleSelfDelete is only implemented on Windows.
func ScheduleSelfDelete(selfExePath, installDir string) error {
	return unsupported("uninstaller self-delete")
}
