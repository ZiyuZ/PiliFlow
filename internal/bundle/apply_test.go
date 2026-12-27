package bundle

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestApplyInPlace(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "PiliFlow.exe")
	staged := target + ".new"
	if err := os.WriteFile(target, []byte("old executable"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staged, []byte("new executable"), 0755); err != nil {
		t.Fatal(err)
	}
	// Stale backup from an earlier update must be replaced.
	if err := os.WriteFile(target+".old", []byte("stale"), 0644); err != nil {
		t.Fatal(err)
	}

	if err := ApplyInPlace(target, staged); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "new executable" {
		t.Fatalf("target = %q err=%v", got, err)
	}
	if got, err := os.ReadFile(target + ".old"); err != nil || string(got) != "old executable" {
		t.Fatalf("old = %q err=%v", got, err)
	}
	if _, err := os.Stat(staged); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staged still exists: %v", err)
	}
}

func TestApplyInPlaceMissingStagedLeavesOriginal(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "PiliFlow.exe")
	if err := os.WriteFile(target, []byte("original"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := ApplyInPlace(target, target+".new"); err == nil {
		t.Fatal("expected error for missing staged file")
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "original" {
		t.Fatalf("original not preserved: %q err=%v", got, err)
	}
	if _, err := os.Stat(target + ".old"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".old should not exist: %v", err)
	}

	// Empty staged file is rejected too.
	empty := target + ".new"
	if err := os.WriteFile(empty, nil, 0755); err != nil {
		t.Fatal(err)
	}
	if err := ApplyInPlace(target, empty); err == nil {
		t.Fatal("expected error for empty staged file")
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "original" {
		t.Fatalf("original changed after empty staged: %q err=%v", got, err)
	}
}
