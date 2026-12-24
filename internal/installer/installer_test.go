package installer

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/andybalholm/brotli"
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

func makeTestStub(t *testing.T) []byte {
	t.Helper()
	stub := make([]byte, 8192)
	stub[0] = 'M'
	stub[1] = 'Z'
	for i := 2; i < len(stub); i++ {
		stub[i] = byte((i*31 + 7) % 251)
	}
	return stub
}

func TestPackReadExtractCopyRoundTrip(t *testing.T) {
	work := t.TempDir()
	stub := makeTestStub(t)
	stubPath := filepath.Join(work, "stub", "PiliFlow.exe")
	writeTestFile(t, stubPath, stub)

	srcDir := filepath.Join(work, "src")
	included := map[string][]byte{
		"PiliFlow.exe":                           []byte("fake application binary\x00\x01\x02"),
		"libmpv-2.dll":                           []byte("fake libmpv dll payload"),
		"LICENSE":                                []byte("MIT License\n"),
		"libmpv.LICENSE":                         []byte("LGPL-2.1-or-later\n"),
		"assets/nested/data.txt":                 []byte("nested file content"),
		"assets/nested/deep/more.bin":            bytes.Repeat([]byte{0x00, 0xFF, 0x10}, 100),
		"empty.txt":                              {},
		"PiliFlow-0.1.0-setup-windows-amd64.exe": []byte("must be skipped: setup exe"),
		"uninstall.exe":                          []byte("must be skipped: uninstaller"),
		"PiliFlow.exe.old":                       []byte("must be skipped: old"),
		"PiliFlow.exe.new":                       []byte("must be skipped: new"),
		".hidden":                                []byte("must be skipped: hidden"),
		"temp.tmp":                               []byte("must be skipped: temp"),
		"~lock":                                  []byte("must be skipped: tilde temp"),
	}
	for name, data := range included {
		writeTestFile(t, filepath.Join(srcDir, filepath.FromSlash(name)), data)
	}

	outPath := filepath.Join(work, "dist", "PiliFlow-0.1.0-setup-windows-amd64.exe")
	trailer, err := PackSFX(stubPath, srcDir, outPath, 0)
	if err != nil {
		t.Fatalf("PackSFX: %v", err)
	}

	if trailer.Magic != trailerMagicBytes() {
		t.Fatalf("trailer magic = %q, want %q", trailer.Magic, trailerMagicBytes())
	}
	if trailer.FormatVersion != formatVersion {
		t.Fatalf("trailer format version = %d, want %d", trailer.FormatVersion, formatVersion)
	}
	if trailer.PayloadOffset != int64(len(stub)) {
		t.Fatalf("trailer payload offset = %d, want %d", trailer.PayloadOffset, len(stub))
	}
	if trailer.PayloadSize <= 0 {
		t.Fatalf("trailer payload size = %d, want > 0", trailer.PayloadSize)
	}
	var wantUncompressed int64
	for name, data := range included {
		if strings.Contains(name, "-setup") || name == "uninstall.exe" || strings.HasSuffix(name, ".old") ||
			strings.HasSuffix(name, ".new") || strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".tmp") || strings.HasPrefix(name, "~") {
			continue
		}
		wantUncompressed += int64(len(data))
	}
	if trailer.UncompressedSize != wantUncompressed {
		t.Fatalf("trailer uncompressed size = %d, want %d", trailer.UncompressedSize, wantUncompressed)
	}
	if trailer.PayloadSHA256 == ([32]byte{}) {
		t.Fatal("trailer payload SHA-256 is all zeroes")
	}
	outInfo, err := os.Stat(outPath)
	if err != nil {
		t.Fatalf("stat output: %v", err)
	}
	wantOutSize := int64(len(stub)) + trailer.PayloadSize + trailerSize
	if outInfo.Size() != wantOutSize {
		t.Fatalf("output size = %d, want %d", outInfo.Size(), wantOutSize)
	}

	gotTrailer, err := ReadTrailer(outPath)
	if err != nil {
		t.Fatalf("ReadTrailer: %v", err)
	}
	if gotTrailer != trailer {
		t.Fatalf("ReadTrailer = %+v, want %+v", gotTrailer, trailer)
	}

	// Extracting must reproduce exactly the included files and never the skipped ones.
	destDir := filepath.Join(work, "installed")
	var progressCalls int
	var lastDone int64
	var sawTotal int64
	err = ExtractPayload(context.Background(), outPath, trailer, destDir, func(done, total int64, currentFile string) {
		progressCalls++
		if done < lastDone {
			t.Errorf("progress went backwards: %d < %d", done, lastDone)
		}
		lastDone = done
		sawTotal = total
	})
	if err != nil {
		t.Fatalf("ExtractPayload: %v", err)
	}
	if progressCalls == 0 {
		t.Fatal("expected progress callbacks")
	}
	if sawTotal != trailer.UncompressedSize {
		t.Fatalf("progress total = %d, want %d", sawTotal, trailer.UncompressedSize)
	}
	if lastDone != trailer.UncompressedSize {
		t.Fatalf("final progress done = %d, want %d", lastDone, trailer.UncompressedSize)
	}
	for name, data := range included {
		skip := strings.Contains(name, "-setup") || name == "uninstall.exe" || strings.HasSuffix(name, ".old") ||
			strings.HasSuffix(name, ".new") || strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".tmp") || strings.HasPrefix(name, "~")
		target := filepath.Join(destDir, filepath.FromSlash(name))
		got, err := os.ReadFile(target)
		if skip {
			if err == nil {
				t.Errorf("skipped file %q was extracted with %d bytes", name, len(got))
			} else if !errors.Is(err, os.ErrNotExist) {
				t.Errorf("stat skipped file %q: %v", name, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("read extracted %q: %v", name, err)
			continue
		}
		if !bytes.Equal(got, data) {
			t.Errorf("extracted %q = %q, want %q", name, got, data)
		}
	}

	// CopyStub must produce the exact original stub bytes without a trailer.
	uninstallPath := filepath.Join(work, "uninstalled", "uninstall.exe")
	if err := CopyStub(outPath, trailer.PayloadOffset, uninstallPath); err != nil {
		t.Fatalf("CopyStub: %v", err)
	}
	copied, err := os.ReadFile(uninstallPath)
	if err != nil {
		t.Fatalf("read copied stub: %v", err)
	}
	if !bytes.Equal(copied, stub) {
		t.Fatalf("CopyStub produced %d bytes, want original stub %d bytes", len(copied), len(stub))
	}
	if _, err := ReadTrailer(uninstallPath); !errors.Is(err, ErrNoPayload) {
		t.Fatalf("ReadTrailer(uninstall stub) error = %v, want ErrNoPayload", err)
	}
}

func TestReadTrailerNoPayload(t *testing.T) {
	work := t.TempDir()

	stub := makeTestStub(t)
	stubPath := filepath.Join(work, "stub.exe")
	writeTestFile(t, stubPath, stub)
	if _, err := ReadTrailer(stubPath); !errors.Is(err, ErrNoPayload) {
		t.Fatalf("ReadTrailer(stub without payload) error = %v, want ErrNoPayload", err)
	}

	tinyPath := filepath.Join(work, "tiny.exe")
	writeTestFile(t, tinyPath, []byte("MZ"))
	if _, err := ReadTrailer(tinyPath); !errors.Is(err, ErrNoPayload) {
		t.Fatalf("ReadTrailer(tiny file) error = %v, want ErrNoPayload", err)
	}

	badMagicPath := filepath.Join(work, "badmagic.exe")
	bad := make([]byte, 200)
	copy(bad, makeTestStub(t)[:200])
	writeTestFile(t, badMagicPath, bad)
	if _, err := ReadTrailer(badMagicPath); !errors.Is(err, ErrNoPayload) {
		t.Fatalf("ReadTrailer(bad magic) error = %v, want ErrNoPayload", err)
	}
}

func TestExtractPayloadChecksumMismatch(t *testing.T) {
	work := t.TempDir()
	stubPath := filepath.Join(work, "stub.exe")
	writeTestFile(t, stubPath, makeTestStub(t))
	srcDir := filepath.Join(work, "src")
	writeTestFile(t, filepath.Join(srcDir, "PiliFlow.exe"), []byte("app payload content"))
	writeTestFile(t, filepath.Join(srcDir, "LICENSE"), []byte("license text"))

	outPath := filepath.Join(work, "setup.exe")
	trailer, err := PackSFX(stubPath, srcDir, outPath, 1)
	if err != nil {
		t.Fatalf("PackSFX: %v", err)
	}

	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read setup: %v", err)
	}
	corruptOffset := trailer.PayloadOffset + trailer.PayloadSize/2
	data[corruptOffset] ^= 0xFF
	corruptPath := filepath.Join(work, "corrupt-setup.exe")
	writeTestFile(t, corruptPath, data)

	// The trailer itself is still structurally valid.
	if _, err := ReadTrailer(corruptPath); err != nil {
		t.Fatalf("ReadTrailer(corrupt payload): %v", err)
	}
	destDir := filepath.Join(work, "dest")
	err = ExtractPayload(context.Background(), corruptPath, trailer, destDir, nil)
	if !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("ExtractPayload(corrupt) error = %v, want ErrChecksumMismatch", err)
	}
	entries, readErr := os.ReadDir(destDir)
	if readErr == nil && len(entries) != 0 {
		t.Fatalf("corrupt payload extracted %d files before checksum failure", len(entries))
	}
}

func buildSFXFromEntries(t *testing.T, stub []byte, entries map[string][]byte) (string, Trailer) {
	t.Helper()
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)

	var compressed bytes.Buffer
	cw := brotli.NewWriterLevel(&compressed, 1)
	tw := tar.NewWriter(cw)
	var uncompressed int64
	for _, name := range names {
		data := entries[name]
		hdr := &tar.Header{
			Name:     name,
			Mode:     0o644,
			Size:     int64(len(data)),
			Typeflag: tar.TypeReg,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("write tar header %q: %v", name, err)
		}
		if len(data) > 0 {
			if _, err := tw.Write(data); err != nil {
				t.Fatalf("write tar data %q: %v", name, err)
			}
		}
		uncompressed += int64(len(data))
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar: %v", err)
	}
	if err := cw.Close(); err != nil {
		t.Fatalf("close brotli: %v", err)
	}
	payload := compressed.Bytes()
	digest := sha256.Sum256(payload)

	trailer := Trailer{
		Magic:            trailerMagicBytes(),
		FormatVersion:    formatVersion,
		PayloadOffset:    int64(len(stub)),
		PayloadSize:      int64(len(payload)),
		UncompressedSize: uncompressed,
		PayloadSHA256:    digest,
	}
	var out bytes.Buffer
	out.Write(stub)
	out.Write(payload)
	out.Write(trailer.encode())

	exePath := filepath.Join(t.TempDir(), "malicious-setup.exe")
	if err := os.WriteFile(exePath, out.Bytes(), 0o644); err != nil {
		t.Fatalf("write malicious setup: %v", err)
	}
	return exePath, trailer
}

func TestExtractPayloadRejectsPathTraversal(t *testing.T) {
	cases := []struct {
		name     string
		entry    string
		wantPart string
	}{
		{name: "dotdot", entry: "../evil.txt", wantPart: "path traversal"},
		{name: "nested dotdot", entry: "sub/../../evil.txt", wantPart: "path traversal"},
		{name: "windows backslash dotdot", entry: `..\evil.txt`, wantPart: "path traversal"},
		{name: "absolute unix", entry: "/tmp/evil.txt", wantPart: "absolute"},
		{name: "absolute windows", entry: `C:\Windows\evil.txt`, wantPart: "absolute"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			work := t.TempDir()
			exePath, trailer := buildSFXFromEntries(t, makeTestStub(t), map[string][]byte{
				tc.entry: []byte("malicious"),
			})
			destDir := filepath.Join(work, "install")
			err := ExtractPayload(context.Background(), exePath, trailer, destDir, nil)
			if err == nil {
				t.Fatalf("ExtractPayload accepted malicious entry %q", tc.entry)
			}
			if !strings.Contains(err.Error(), tc.wantPart) {
				t.Fatalf("error = %v, want it to mention %q", err, tc.wantPart)
			}
			if _, statErr := os.Stat(filepath.Join(work, "evil.txt")); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("traversal target was created outside destination (stat err: %v)", statErr)
			}
		})
	}
}

func TestExtractPayloadHonorsCanceledContext(t *testing.T) {
	work := t.TempDir()
	stubPath := filepath.Join(work, "stub.exe")
	writeTestFile(t, stubPath, makeTestStub(t))
	srcDir := filepath.Join(work, "src")
	writeTestFile(t, filepath.Join(srcDir, "PiliFlow.exe"), []byte("payload"))
	outPath := filepath.Join(work, "setup.exe")
	trailer, err := PackSFX(stubPath, srcDir, outPath, 1)
	if err != nil {
		t.Fatalf("PackSFX: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := ExtractPayload(ctx, outPath, trailer, filepath.Join(work, "dest"), nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("ExtractPayload(canceled) error = %v, want context.Canceled", err)
	}
}
