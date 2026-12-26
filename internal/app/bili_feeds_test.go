package app

import (
	"context"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo/ui"
)

func TestDarkLivePagePreservesBackground(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	scroll := ui.NewScrollState()
	view := ui.NewTester(func() { a.browseSection(theme.Dark, tabs.SectionLive, scroll) }, 940, 640)
	defer view.Close()
	view.Advance(time.Second)
	if c := view.Image().RGBAAt(460, 600); c.A < 230 || c.R > 110 || c.G > 110 || c.B > 110 {
		t.Fatal("unexpected live background", c)
	}
}

func TestGridInitialAndIncrementalPages(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.SetBili(bili.NewClient(), func(func()) {})
	defer a.stopSession()
	f := newFeed()
	view := ui.NewTester(func() {
		a.feedGrid(theme.Light, feedScope(tabs.SectionHome), tabs.SectionHome, f.state.Get, func() float32 { return 980 }, nil)
	}, 1000, 660)
	defer view.Close()
	for _, title := range []string{"第一页", "第二页"} {
		d := feedData{}
		if old := f.state.Peek(); old != nil {
			d = *old
		}
		d.appendPage([]bili.VideoItem{{BVID: "BV" + title, Title: title}})
		f.state.Set(&d)
		view.Advance(time.Second)
		for _, row := range d.items {
			if _, ok := view.Find(row.Title); !ok {
				t.Fatal(row.Title, view.Texts())
			}
		}
	}
}

func TestSupersededFeedDispatch(t *testing.T) {
	dispatch := make(chan func(), 2)
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.SetBili(bili.NewClient(), func(fn func()) { dispatch <- fn })
	defer a.stopSession()
	f := a.feeds[tabs.SectionHome]
	request := func(title string) func() {
		a.request(f, feedData{}, func(_ context.Context, d *feedData) error {
			d.items = []bili.VideoItem{{Title: title, BVID: "BV17x411w7KC"}}
			return nil
		}, nil)
		return awaitDispatch(t, dispatch)
	}
	old := request("旧分区")
	view := ui.NewTester(a.View, 1320, 820)
	defer view.Close()
	view.Advance(time.Second)
	latest := request("新分区")
	if !f.state.Peek().loading {
		t.Fatal("background result applied before dispatch")
	}
	latest()
	old()
	view.Advance(time.Second)
	if _, ok := view.Find("新分区"); !ok {
		t.Fatal("stale response replaced active category")
	}
	if len(view.Untracked())+len(view.OwnedWrites())+len(view.StaticEffects()) != 0 {
		t.Fatal(view.Untracked(), view.OwnedWrites(), view.StaticEffects())
	}
}

func awaitDispatch(t *testing.T, dispatch <-chan func()) func() {
	t.Helper()
	select {
	case fn := <-dispatch:
		return fn
	case <-time.After(3 * time.Second):
		t.Fatal("missing dispatch")
		return nil
	}
}

func TestAVSearchRespectsActiveTab(t *testing.T) {
	dispatch := make(chan func(), 2)
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.SetBili(bili.NewClientWithTransport(new(keepAliveTransport)), func(fn func()) { dispatch <- fn })
	defer a.stopSession()
	id := a.tabs.OpenNewTab()
	a.activate(id)
	f := newFeed()
	a.search(id, f, "av170001")
	a.jump(tabs.SectionHome)
	awaitDispatch(t, dispatch)()
	if a.tabs.ActiveID.Peek() != tabs.BrowseTabID {
		t.Fatal("stale target stole focus")
	}
	a.activate(id)
	a.search(id, f, "https://www.bilibili.com/video/av170001")
	awaitDispatch(t, dispatch)()
	v := a.video(a.tabs.ActiveID.Peek())
	if v.BVID != "BV17x411w7KC" || v.AID != 170001 || v.ID != v.BVID {
		t.Fatalf("wrong video target: %+v", v)
	}
}
