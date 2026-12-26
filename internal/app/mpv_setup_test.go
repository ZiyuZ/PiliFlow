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
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/installer"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo/ui"
)

func TestMPVSetupDownloadAndResume(t *testing.T) {
	const dll = "MZtest library"
	var archive bytes.Buffer
	z := zip.NewWriter(&archive)
	f, err := z.Create("bin/libmpv-2.dll")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Write([]byte(dll)); err != nil {
		t.Fatal(err)
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(archive.Bytes()) }))
	defer server.Close()
	dir := t.TempDir()
	dispatch := make(chan func(), 16)
	calls := 0
	a := New(store.DefaultConfig(), "", tabs.NewManager(), func() player.Backend {
		return player.NewHybridBackend(nil, func() (player.Backend, error) { calls++; return player.NewMockBackend(), nil })
	})
	defer a.ctrl.Close()
	a.SetBili(bili.NewClient(), func(f func()) { dispatch <- f })
	defer a.stopSession()
	m := newMPVSetup(dir, installer.MPVSource{ArchiveURL: server.URL, ExpectedSHA256: fmt.Sprintf("%x", sha256.Sum256(archive.Bytes())), HTTP: server.Client()})
	a.mpvSetup = m
	a.open(tabs.VideoSnapshot{ID: "local", Title: "本地视频", LocalPath: "test.mp4"}, true)
	v := ui.NewTester(a.View, 1100, 700)
	defer v.Close()
	v.Advance(time.Second)
	if calls != 0 || !m.open.Peek() {
		t.Fatal("backend initialized before download")
	}
	for _, label := range []string{"稍后再说", "下载播放引擎 libmpv", "自动下载（推荐）"} {
		if err := v.Click(label); err != nil {
			t.Fatal(label, err)
		}
		v.Advance(time.Second)
	}
	a.stopSession() // signing out must not cancel a user-requested engine download
	timeout := time.After(5 * time.Second)
	for m.busy.Peek() {
		select {
		case fn := <-dispatch:
			fn()
			v.Advance(time.Millisecond * 50)
		case <-timeout:
			t.Fatal("download timed out")
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "libmpv-2.dll"))
	if err != nil || string(data) != dll || m.open.Peek() || m.missing.Peek() || m.progress.Peek().Done == 0 || calls != 1 || a.ctrl.Source.Peek().PathOrURL != "test.mp4" {
		t.Fatal(err, m.failure.Peek(), calls, a.ctrl.Source.Peek())
	}
}
func TestMPVManagerFromSettings(t *testing.T) {
	for _, present := range []bool{false, true} {
		a := New(store.DefaultConfig(), "", tabs.NewManager(), func() player.Backend { return player.NewMockBackend() })
		defer a.ctrl.Close()
		m := newMPVSetup(t.TempDir(), installer.MPVSource{})
		a.mpvSetup = m
		label, action := "下载引擎", "自动下载（推荐）"
		if present {
			label, action = "管理 / 替换", "重新下载"
			m.installedPath.Set(filepath.Join(m.dir, "libmpv-2.dll"))
			m.missing.Set(false)
		}
		a.jump(tabs.SectionSettings)
		v := ui.NewTester(a.View, 1100, 800)
		defer v.Close()
		v.Advance(time.Second)
		for _, button := range []string{"数据与诊断", label} {
			if err := v.Click(button); err != nil {
				t.Fatal(button, err)
			}
			v.Advance(time.Second)
		}
		if _, ok := v.Find(action); !ok || !m.open.Peek() {
			t.Fatal(action)
		}
		if present {
			d := a.ctrl.Diag.Peek()
			d.BackendName = "libmpv"
			a.ctrl.Diag.Set(d)
			a.installMPV("")
			v.Advance(time.Second)
			if _, ok := v.Find(mpvLocked); !ok || m.busy.Peek() {
				t.Fatal("missing lock guidance")
			}
		}
	}
}
