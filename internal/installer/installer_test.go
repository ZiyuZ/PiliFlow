package installer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func writeTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", path, err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("WriteFile(%s): %v", path, err)
	}
}

func TestInstallFiles(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "setup.exe")
	payload := bytes.Repeat([]byte("MZ"), 100000)
	writeTestFile(t, src, payload)
	opts := InstallOptions{ExePath: src, InstallDir: filepath.Join(dir, "installed"), LicenseText: "MIT"}
	dest := filepath.Join(opts.InstallDir, "PiliFlow.exe")
	var last Progress
	n, err := installFiles(t.Context(), opts, func(p Progress) { last = p })
	if err != nil || n != int64(len(payload)) || last.Stage != StageCopy || last.Done != n || last.Total != n {
		t.Fatal(n, last, err)
	}
	for name, want := range map[string][]byte{"PiliFlow.exe": payload, "LICENSE": []byte("MIT")} {
		got, err := os.ReadFile(filepath.Join(opts.InstallDir, name))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatal(name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(opts.InstallDir, "uninstall.exe")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	opts.ExePath = dest
	if _, err := installFiles(t.Context(), opts, func(p Progress) {
		if p.Stage == StageCopy {
			t.Fatal("copied self")
		}
	}); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(opts.InstallDir, mpvDLLName), make([]byte, 1024))
	if estimateInstallKB(n, opts) != 197 {
		t.Fatal("wrong estimated size")
	}
	opts.SkipLibMPV = true
	if estimateInstallKB(n, opts) != 196+30*1024 {
		t.Fatal("wrong offline size")
	}
	opts.ExePath = dir
	if _, err := installFiles(t.Context(), opts, nil); err == nil {
		t.Fatal("accepted directory")
	}
}
func TestCancelledCopyPreservesTarget(t *testing.T) {
	dir := t.TempDir()
	opts := InstallOptions{ExePath: filepath.Join(dir, "setup.exe"), InstallDir: dir}
	writeTestFile(t, opts.ExePath, make([]byte, 1<<20))
	dest := filepath.Join(dir, "PiliFlow.exe")
	writeTestFile(t, dest, []byte("old"))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, err := installFiles(ctx, opts, func(p Progress) {
		if p.Stage == StageCopy {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(dest); err != nil || string(data) != "old" {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 2 {
		t.Fatal(entries, err)
	}
}
func TestUninstallSkipsRunningFile(t *testing.T) {
	dir := t.TempDir()
	self := filepath.Join(dir, "PiliFlow.exe")
	for _, name := range installedFileNames {
		writeTestFile(t, filepath.Join(dir, name), []byte("installed"))
	}
	if err := removeInstalledFiles(t.Context(), UninstallOptions{InstallDir: dir, SelfExePath: self}, nil); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "PiliFlow.exe" {
		t.Fatal(entries, err)
	}
}

func TestDownloadLibMPVReplacement(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, mpvDLLName)
	writeTestFile(t, dest, []byte("old"))
	archive := buildMPVZip(t, []byte("MZnew"), []byte("license"))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(archive) }))
	defer server.Close()
	src := MPVSource{ArchiveURL: server.URL, HTTP: server.Client(), ExpectedSHA256: fmt.Sprintf("%064d", 0)}
	if _, err := PrepareLibMPV(t.Context(), dir, "", src, nil); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(dest); err != nil || string(data) != "old" {
		t.Fatal(string(data), err)
	}
	src.ExpectedSHA256 = fmt.Sprintf("%x", sha256.Sum256(archive))
	if _, err := PrepareLibMPV(t.Context(), dir, "", src, nil); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(dest); err != nil || string(data) != "MZnew" {
		t.Fatal(string(data), err)
	}
}
