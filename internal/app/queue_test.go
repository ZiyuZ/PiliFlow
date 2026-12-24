package app

import (
	"slices"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo/ui"
)

func TestDynamicQueueOrder(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.startDynamicQueue()
	original := slices.Clone(a.queue.Peek())
	a.playQueued(original[1], true)
	id := a.tabs.PlayingID.Peek()
	for _, mode := range []string{"short", "long"} {
		a.sortQueue(mode)
		q := a.queue.Peek()
		if !slices.Equal(q[:2], original[:2]) {
			t.Fatal("played prefix changed")
		}
		for i := 3; i < len(q); i++ {
			if mode == "short" && q[i].DurationSec < q[i-1].DurationSec || mode == "long" && q[i].DurationSec > q[i-1].DurationSec {
				t.Fatalf("%s order broken at %d", mode, i)
			}
		}
	}
	a.playNextInQueue(original[3].ID)
	if v, _, ok := a.resolveNextVideo(id); !ok || v.ID != original[3].ID {
		t.Fatal("pin did not change next video")
	}
	a.moveQueueItem(2, 1)
	if a.queue.Peek()[3] != original[3] {
		t.Fatal("move failed")
	}
	a.removeQueueItem(3)
	a.sortQueue("default")
	if !slices.Equal(a.queue.Peek(), slices.Delete(original, 3, 4)) {
		t.Fatal("default restored removed item or lost feed order")
	}
}

func TestUpNextCountdown(t *testing.T) {
	cfg := store.DefaultConfig()
	cfg.Player.DrawerMode = "overlay"
	a := New(cfg, "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	view := ui.NewTester(a.View, 1320, 820)
	defer view.Close()
	view.Advance(time.Second)
	click := func(label string) {
		t.Helper()
		if err := view.Click(label); err != nil {
			t.Fatal(err)
		}
		view.Advance(300 * time.Millisecond)
	}
	click("动态")
	click("连播动态视频")
	click("切换浮层材质")
	if a.cfg.Peek().Player.OverlayMaterial != "frosted" {
		t.Fatal("material switch failed")
	}
	click("短片优先")
	q := a.queue.Peek()
	if len(q) < 3 || q[1].DurationSec >= q[2].DurationSec {
		t.Fatal("short-first not applied")
	}
	end := func() {
		t.Helper()
		a.ctrl.Seek(a.ctrl.Duration.Peek())
		view.Advance(300 * time.Millisecond)
		if _, ok := view.Find("立即播放"); !ok {
			t.Fatalf("no countdown on %v", a.ctrl.Status.Peek())
		}
	}
	end()
	click("取消")
	view.Advance(4 * time.Second)
	if a.ctrl.Source.Peek().ID != q[0].ID {
		t.Fatal("cancelled timer played next")
	}
	a.ctrl.Play()
	view.Advance(time.Second)
	end()
	a.ctrl.Seek(time.Second)
	view.Advance(time.Second)
	if _, ok := view.Find("立即播放"); ok {
		t.Fatal("seek left countdown active")
	}
	end()
	click("跳过")
	for range 2 {
		view.Advance(time.Second)
	}
	if a.ctrl.Source.Peek().ID != q[0].ID {
		t.Fatal("played too early")
	}
	view.Advance(time.Second)
	if a.ctrl.Source.Peek().ID != q[2].ID {
		t.Fatalf("skip played %s, want %s", a.ctrl.Source.Peek().ID, q[2].ID)
	}
	end()
	view.Key(ui.Ctrl, ui.Key1)
	view.Advance(4 * time.Second)
	if a.tabs.ActiveID.Peek() != tabs.BrowseTabID || a.ctrl.Source.Peek().ID != q[2].ID {
		t.Fatal("tab switch did not cancel timer")
	}
	if len(view.Untracked())+len(view.OwnedWrites())+len(view.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v %v", view.Untracked(), view.OwnedWrites(), view.StaticEffects())
	}
}

func TestNextVideoFallbacks(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.startDynamicQueue()
	first := a.tabs.ActiveID.Peek()
	other := a.tabs.OpenVideo(catalog[3].snapshot(), false)
	q := a.queue.Peek()
	if v, tab, ok := a.resolveNextVideo(first); !ok || v.ID != q[1].ID || tab != "" {
		t.Fatal("queue must precede open tabs")
	}
	a.setQueue("", nil)
	if v, tab, ok := a.resolveNextVideo(first); !ok || v.ID != catalog[3].caption || tab != other {
		t.Fatal("did not resolve next open tab")
	}
	if _, _, ok := a.resolveNextVideo(other); ok {
		t.Fatal("queue mode should stop at last tab")
	}
	a.change(func(c *store.Config) { c.Player.AutoPlayNext = "related" })
	if v, tab, ok := a.resolveNextVideo(other); !ok || v.ID != catalog[4].caption || tab != "" {
		t.Fatal("did not resolve first recommendation")
	}
}
