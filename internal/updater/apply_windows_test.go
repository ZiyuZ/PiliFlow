//go:build windows

package updater

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// lockFileWithoutDelete opens path without FILE_SHARE_DELETE so that renaming
// the open file fails on Windows, like an executable still mapped by another
// process.
func lockFileWithoutDelete(t *testing.T, path string) func() {
	t.Helper()
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	return func() { _ = syscall.CloseHandle(h) }
}

func TestApplyInPlaceRollbackOnRenameFailure(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "PiliFlow.exe")
	staged := target + ".new"
	if err := os.WriteFile(target, []byte("original"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staged, []byte("new executable"), 0755); err != nil {
		t.Fatal(err)
	}
	unlock := lockFileWithoutDelete(t, staged)
	defer unlock()

	if err := ApplyInPlace(target, staged); err == nil {
		t.Fatal("expected rename failure while staged file is locked")
	}
	// The original executable must be restored by rollback.
	if got, err := os.ReadFile(target); err != nil || string(got) != "original" {
		t.Fatalf("rollback did not restore original: %q err=%v", got, err)
	}
	if _, err := os.Stat(target + ".old"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".old should have been rolled back: %v", err)
	}
	if got, err := os.ReadFile(staged); err != nil || string(got) != "new executable" {
		t.Fatalf("staged file should remain: %q err=%v", got, err)
	}
}
