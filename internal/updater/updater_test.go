package updater

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"
)

type missingRelease struct{ closed bool }

func (m *missingRelease) Read([]byte) (int, error) { return 0, io.EOF }
func (m *missingRelease) Close() error             { m.closed = true; return nil }
func (m *missingRelease) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 404, Body: m}, nil
}
func TestStableMissingClosesResponse(t *testing.T) {
	m := &missingRelease{}
	c := NewClient()
	c.HTTP = &http.Client{Transport: m}
	if _, ok, err := c.Check(t.Context(), "1.0.0", false); ok || err != nil || !m.closed {
		t.Fatal(ok, err, m.closed)
	}
}

func makeZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestCheckLatest(t *testing.T) {
	var (
		mu          sync.Mutex
		latestCalls int
		gotAccept   string
		gotUA       string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path != "/repos/ZiyuZ/PiliFlow/releases/latest" {
			http.NotFound(w, r)
			return
		}
		latestCalls++
		gotAccept = r.Header.Get("Accept")
		gotUA = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name":     "v0.2.0",
			"name":         "PiliFlow v0.2.0",
			"body":         "release notes",
			"html_url":     "https://github.com/ZiyuZ/PiliFlow/releases/tag/v0.2.0",
			"published_at": "2026-12-01T10:00:00Z",
			"prerelease":   false,
			"draft":        false,
			"assets": []map[string]any{
				{"name": "piliflow-0.2.0-windows-amd64-setup.exe", "id": 100, "size": 100},
				{"name": "piliflow-0.2.0-linux-amd64-portable.zip", "id": 200, "size": 200},
				{"name": "piliflow-0.2.0-windows-amd64-portable.zip", "id": 300, "size": 300},
			},
		})
	}))
	defer srv.Close()

	client := &Client{APIBase: srv.URL, Owner: "ZiyuZ", Repo: "PiliFlow", HTTP: srv.Client(), GOOS: "windows", GOARCH: "amd64"}
	info, newer, err := client.Check(context.Background(), "0.1.0", false)
	if err != nil {
		t.Fatal(err)
	}
	if info == nil || !newer {
		t.Fatalf("expected newer release, got info=%+v newer=%v", info, newer)
	}
	if info.Tag != "v0.2.0" || info.Version != "0.2.0" || info.Name != "PiliFlow v0.2.0" || info.Body != "release notes" {
		t.Fatalf("unexpected release metadata: %+v", info)
	}
	if info.HTMLURL != "https://github.com/ZiyuZ/PiliFlow/releases/tag/v0.2.0" || info.Prerelease {
		t.Fatalf("unexpected release fields: %+v", info)
	}
	if !info.PublishedAt.Equal(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("unexpected publish time: %v", info.PublishedAt)
	}
	if info.AssetName != "piliflow-0.2.0-windows-amd64-portable.zip" || info.AssetID != 300 || info.AssetSize != 300 {
		t.Fatalf("wrong asset selected: %+v", info)
	}
	if gotAccept != "application/vnd.github+json" || gotUA != "PiliFlow/0.1.0" {
		t.Fatalf("headers: Accept=%q User-Agent=%q", gotAccept, gotUA)
	}
	if latestCalls != 1 {
		t.Fatalf("latest calls = %d, want 1", latestCalls)
	}

	// Same version is reported as not newer.
	info, newer, err = client.Check(context.Background(), "0.2.0", false)
	if err != nil || info == nil || newer {
		t.Fatalf("same version check: info=%+v newer=%v err=%v", info, newer, err)
	}
}

func TestCheckPrefersUpdateZip(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v0.3.0",
			"assets": []map[string]any{
				{"name": "piliflow-0.3.0-windows-amd64-portable.zip", "id": 45000000, "size": 45_000_000},
				{"name": "piliflow-0.3.0-windows-amd64-update.zip", "id": 7000000, "size": 7_000_000},
			},
		})
	}))
	defer srv.Close()

	client := &Client{APIBase: srv.URL, Owner: "ZiyuZ", Repo: "PiliFlow", HTTP: srv.Client(), GOOS: "windows", GOARCH: "amd64"}
	info, newer, err := client.Check(context.Background(), "0.2.0", false)
	if err != nil || !newer || info == nil {
		t.Fatalf("unexpected result: info=%+v newer=%v err=%v", info, newer, err)
	}
	if info.AssetName != "piliflow-0.3.0-windows-amd64-update.zip" || info.AssetSize != 7_000_000 {
		t.Fatalf("expected lightweight update zip, got %+v", info)
	}
}

func TestCheckLatestNotFoundAndErrors(t *testing.T) {
	status := http.StatusNotFound
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		if status != http.StatusNotFound {
			_, _ = io.WriteString(w, "boom")
		}
	}))
	defer srv.Close()
	client := &Client{APIBase: srv.URL, Owner: "o", Repo: "r", HTTP: srv.Client(), GOOS: "windows", GOARCH: "amd64"}

	info, newer, err := client.Check(context.Background(), "0.1.0", false)
	if err != nil || info != nil || newer {
		t.Fatalf("404 should be empty result: info=%+v newer=%v err=%v", info, newer, err)
	}

	status = http.StatusInternalServerError
	if _, _, err := client.Check(context.Background(), "0.1.0", false); err == nil {
		t.Fatal("expected error on HTTP 500")
	}
}

func TestCheckPrereleaseChannel(t *testing.T) {
	releases := []map[string]any{
		{"tag_name": "v0.12.0", "draft": true, "prerelease": false, "assets": []map[string]any{}},
		{"tag_name": "v0.11.0-alpha.2", "draft": false, "prerelease": true, "assets": []map[string]any{}},
		{"tag_name": "v0.10.0", "draft": false, "prerelease": false, "assets": []map[string]any{}},
		{"tag_name": "v0.11.0-alpha.10", "draft": false, "prerelease": true, "assets": []map[string]any{}},
		{"tag_name": "v0.9.0", "draft": false, "prerelease": false, "assets": []map[string]any{}},
	}
	var (
		mu       sync.Mutex
		paths    []string
		queries  []string
		released = http.StatusOK
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		paths = append(paths, r.URL.Path)
		queries = append(queries, r.URL.RawQuery)
		if r.URL.Path != "/repos/o/r/releases" {
			http.NotFound(w, r)
			return
		}
		if released != http.StatusOK {
			w.WriteHeader(released)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(releases)
	}))
	defer srv.Close()
	client := &Client{APIBase: srv.URL, Owner: "o", Repo: "r", HTTP: srv.Client(), GOOS: "windows", GOARCH: "amd64"}

	// Prereleases included: highest non-draft SemVer wins, numeric alpha.10 > alpha.2.
	info, newer, err := client.Check(context.Background(), "0.10.0", true)
	if err != nil || info == nil || !newer {
		t.Fatalf("prerelease check: info=%+v newer=%v err=%v", info, newer, err)
	}
	if info.Version != "0.11.0-alpha.10" || !info.Prerelease {
		t.Fatalf("wrong prerelease selected: %+v", info)
	}

	// A prerelease current version uses the list endpoint; stable channel
	// filters prereleases out.
	info, newer, err = client.Check(context.Background(), "0.10.0-rc.1", false)
	if err != nil || info == nil || !newer || info.Version != "0.10.0" || info.Prerelease {
		t.Fatalf("prerelease current check: info=%+v newer=%v err=%v", info, newer, err)
	}

	// Same highest prerelease as current is not newer.
	info, newer, err = client.Check(context.Background(), "0.11.0-alpha.10", true)
	if err != nil || info == nil || newer || info.Version != "0.11.0-alpha.10" {
		t.Fatalf("same prerelease check: info=%+v newer=%v err=%v", info, newer, err)
	}

	// Empty list returns no update.
	releases = []map[string]any{}
	if info, newer, err = client.Check(context.Background(), "0.1.0-rc.1", true); err != nil || info != nil || newer {
		t.Fatalf("empty list: info=%+v newer=%v err=%v", info, newer, err)
	}

	// Only drafts/prereleases on stable channel returns no update.
	releases = []map[string]any{
		{"tag_name": "v0.3.0", "draft": true},
		{"tag_name": "v0.4.0-rc.1", "prerelease": true},
	}
	if info, newer, err = client.Check(context.Background(), "0.1.0-rc.1", false); err != nil || info != nil || newer {
		t.Fatalf("no eligible release: info=%+v newer=%v err=%v", info, newer, err)
	}

	mu.Lock()
	if len(paths) != 5 || len(queries) != 5 {
		t.Fatalf("expected list endpoint calls, paths=%v queries=%v", paths, queries)
	}
	for i := range paths {
		if paths[i] != "/repos/o/r/releases" || queries[i] != "per_page=10" {
			t.Fatalf("call %d: path=%q query=%q", i, paths[i], queries[i])
		}
	}
	mu.Unlock()
}

func TestCheckAssetSelectionCaseInsensitiveAndArch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v0.3.0",
			"assets": []map[string]any{
				{"name": "piliflow-0.3.0-windows-arm64-portable.zip", "id": 1, "size": 1},
				{"name": "PiliFlow-0.3.0-Windows-AMD64-Portable.ZIP", "id": 2, "size": 2},
			},
		})
	}))
	defer srv.Close()
	client := &Client{APIBase: srv.URL + "/", Owner: "o", Repo: "r", HTTP: srv.Client(), GOOS: "windows", GOARCH: "amd64"}
	info, newer, err := client.Check(context.Background(), "0.2.0", false)
	if err != nil || info == nil || !newer {
		t.Fatalf("check: info=%+v newer=%v err=%v", info, newer, err)
	}
	if info.AssetName != "PiliFlow-0.3.0-Windows-AMD64-Portable.ZIP" || info.AssetID != 2 {
		t.Fatalf("wrong arch asset: %+v", info)
	}

	client.GOARCH = "arm64"
	info, _, err = client.Check(context.Background(), "0.2.0", false)
	if err != nil || info == nil || info.AssetName != "piliflow-0.3.0-windows-arm64-portable.zip" {
		t.Fatalf("wrong arm64 asset: %+v err=%v", info, err)
	}
}

func TestDownloadAndStageSuccess(t *testing.T) {
	exeContent := []byte("new executable payload")
	zipBytes := makeZip(t, map[string][]byte{
		"PiliFlow-setup.exe": []byte("installer"),
		"README.txt":         []byte("readme"),
		"PiliFlow.exe":       exeContent,
	})
	assetName := "piliflow-0.2.0-windows-amd64-portable.zip"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/ZiyuZ/PiliFlow/releases/assets/42" || r.Header.Get("Accept") != "application/octet-stream" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(zipBytes)))
		_, _ = w.Write(zipBytes)
	}))
	defer srv.Close()

	dir := t.TempDir()
	target := filepath.Join(dir, "PiliFlow.exe")
	if err := os.WriteFile(target, []byte("old executable"), 0755); err != nil {
		t.Fatal(err)
	}

	var (
		progressCalls []Progress
		lastDownload  int64
	)
	client := &Client{HTTP: srv.Client(), APIBase: srv.URL}
	info := ReleaseInfo{
		Version:   "0.2.0",
		AssetName: assetName,
		AssetID:   42,
		AssetSize: int64(len(zipBytes)),
	}
	staged, err := client.DownloadAndStage(context.Background(), info, target, func(p Progress) {
		if p.Downloaded < lastDownload {
			t.Errorf("progress went backwards: %d < %d", p.Downloaded, lastDownload)
		}
		lastDownload = p.Downloaded
		progressCalls = append(progressCalls, p)
	})
	if err != nil {
		t.Fatal(err)
	}
	if staged != target+".new" {
		t.Fatalf("staged path = %q, want %q", staged, target+".new")
	}
	gotNew, err := os.ReadFile(staged)
	if err != nil || !bytes.Equal(gotNew, exeContent) {
		t.Fatalf("staged content mismatch: %q err=%v", gotNew, err)
	}
	gotOld, err := os.ReadFile(target)
	if err != nil || string(gotOld) != "old executable" {
		t.Fatalf("target modified during staging: %q err=%v", gotOld, err)
	}
	if len(progressCalls) == 0 {
		t.Fatal("no progress reported")
	}
	if len(progressCalls) > 10 {
		t.Fatalf("progress not throttled: %d calls", len(progressCalls))
	}
	final := progressCalls[len(progressCalls)-1]
	if final.Downloaded != int64(len(zipBytes)) || final.Total != int64(len(zipBytes)) {
		t.Fatalf("final progress = %+v, want %d", final, len(zipBytes))
	}
}

func TestUnsupportedReleaseStillDiscoverable(t *testing.T) {
	info := NewClient().toReleaseInfo(apiRelease{TagName: "v2.0.0", Assets: []apiAsset{
		{Name: "piliflow-2.0.0-windows-amd64-setup.exe", ID: 2},
	}})
	if info.Version != "2.0.0" || info.AssetID != 0 {
		t.Fatal(info)
	}
}

func TestDownloadAndStageValidationAndNotWritable(t *testing.T) {
	client := &Client{HTTP: http.DefaultClient}
	if _, err := client.DownloadAndStage(context.Background(), ReleaseInfo{AssetID: 1}, "", nil); err == nil {
		t.Fatal("expected error for empty target path")
	}
	if _, err := client.DownloadAndStage(context.Background(), ReleaseInfo{}, filepath.Join(t.TempDir(), "app.exe"), nil); err == nil {
		t.Fatal("expected error for empty asset url")
	}

	// A regular file in place of the directory makes the probe fail.
	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(blocker, "PiliFlow.exe")
	_, err := client.DownloadAndStage(context.Background(), ReleaseInfo{AssetID: 1}, target, nil)
	if !errors.Is(err, ErrNotWritable) {
		t.Fatalf("err = %v, want ErrNotWritable", err)
	}
	if err != ErrNotWritable {
		t.Fatalf("expected sentinel directly, got %#v", err)
	}
}

func TestBadArchiveLeavesOriginal(t *testing.T) {
	good := makeZip(t, map[string][]byte{"PiliFlow.exe": []byte("new version")})
	other := makeZip(t, map[string][]byte{"helper.exe": []byte("helper")})
	for _, tc := range []struct {
		name string
		data []byte
		size int64
	}{
		{"incomplete", good, int64(len(good) + 1)},
		{"invalid", []byte("invalid archive"), 0},
		{"no app", other, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(tc.data) }))
			defer srv.Close()
			c := &Client{APIBase: srv.URL, HTTP: srv.Client()}
			target := filepath.Join(t.TempDir(), "PiliFlow.exe")
			if err := os.WriteFile(target, []byte("original"), 0755); err != nil {
				t.Fatal(err)
			}
			if _, err := c.DownloadAndStage(t.Context(), ReleaseInfo{AssetID: 1, AssetSize: tc.size}, target, nil); err == nil {
				t.Fatal("invalid package accepted")
			}
			if _, err := os.Stat(target + ".new"); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("unexpected staging file")
			}
			if data, err := os.ReadFile(target); err != nil || string(data) != "original" {
				t.Fatal("unexpected replacement")
			}
		})
	}
}

func TestExtractFailurePreservesStage(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "app.new")
	if err := os.WriteFile(dest, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	data := makeZip(t, map[string][]byte{"app.exe": []byte("binary")})
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	f := z.File[0]
	f.CRC32++
	if extractEntry(f, dest) == nil {
		t.Fatal("corrupt entry accepted")
	}
	f.UncompressedSize64 = 257 << 20
	if extractEntry(f, dest) == nil {
		t.Fatal("oversized executable accepted")
	}
	if got, _ := os.ReadFile(dest); string(got) != "old" {
		t.Fatal("lost staged file")
	}
}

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

func TestCleanupOldBinary(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "PiliFlow.exe")
	for _, suffix := range []string{"", ".old", ".new"} {
		if err := os.WriteFile(exe+suffix, []byte("data"+suffix), 0755); err != nil {
			t.Fatal(err)
		}
	}
	CleanupOldBinary(exe)
	if _, err := os.Stat(exe + ".old"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".old not removed: %v", err)
	}
	if _, err := os.Stat(exe + ".new"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".new not removed: %v", err)
	}
	if _, err := os.Stat(exe); err != nil {
		t.Fatalf("executable itself removed: %v", err)
	}

	// Missing backup files are a harmless no-op.
	CleanupOldBinary(filepath.Join(dir, "missing.exe"))

	// Empty path resolves to the running test binary and must not panic.
	CleanupOldBinary("")
}
