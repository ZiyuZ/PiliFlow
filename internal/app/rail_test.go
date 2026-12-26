package app

import (
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo/ui"
)

func TestRailGroupsAtWindowEdges(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	off := func() bool { return false }
	v := ui.NewTester(func() { a.rail(theme.Light, off, off) }, 920, 820)
	defer v.Close()
	bounds := func(label string) ui.Rect {
		t.Helper()
		r, ok := v.Find(label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		return r
	}
	check := func(height float32) {
		t.Helper()
		v.Advance(time.Second)
		if _, ok := v.Find("无痕模式"); ok || v.HasExactText("无痕") {
			t.Fatal("incognito should only appear in settings")
		}
		home, history, settings := bounds("首页"), bounds("历史"), bounds("设置")
		if home.Y != theme.TitleBarHeight+10 || history.Y+history.H >= settings.Y || settings.Y+settings.H != height-10 {
			t.Fatalf("height %v: home %v, history %v, settings %v", height, home, history, settings)
		}
	}
	check(820)
	a.change(func(c *store.Config) { c.Player.Incognito = true })
	v.Resize(920, 960)
	check(960)

	// At high zoom the logical viewport can be shorter than both groups.
	v.Resize(920, 390)
	v.Advance(time.Second)
	v.Scroll(bounds("首页").Center(), 0, 700)
	v.Advance(time.Second)
	if err := v.Click("设置"); err != nil {
		t.Fatal(err)
	}
	if a.tabs.BrowseSec.Peek() != tabs.SectionSettings {
		t.Fatal("settings unreachable")
	}
	v.Resize(920, 820)
	check(820)
}
