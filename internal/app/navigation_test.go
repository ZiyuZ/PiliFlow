package app

import (
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo/ui"
)

func TestFeedAndRelatedNavigation(t *testing.T) {
	cfg := store.DefaultConfig()
	cfg.Appearance.Theme = "light"
	cfg.Navigation.OpenRelatedInBackground = true
	m := tabs.NewManager()
	a := New(cfg, "", m, nil)
	defer a.ctrl.Close()
	a.previewLogin()
	view := ui.NewTester(a.View, 1320, 820)
	defer view.Close()
	view.Advance(time.Second)
	click := func(label string) {
		t.Helper()
		if err := view.Click(label); err != nil {
			t.Fatal(err)
		}
		view.Advance(400 * time.Millisecond)
	}
	click("外观：日间模式（点击切至夜间）")
	click("外观：夜间模式（点击切至跟随系统）")
	click("外观：跟随系统（点击切至日间）")
	click("动态")
	click("专栏转发")
	if _, ok := view.Find(catalog[0].title); ok {
		t.Fatal("article filter retained a video")
	}
	click("视频投稿")
	click(catalog[0].title)
	if m.ActiveID.Peek() != tabs.BrowseTabID || len(m.Tabs.Peek()) != 2 {
		t.Fatal("feed did not open in background")
	}
	click("切换到" + catalog[0].title)
	id := m.ActiveID.Peek()
	click("播放诊断")
	click("关闭播放信息")
	click("切换右侧抽屉")
	click("评论")
	click("最新")
	click("推荐")
	target := "推荐：" + catalog[1].title
	click(target)
	if m.ActiveID.Peek() != id || m.PlayingID.Peek() != id || len(m.Tabs.Peek()) != 3 {
		t.Fatal("recommendation interrupted playback or did not open")
	}
	r, ok := view.Find(target)
	if !ok {
		t.Fatal("recommendation disappeared")
	}
	view.MoveTo(r.Center())
	view.Advance(time.Second)
	click("立即观看")
	if m.ActiveID.Peek() == id || a.video(m.ActiveID.Peek()).ID != catalog[1].caption {
		t.Fatal("hover action did not switch to the recommended video")
	}
	if len(view.Untracked())+len(view.OwnedWrites())+len(view.StaticEffects()) != 0 {
		t.Fatalf("reactivity diagnostics: %v %v %v", view.Untracked(), view.OwnedWrites(), view.StaticEffects())
	}
}
