package installer

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestMPVRequiresChecksumAndLimitsOutput(t *testing.T) {
	if err := verifyMPVChecksum(t.Context(), nil, MPVSource{}, ""); err == nil {
		t.Fatal("missing checksum accepted")
	}
	f := &zip.File{FileHeader: zip.FileHeader{UncompressedSize64: 257 << 20}}
	if err := extractZipEntryAtomic(f, filepath.Join(t.TempDir(), "mpv.dll"), 0755); err == nil {
		t.Fatal("oversized DLL accepted")
	}
}

func TestParseWindowsProxy(t *testing.T) {
	const proxy = "http=localhost:8080;https=localhost:8443"
	for _, tc := range []struct{ host, want string }{
		{"github.com", "http://localhost:8443"},
		{"printer.local", ""},
		{"intranet", ""},
	} {
		got, err := parseWindowsProxy(&url.URL{Scheme: "https", Host: tc.host}, proxy, "*.local;<local>")
		if err != nil {
			t.Fatal(err)
		}
		if got == nil && tc.want != "" || got != nil && got.String() != tc.want {
			t.Fatalf("%s: got %v, want %q", tc.host, got, tc.want)
		}
	}
}

func buildMPVZip(t *testing.T, dll, license []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name string, data []byte) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	add("libmpv-slim/libmpv-2.dll", dll)
	add("libmpv-slim/libmpv.LICENSE", license)
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func TestEnsureLibMPVDownloadVerifyExtract(t *testing.T) {
	dll := append([]byte("MZ"), []byte("dummy libmpv dll payload")...)
	license := []byte("LGPL-2.1-or-later\n")
	archive := buildMPVZip(t, dll, license)
	sum := sha256.Sum256(archive)
	sumHex := hex.EncodeToString(sum[:])

	var archiveHits, checksumHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/libmpv-slim-lgpl-windows-amd64.zip":
			archiveHits.Add(1)
			_, _ = w.Write(archive)
		case "/SHA256SUMS":
			checksumHits.Add(1)
			_, _ = fmt.Fprintf(w, "%s  libmpv-slim-lgpl-windows-amd64.zip\n", sumHex)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	destDir := filepath.Join(t.TempDir(), "install")
	src := MPVSource{
		ArchiveURL:  srv.URL + "/libmpv-slim-lgpl-windows-amd64.zip",
		ChecksumURL: srv.URL + "/SHA256SUMS",
		HTTP:        srv.Client(),
	}

	var progressCalls int
	var lastDone, lastTotal int64
	err := EnsureLibMPV(context.Background(), destDir, src, func(done, total int64) {
		progressCalls++
		lastDone = done
		lastTotal = total
	})
	if err != nil {
		t.Fatalf("EnsureLibMPV: %v", err)
	}
	if archiveHits.Load() != 1 || checksumHits.Load() != 1 {
		t.Fatalf("hits: archive=%d checksum=%d, want 1/1", archiveHits.Load(), checksumHits.Load())
	}
	if progressCalls == 0 {
		t.Fatal("expected progress callbacks")
	}
	if lastDone != int64(len(archive)) {
		t.Fatalf("final progress done = %d, want %d", lastDone, len(archive))
	}
	if lastTotal != int64(len(archive)) {
		t.Fatalf("final progress total = %d, want %d", lastTotal, len(archive))
	}
	if !HasLibMPV(destDir) {
		t.Fatal("HasLibMPV = false after successful install")
	}
	gotDLL, err := os.ReadFile(filepath.Join(destDir, "libmpv-2.dll"))
	if err != nil {
		t.Fatalf("read installed dll: %v", err)
	}
	if !bytes.Equal(gotDLL, dll) {
		t.Fatalf("installed dll mismatch")
	}
	gotLicense, err := os.ReadFile(filepath.Join(destDir, "libmpv.license"))
	if err != nil {
		// On case-insensitive filesystems (Windows) the other casing matches.
		gotLicense, err = os.ReadFile(filepath.Join(destDir, "libmpv.LICENSE"))
	}
	if err == nil && !bytes.Equal(gotLicense, license) {
		t.Fatalf("installed license mismatch")
	}
	entries, err := os.ReadDir(destDir)
	if err != nil {
		t.Fatalf("read dest dir: %v", err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("leftover temp file: %s", e.Name())
		}
	}

	// Second call must short-circuit without touching the network.
	archiveHits.Store(0)
	checksumHits.Store(0)
	if err := EnsureLibMPV(context.Background(), destDir, src, nil); err != nil {
		t.Fatalf("second EnsureLibMPV: %v", err)
	}
	if archiveHits.Load() != 0 || checksumHits.Load() != 0 {
		t.Fatalf("second call hit network: archive=%d checksum=%d", archiveHits.Load(), checksumHits.Load())
	}
}

func TestEnsureLibMPVChecksumMismatchLeavesNoDLL(t *testing.T) {
	goodArchive := buildMPVZip(t, []byte("MZ-good"), []byte("license"))
	sum := sha256.Sum256(goodArchive)
	sumHex := hex.EncodeToString(sum[:])
	tampered := buildMPVZip(t, []byte("MZ-tampered"), []byte("license"))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mpv.zip":
			_, _ = w.Write(tampered)
		case "/SHA256SUMS":
			_, _ = fmt.Fprintf(w, "%s  mpv.zip\n", sumHex)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	destDir := filepath.Join(t.TempDir(), "install")
	err := EnsureLibMPV(context.Background(), destDir, MPVSource{
		ArchiveURL:  srv.URL + "/mpv.zip",
		ChecksumURL: srv.URL + "/SHA256SUMS",
		HTTP:        srv.Client(),
	}, nil)
	if !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("EnsureLibMPV error = %v, want ErrChecksumMismatch", err)
	}
	if HasLibMPV(destDir) {
		t.Fatal("tampered archive left libmpv-2.dll behind")
	}
	entries, readErr := os.ReadDir(destDir)
	if readErr == nil {
		for _, e := range entries {
			if strings.HasSuffix(strings.ToLower(e.Name()), ".dll") {
				t.Fatalf("unexpected DLL after checksum failure: %s", e.Name())
			}
		}
	}
}

func TestInstallLocalLibMPV(t *testing.T) {
	work := t.TempDir()
	good := filepath.Join(work, "picked", "libmpv-2.dll")
	goodData := append([]byte("MZ"), bytes.Repeat([]byte{0x90}, 64)...)
	writeTestFile(t, good, goodData)

	destDir := filepath.Join(work, "install")
	if err := InstallLocalLibMPV(good, destDir); err != nil {
		t.Fatalf("InstallLocalLibMPV(valid): %v", err)
	}
	if !HasLibMPV(destDir) {
		t.Fatal("HasLibMPV = false after local install")
	}
	got, err := os.ReadFile(filepath.Join(destDir, "libmpv-2.dll"))
	if err != nil {
		t.Fatalf("read installed dll: %v", err)
	}
	if !bytes.Equal(got, goodData) {
		t.Fatal("installed local dll content mismatch")
	}

	garbage := filepath.Join(work, "picked", "not-a-dll.bin")
	writeTestFile(t, garbage, []byte("this is not a PE file"))
	badDest := filepath.Join(work, "install-bad")
	err = InstallLocalLibMPV(garbage, badDest)
	if err == nil {
		t.Fatal("InstallLocalLibMPV(garbage) succeeded, want error")
	}
	if HasLibMPV(badDest) {
		t.Fatal("garbage file was installed as libmpv-2.dll")
	}
}
