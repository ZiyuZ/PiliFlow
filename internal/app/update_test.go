package app

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bundle"
	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/updater"
	"github.com/ZiyuZ/PiliFlow/internal/version"
	"github.com/egoist/mygo/ui"
)

func updateTestApp(t *testing.T) (*App, func(string)) {
	t.Helper()
	old := version.Override
	version.Override = "1.0.0"
	t.Setenv("MYGO_DEV", "")
	t.Cleanup(func() { version.Override = old })
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	t.Cleanup(func() { a.update.stop(); a.ctrl.Close() })
	queue := make(chan func(), 32)
	a.post = func(fn func()) { queue <- fn }
	a.update.relaunch = func(...string) { t.Fatal("unexpected relaunch") }
	a.update.exePath = func() (string, error) { return "", fmt.Errorf("unexpected executable lookup") }
	return a, func(want string) {
		t.Helper()
		timeout := time.After(5 * time.Second)
		for a.update.state.Peek().status != want {
			select {
			case fn := <-queue:
				fn()
			case <-timeout:
				t.Fatalf("want %s, got %+v", want, a.update.state.Peek())
			}
		}
	}
}

func TestUpdateCheckDownloadAndSwap(t *testing.T) {
	a, wait := updateTestApp(t)
	var buf bytes.Buffer
	if err := bundle.Write(&buf, strings.NewReader("launcher"), strings.NewReader("new binary")); err != nil {
		t.Fatal(err)
	}
	const asset = "PiliFlow.exe"
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()
	mux.HandleFunc("/repos/ZiyuZ/PiliFlow/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"tag_name":"v2.0.0","assets":[{"name":"%s","id":42,"size":%d}]}`, asset, buf.Len())
	})
	mux.HandleFunc("/repos/ZiyuZ/PiliFlow/releases/assets/42", func(w http.ResponseWriter, r *http.Request) { w.Write(buf.Bytes()) })
	a.update.updater.APIBase = server.URL
	a.update.updater.GOOS = "windows"
	a.update.updater.GOARCH = "amd64"
	a.checkUpdates(false)
	wait("available")
	if !ui.Untrack(a.hasAvailableUpdate) || a.update.state.Peek().release.Version != "2.0.0" {
		t.Fatal("missing release or indicator")
	}
	target := filepath.Join(t.TempDir(), "PiliFlow.exe")
	if err := os.WriteFile(target, []byte("old binary"), 0700); err != nil {
		t.Fatal(err)
	}
	a.update.exePath = func() (string, error) { return target, nil }
	relaunched := 0
	var relaunchArgs []string
	a.update.relaunch = func(args ...string) {
		relaunched++
		relaunchArgs = append([]string(nil), args...)
	}
	sessionPath := filepath.Join(t.TempDir(), "session.json")
	flush := a.AttachSessionPersistence(sessionPath, "home")
	defer flush()
	videoTab := a.tabs.OpenVideo(media.Video{Identity: media.Identity{ID: "BV1update", BVID: "BV1update"}, Metadata: media.Metadata{Title: "更新前保留的标签页"}, Progress: media.Progress{PositionSec: 77}}, false)
	a.update.state.Peek().release.AssetSize++
	a.startUpdateDownload()
	wait("error")
	if _, err := os.Stat(target + ".new"); !os.IsNotExist(err) {
		t.Fatal("staged incomplete file")
	}
	a.checkUpdates(true)
	wait("available")
	a.startUpdateDownload()
	wait("ready")
	if !ui.Untrack(a.hasAvailableUpdate) {
		t.Fatal("missing restart indicator")
	}
	a.applyUpdateAndRelaunch()
	if relaunched != 0 || a.update.state.Peek().status != "applying" {
		t.Fatal("expected asynchronous update")
	}
	wait("relaunching")
	if relaunched != 1 || len(relaunchArgs) != 1 || relaunchArgs[0] != RestoreSessionArg {
		t.Fatalf("relaunch = %d args=%q, want 1 [%s]", relaunched, relaunchArgs, RestoreSessionArg)
	}
	restored := tabs.NewManager()
	snap, err := store.LoadSession(sessionPath)
	if err != nil {
		t.Fatal(err)
	}
	applyStartupPage(restored, snap, "restore")
	if tab, ok := restored.TabByID(videoTab); !ok || tab.Video == nil || tab.Video.BVID != "BV1update" || tab.Video.PositionSec != 77 {
		t.Fatalf("tabs not preserved across update relaunch: ok=%v tab=%+v", ok, tab)
	}
	for path, want := range map[string]string{target: "new binary", target + ".old": "old binary"} {
		if data, err := os.ReadFile(path); err != nil || string(data) != want {
			t.Fatalf("%s: %q %v", path, data, err)
		}
	}
}

func TestUpdateSilentFailureAndCancel(t *testing.T) {
	a, wait := updateTestApp(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer server.Close()
	a.update.updater.APIBase = server.URL
	a.toast = func(msg string) { t.Fatalf("unexpected toast %q", msg) }
	a.checkUpdates(false)
	wait("idle")
	a.checkUpdates(true)
	wait("error")
	a.update.state.Set(updateState{status: "available", release: &updater.ReleaseInfo{AssetID: 42}})
	a.startUpdateDownload()
	a.cancelUpdateDownload()
	a.checkUpdates(true)
	wait("error")
	if !strings.Contains(a.update.state.Peek().errText, "检查更新") {
		t.Fatal("cancelled download overwrote next check")
	}
}
