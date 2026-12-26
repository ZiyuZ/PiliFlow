package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/installer"
	"github.com/egoist/mygo/ui"
)

func TestParseSetupMode(t *testing.T) {
	for _, tc := range []struct {
		name               string
		args               []string
		handled, uninstall bool
	}{
		{"piliflow-0.1.0-windows-amd64-setup.exe", nil, true, false},
		{"Setup.EXE", nil, true, false}, {"uninstall.exe", nil, true, true},
		{"PiliFlow.exe", nil, false, false}, {"PiliFlow.exe", []string{"--client"}, false, false},
		{"PiliFlow.exe", []string{"--install"}, true, false}, {"PiliFlow.exe", []string{"--setup"}, true, false},
		{"PiliFlow.exe", []string{"--uninstall", "--quiet", "--purge"}, true, true},
	} {
		o, h, err := ParseSetupMode(tc.args, tc.name)
		if err != nil || h != tc.handled || o.Uninstall != tc.uninstall || !h && o != (SetupOptions{}) {
			t.Fatal(tc, o, h, err)
		}
		if tc.uninstall && len(tc.args) > 0 && (!o.Quiet || !o.Purge) {
			t.Fatal(o)
		}
	}
	for _, args := range [][]string{{"--install", "--uninstall"}, {"--quiet"}, {"--setup", "--dir"}} {
		if _, _, err := ParseSetupMode(args, "PiliFlow.exe"); err == nil {
			t.Fatal(args)
		}
	}
	for _, q := range []string{"--quiet", "--silent"} {
		dir := t.TempDir()
		o, _, err := ParseSetupMode([]string{q, "--dir", dir, "--libmpv", "offline.dll", "--no-launch", "--no-desktop"}, "setup.exe")
		if err != nil || !o.Quiet || o.Dir != dir || o.LocalLibMPVPath != "offline.dll" || !o.NoDesktop || !o.NoLaunch || o.Uninstall {
			t.Fatal(o, err)
		}
	}
	o, _, err := ParseSetupMode([]string{"--uninstall"}, "setup.exe")
	if err != nil || !o.Uninstall {
		t.Fatal(o, err)
	}
}

func TestSetupCard(t *testing.T) {
	dir := t.TempDir()
	a := newSetup(SetupOptions{Dir: dir, Version: "1.0.0"}, installer.InstallMeta{})
	v := ui.NewTester(a.view, setupInstallW, setupInstallH)
	defer v.Close()
	check := func(labels ...string) {
		t.Helper()
		v.Advance(time.Second)
		for _, label := range labels {
			if r, ok := v.Find(label); !ok || r.Y < 0 || r.X < 0 || r.X+r.W > setupInstallW+1 || r.Y+r.H > setupInstallH+1 {
				t.Fatalf("%q missing or clipped: %v", label, r)
			}
		}
	}
	check("安装 PiliFlow", "原生多标签哔哩哔哩桌面客户端", "立即安装", "选择本地 libmpv-2.dll", "创建桌面快捷方式", "浏览…", "首次安装将自动下载（约 10 MB），后续更新复用")

	// Verify close button is flush with the top-right window corner.
	closeBtn, ok := v.Find("关闭窗口")
	if !ok || closeBtn.Y > 1 || closeBtn.X+closeBtn.W < setupInstallW-1 {
		t.Fatalf("close button not flush top-right: %v (window %dx%d)", closeBtn, setupInstallW, setupInstallH)
	}
	cta, _ := v.Find("立即安装")
	t.Logf("install CTA bottom = %.1f / %d (margin = %.1f)", cta.Y+cta.H, setupInstallH, float32(setupInstallH)-(cta.Y+cta.H))

	a.local.Set(filepath.Join(dir, "offline.dll"))
	check("将使用本地播放引擎：offline.dll")
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "libmpv-2.dll"), []byte("MZ"), 0644); err != nil {
		t.Fatal(err)
	}
	a.dir.Set(other)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		v.Advance(300 * time.Millisecond)
		if _, ok := v.Find("目标目录已有播放引擎，无需重复下载"); ok {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	check("目标目录已有播放引擎，无需重复下载")
	a.local.Set("")
	if err := v.Click("创建桌面快捷方式"); err != nil || a.desktop.Peek() {
		t.Fatal("desktop switch", err)
	}
	a.progress.Set(installer.Progress{Stage: installer.StageLibMPV, Done: 4 << 20, Total: 12 << 20})
	a.phase.Set("busy")
	v.Resize(setupInstallW, setupInstallH)
	check("正在下载播放引擎 libmpv (4.0 / 12.0 MB)…", "复制程序文件", "准备播放引擎 libmpv", "创建快捷方式与卸载项", "取消")
	a.failure = "下载失败"
	a.phase.Set("error")
	check("下载失败", "选择本地 libmpv-2.dll", "重试", "关闭")
	a.phase.Set("done")
	check("PiliFlow 已安装就绪", "立即启动", "关闭")
}

func TestSetupUpdateAndUninstall(t *testing.T) {
	dir := t.TempDir()
	for _, uninstall := range []bool{false, true} {
		a := newSetup(SetupOptions{Dir: dir, Version: "1.0.0", Uninstall: uninstall}, installer.InstallMeta{Dir: dir, Version: "0.9.0"})
		w, h := float32(setupInstallW), float32(setupInstallH)
		if uninstall {
			w, h = setupUninstallW, setupUninstallH
		}
		v := ui.NewTester(a.view, w, h)
		defer v.Close()
		v.Advance(time.Second)
		closeBtn, ok := v.Find("关闭窗口")
		if !ok || closeBtn.Y > 1 || closeBtn.X+closeBtn.W < w-1 {
			t.Fatalf("uninstall=%v close button not flush top-right: %v (window %gx%g)", uninstall, closeBtn, w, h)
		}
		labels := []string{"立即更新", "更新 PiliFlow"}
		if uninstall {
			labels = []string{"卸载 PiliFlow", "安装位置", "同时删除本地配置、缓存与浏览记录", "取消", "确认卸载"}
		}
		for _, label := range labels {
			if r, ok := v.Find(label); !ok || r.X < 0 || r.Y < 0 || r.X+r.W > w+1 || r.Y+r.H > h+1 {
				t.Fatalf("%q missing or clipped: %v", label, r)
			}
		}
		if uninstall {
			cta, _ := v.Find("确认卸载")
			t.Logf("uninstall CTA bottom = %.1f / %g (margin = %.1f)", cta.Y+cta.H, h, h-(cta.Y+cta.H))
		}
		if a.purge.Peek() {
			t.Fatal("should preserve user data")
		}
	}
}
