package main

import (
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/installer"
	"github.com/egoist/mygo/ui"
)

func TestFlags(t *testing.T) {
	for _, q := range []string{"--quiet", "--silent"} {
		dir := t.TempDir()
		o, err := parse([]string{q, "--dir", dir, "--libmpv", "offline.dll", "--no-launch", "--no-desktop"}, "setup.exe")
		if err != nil || !o.quiet || o.dir != dir || o.dll != "offline.dll" || !o.noDesktop || !o.noLaunch || o.uninstall {
			t.Fatal(o, err)
		}
	}
	o, err := parse([]string{"--uninstall"}, "setup.exe")
	if err != nil || !o.uninstall {
		t.Fatal(o, err)
	}
}

func TestSetupCard(t *testing.T) {
	dir := t.TempDir()
	a := newSetup(options{dir: dir, ver: "1.0.0"}, installer.InstallMeta{})
	v := ui.NewTester(a.view, 460, 368)
	defer v.Close()
	check := func(labels ...string) {
		t.Helper()
		v.Advance(time.Second)
		for _, label := range labels {
			if r, ok := v.Find(label); !ok || r.Y < 0 || r.X < 0 || r.X+r.W > 461 {
				t.Fatalf("%q missing or clipped: %v", label, r)
			}
		}
	}
	check("立即安装", "安装选项", "PiliFlow")
	if _, ok := v.Find("浏览…"); ok {
		t.Fatal("options should be collapsed")
	}
	if err := v.Click("安装选项"); err != nil {
		t.Fatal(err)
	}
	v.Resize(460, 456)
	check("创建桌面快捷方式", "安装完成后启动 PiliFlow", "浏览…", "立即安装")
	if err := v.Click("创建桌面快捷方式"); err != nil || a.desktop.Peek() {
		t.Fatal("desktop checkbox", err)
	}
	a.progress.Set(installer.Progress{Stage: installer.StageLibMPV, Done: 4 << 20, Total: 12 << 20})
	a.phase.Set("busy")
	v.Resize(460, 368)
	check("正在下载播放引擎 libmpv (4.0 / 12.0 MB)…", "取消")
	a.failure = "下载失败"
	a.phase.Set("error")
	check("下载失败", "手动选择本地 libmpv-2.dll", "重试", "关闭")
	a.phase.Set("done")
	check("安装完成", "立即启动", "完成")
}

func TestUpdateAndUninstall(t *testing.T) {
	dir := t.TempDir()
	for _, uninstall := range []bool{false, true} {
		a := newSetup(options{dir: dir, ver: "1.0.0", uninstall: uninstall}, installer.InstallMeta{Dir: dir, Version: "0.9.0"})
		v := ui.NewTester(a.view, 460, 368)
		defer v.Close()
		v.Advance(time.Second)
		labels := []string{"立即更新", "已安装 v0.9.0 · 将原地更新"}
		if uninstall {
			labels = []string{"卸载 PiliFlow", "同时清除配置文件与图片缓存", "取消", "确认卸载"}
		}
		for _, label := range labels {
			if _, ok := v.Find(label); !ok {
				t.Fatal(label)
			}
		}
		if a.purge.Peek() {
			t.Fatal("should preserve user data")
		}
	}
}
