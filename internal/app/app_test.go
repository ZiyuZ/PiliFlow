package app

import (
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo/ui"
)

func TestBrowsePlaybackAndDrawer(t *testing.T) {
	cfg := store.DefaultConfig()
	cfg.Appearance.Theme = "light"
	m := tabs.NewManager()
	a := New(cfg, "", m, nil)
	defer a.ctrl.Close()
	view := ui.NewTester(a.View, 1320, 820)
	defer view.Close()
	click := func(label string) {
		t.Helper()
		if err := view.Click(label); err != nil {
			t.Fatal(err)
		}
		view.Advance(400 * time.Millisecond)
	}
	view.Advance(time.Second)

	click(catalog[0].title)
	if m.ActiveID.Peek() != tabs.BrowseTabID || m.PlayingID.Peek() != "" || len(m.Tabs.Peek()) != 2 {
		t.Fatal("background open changed focus or started playback")
	}
	click("切换到" + catalog[0].title)
	id := m.ActiveID.Peek()
	if id == tabs.BrowseTabID || m.PlayingID.Peek() != id {
		t.Fatal("video did not become active")
	}
	click("切换右侧抽屉")

	click("切换抽屉模式")
	if !a.video(id).DrawerOpen || a.cfg.Peek().Player.DrawerMode != "squeeze" {
		t.Fatal("drawer mode did not change")
	}
	click("推荐")

	click("队列")
	click("选集")
	click("弹幕")
	if a.video(id).DrawerTab != tabs.DrawerTabDanmaku {
		t.Fatal("drawer tab did not change")
	}
	click("动态")
	if m.ActiveID.Peek() != tabs.BrowseTabID || m.BrowseSec.Peek() != tabs.SectionDynamic || !a.ctrl.AudioOnly.Peek() {
		t.Fatal("rail did not preserve background audio")
	}
	click("切换后台静音")
	if !a.ctrl.Muted.Peek() || m.ActiveID.Peek() != tabs.BrowseTabID {
		t.Fatal("background speaker changed focus or did not mute")
	}
	click("设置")

	click("深色")
	if a.cfg.Peek().Appearance.Theme != "dark" {
		t.Fatal("dark theme selection failed")
	}
	click("减少动效")
	click("浅色")
	click("减少动效")
	click("单击视频时在后台打开")
	if a.cfg.Peek().Navigation.ClickOpensInBackground {
		t.Fatal("setting did not change")
	}
	click("首页")
	r, ok := view.Find(catalog[2].title)
	if !ok {
		t.Fatal("missing video")
	}
	view.PressButton(r.Center(), 2, 1)
	view.ReleaseButton(r.Center(), 2)
	view.Advance(time.Second)
	if len(m.Tabs.Peek()) != 3 || m.ActiveID.Peek() != tabs.BrowseTabID {
		t.Fatal("middle click did not open in background")
	}
	click("批量后台打开 15 个视频")
	view.Resize(920, 580)
	view.Advance(time.Second)

	if len(m.Tabs.Peek()) != 16 || m.ActiveID.Peek() != tabs.BrowseTabID {
		t.Fatal("batch open did not preserve browse")
	}
	click("竖屏测试")
	click(catalog[4].title)
	if m.ActiveID.Peek() == tabs.BrowseTabID {
		t.Fatal("foreground preference ignored")
	}
	view.Key(0, ui.KeyD)
	view.Advance(time.Second)

	if len(view.Untracked())+len(view.OwnedWrites())+len(view.StaticEffects()) != 0 {
		t.Fatalf("reactivity diagnostics: %v %v %v", view.Untracked(), view.OwnedWrites(), view.StaticEffects())
	}
	before := m.ActiveID.Peek()
	view.Key(ui.Ctrl, ui.KeyW)
	view.Advance(time.Second)
	if m.ActiveID.Peek() == before || len(m.Tabs.Peek()) != 15 {
		t.Fatal("Ctrl+W did not close the active tab")
	}
	view.Key(ui.Ctrl|ui.Shift, ui.KeyT)
	view.Advance(time.Second)
	if m.ActiveID.Peek() != before || !a.video(m.ActiveID.Peek()).DrawerOpen {
		t.Fatal("drawer shortcut failed")
	}
}

func TestVideoEdgeRevealAndPlaybackShortcuts(t *testing.T) {
	cfg := store.DefaultConfig()
	cfg.Navigation.ClickOpensInBackground = false
	cfg.Navigation.AutoHideTitleBarInVideo = true
	cfg.Navigation.AutoHideRailInVideo = true
	m := tabs.NewManager()
	a := New(cfg, "", m, nil)
	defer a.ctrl.Close()
	view := ui.NewTester(a.View, 1100, 700)
	defer view.Close()
	view.Advance(time.Second)
	if err := view.Click(catalog[0].title); err != nil {
		t.Fatal(err)
	}
	view.MoveTo(ui.Point{X: 400, Y: 300})
	view.Advance(time.Second)
	stage, ok := view.Find("放映区")
	if !ok || stage.W != 1100 || stage.H != 700 {
		t.Fatalf("hidden chrome left a gap: %+v", stage)
	}
	view.MoveTo(ui.Point{X: 150, Y: 5})
	view.Advance(time.Second)
	tab, ok := view.Find("返回浏览")
	if !ok || tab.Y < 0 {
		t.Fatalf("top edge did not reveal tabs: %+v", tab)
	}
	view.MoveTo(ui.Point{X: 3, Y: 100})
	view.Advance(time.Second)
	rail, ok := view.Find("动态")
	if !ok || rail.X < 0 {
		t.Fatalf("left edge did not reveal rail: %+v", rail)
	}
	view.Key(0, ui.KeySpace)
	view.Advance(time.Second)
	if a.ctrl.Status.Peek() != player.Paused {
		t.Fatal("space did not pause")
	}
	view.Key(0, ui.KeyRight)
	view.Advance(time.Second)
	if a.ctrl.Position.Peek() < 5*time.Second {
		t.Fatal("right arrow did not seek")
	}
	view.Key(ui.Ctrl, ui.Key1)
	view.Advance(time.Second)
	if m.ActiveID.Peek() != tabs.BrowseTabID {
		t.Fatal("Ctrl+1 did not return to browse")
	}
}
