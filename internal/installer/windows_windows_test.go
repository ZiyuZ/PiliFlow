//go:build windows

package installer

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
)

func TestCreateAndRemoveShortcut(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "PiliFlow.exe")
	if err := os.WriteFile(target, []byte("MZ dummy target"), 0o755); err != nil {
		t.Fatalf("write dummy target: %v", err)
	}
	lnkPath := filepath.Join(dir, "Programs", "PiliFlow.lnk")
	if err := CreateShortcut(lnkPath, target, dir, "PiliFlow", target); err != nil {
		t.Fatalf("CreateShortcut: %v", err)
	}
	data, err := os.ReadFile(lnkPath)
	if err != nil {
		t.Fatalf("read .lnk: %v", err)
	}
	if len(data) < 4 {
		t.Fatalf(".lnk is too small: %d bytes", len(data))
	}
	wantMagic := []byte{0x4C, 0x00, 0x00, 0x00}
	if !bytes.Equal(data[:4], wantMagic) {
		t.Fatalf(".lnk header = % x, want % x", data[:4], wantMagic)
	}
	if err := RemoveShortcut(lnkPath); err != nil {
		t.Fatalf("RemoveShortcut: %v", err)
	}
	if _, err := os.Stat(lnkPath); !os.IsNotExist(err) {
		t.Fatalf("shortcut still exists after RemoveShortcut (stat err: %v)", err)
	}
	// Removing a missing shortcut is a no-op.
	if err := RemoveShortcut(lnkPath); err != nil {
		t.Fatalf("RemoveShortcut missing file: %v", err)
	}
}

func TestDefaultPaths(t *testing.T) {
	installDir := DefaultInstallDir()
	if installDir == "" || !strings.HasSuffix(installDir, "PiliFlow") {
		t.Fatalf("DefaultInstallDir() = %q, want a path ending in PiliFlow", installDir)
	}
	if p := StartMenuShortcutPath(); p == "" || !strings.HasSuffix(p, "PiliFlow.lnk") {
		t.Fatalf("StartMenuShortcutPath() = %q, want a path ending in PiliFlow.lnk", p)
	}
	if p := DesktopShortcutPath(); p == "" || !strings.HasSuffix(p, "PiliFlow.lnk") {
		t.Fatalf("DesktopShortcutPath() = %q, want a path ending in PiliFlow.lnk", p)
	}
}

func TestUninstallCommands(t *testing.T) {
	dir := t.TempDir()
	keyPath := `Software\PiliFlowTest-` + filepath.Base(filepath.Dir(dir))
	if err := registerUninstallAt(InstallMeta{Dir: dir}, keyPath); err != nil {
		t.Fatal(err)
	}
	defer registry.DeleteKey(registry.CURRENT_USER, keyPath)
	k, err := registry.OpenKey(registry.CURRENT_USER, keyPath, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	app := filepath.Join(dir, "PiliFlow.exe")
	for name, want := range map[string]string{"UninstallString": `"` + app + `" --uninstall`, "QuietUninstallString": `"` + app + `" --uninstall --quiet`, "DisplayIcon": app + ",0"} {
		got, _, err := k.GetStringValue(name)
		if err != nil || got != want {
			t.Fatal(name, got, err)
		}
	}
}

func TestScheduleSelfDelete(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "含空格 & %TEMP%")
	self := filepath.Join(dir, "PiliFlow.exe")
	writeTestFile(t, self, []byte("dummy"))
	if err := ScheduleSelfDelete(self, dir); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("self-delete did not remove the file and directory")
}
