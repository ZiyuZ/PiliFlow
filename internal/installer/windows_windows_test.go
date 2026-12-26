//go:build windows

package installer

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
)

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
