package updater

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bundle"
)

func makeBundle(t *testing.T, payload []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := bundle.Write(&buf, bytes.NewBufferString("launcher"), bytes.NewReader(payload)); err != nil {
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
				{"name": "PiliFlow.exe", "id": 300, "size": 300},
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
	if info.AssetName != "PiliFlow.exe" || info.AssetID != 300 || info.AssetSize != 300 {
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

func TestDownloadAndStageSuccess(t *testing.T) {
	exeContent := []byte("new executable payload")
	packageBytes := makeBundle(t, exeContent)
	assetName := "PiliFlow.exe"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/ZiyuZ/PiliFlow/releases/assets/42" || r.Header.Get("Accept") != "application/octet-stream" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(packageBytes)))
		_, _ = w.Write(packageBytes)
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
		AssetSize: int64(len(packageBytes)),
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
	if final.Downloaded != int64(len(packageBytes)) || final.Total != int64(len(packageBytes)) {
		t.Fatalf("final progress = %+v, want %d", final, len(packageBytes))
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
	good := makeBundle(t, []byte("new version"))
	for _, tc := range []struct {
		name string
		data []byte
		size int64
	}{
		{"incomplete", good, int64(len(good) + 1)},
		{"invalid", []byte("invalid archive"), 0},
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
