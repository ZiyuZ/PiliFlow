package app

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	z := zip.NewWriter(&buf)
	file, err := z.Create("PiliFlow.exe")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = file.Write([]byte("new binary")); err != nil {
		t.Fatal(err)
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	const asset = "PiliFlow-windows-amd64-portable.zip"
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()
	mux.HandleFunc("/repos/ZiyuZ/PiliFlow/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"tag_name":"v2.0.0","assets":[{"name":"%s","browser_download_url":"%s/zip"},{"name":"SHA256SUMS","browser_download_url":"%s/sums"}]}`, asset, server.URL, server.URL)
	})
	mux.HandleFunc("/zip", func(w http.ResponseWriter, r *http.Request) { w.Write(buf.Bytes()) })
	mux.HandleFunc("/sums", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%x  %s\n", sha256.Sum256(buf.Bytes()), asset)
	})
	mux.HandleFunc("/bad", func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, "%064d  %s\n", 0, asset) })
	a.update.updater.APIBase = server.URL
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
	videoTab := a.tabs.OpenVideo(tabs.VideoSnapshot{ID: "BV1update", BVID: "BV1update", Title: "更新前保留的标签页", PositionSec: 77}, false)
	a.update.state.Peek().release.ChecksumURL = server.URL + "/bad"
	a.startUpdateDownload()
	wait("error")
	if a.update.state.Peek().errText != updater.ErrChecksumMismatch.Error() {
		t.Fatal(a.update.state.Peek())
	}
	if _, err := os.Stat(target + ".new"); !os.IsNotExist(err) {
		t.Fatal("staged unverified file")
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
	ApplyStartupPage(restored, sessionPath, "restore")
	if tab, ok := restored.TabByID(videoTab); !ok || tab.Video == nil || tab.Video.BVID != "BV1update" || tab.Video.PositionSec != 77 {
		t.Fatalf("tabs not preserved across update relaunch: ok=%v tab=%+v", ok, tab)
	}
	for path, want := range map[string]string{target: "new binary", target + ".old": "old binary"} {
		if data, err := os.ReadFile(path); err != nil || string(data) != want {
			t.Fatalf("%s: %q %v", path, data, err)
		}
	}
}

func TestUpdateNotWritable(t *testing.T) {
	a, wait := updateTestApp(t)
	a.update.state.Set(updateState{status: "available", release: &updater.ReleaseInfo{AssetURL: "test", ChecksumURL: "test"}})
	a.update.exePath = func() (string, error) { return "", fmt.Errorf("directory: %w", updater.ErrNotWritable) }
	a.startUpdateDownload()
	wait("error")
	if st := a.update.state.Peek(); !st.notWritable || !strings.Contains(st.errText, "不可写") {
		t.Fatal(st)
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
	a.update.state.Set(updateState{status: "available", release: &updater.ReleaseInfo{AssetURL: server.URL, ChecksumURL: server.URL}})
	a.startUpdateDownload()
	a.cancelUpdateDownload()
	a.checkUpdates(true)
	wait("error")
	if !strings.Contains(a.update.state.Peek().errText, "检查更新") {
		t.Fatal("cancelled download overwrote next check")
	}
}

func TestAboutPageLayout(t *testing.T) {
	for _, size := range [][2]float32{{1440, 900}, {960, 640}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			a, _ := updateTestApp(t)
			a.jump(tabs.SectionSettings)
			v := ui.NewTester(a.View, size[0], size[1])
			defer v.Close()
			v.Advance(time.Second)
			if err := v.Click("关于"); err != nil {
				t.Fatal(err)
			}
			check := func(labels ...string) {
				t.Helper()
				v.Advance(time.Second)
				for _, label := range labels {
					r, ok := v.Find(label)
					if !ok || r.W <= 0 || r.H <= 0 || r.X < 0 || r.X+r.W > size[0] {
						t.Errorf("invalid %s: %+v", label, r)
					}
				}
				if len(v.Untracked())+len(v.OwnedWrites())+len(v.StaticEffects()) != 0 {
					t.Fatal(v.Untracked(), v.OwnedWrites(), v.StaticEffects())
				}
			}
			check("GitHub 仓库", "复制版本信息", "软件更新", "检查更新", "启动时自动检查更新", "接收预发布版本（Alpha / Beta）", "许可与致谢", "MIT License")
			info := &updater.ReleaseInfo{Version: "2.0.0-beta.1", Prerelease: true, Body: strings.Repeat("修复播放问题\n", 40)}
			a.update.state.Set(updateState{status: "available", release: info})
			check("发现新版本 v2.0.0-beta.1", "预发布", "下载并更新", "浏览器查看")
			a.update.state.Set(updateState{status: "downloading", release: info, downloaded: 1 << 20, total: 2 << 20})
			check("取消", "1.0 / 2.0 MB · 50%")
			a.update.state.Set(updateState{status: "ready", release: info})
			check("立即重启并更新")
			a.update.downloadError(info, updater.ErrNotWritable)
			check("打开下载页面", "检查更新")
		})
	}
}
