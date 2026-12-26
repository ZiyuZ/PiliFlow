package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo/ui"
)

type refreshTransport struct{ attempts int }

func (tr *refreshTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Path != "/x/web-interface/popular" || r.URL.Query().Get("pn") != "1" {
		return nil, fmt.Errorf("unexpected feed request %s", r.URL.Path)
	}
	tr.attempts++
	if tr.attempts == 1 {
		return nil, errors.New("offline")
	}
	return batchResponse("0", `{"list":[{"bvid":"BVnew","title":"新榜单"}]}`), nil
}

func TestRefreshRetainsGridUntilSuccess(t *testing.T) {
	a, _, post := playbackWithClient(t, bili.NewClientWithTransport(&refreshTransport{}))
	f := a.feeds[tabs.SectionHot]
	old := &feedData{page: 3, more: true}
	for i := range 50 {
		old.items = append(old.items, bili.VideoItem{BVID: fmt.Sprintf("BV%d", i), Title: fmt.Sprintf("旧榜单%d", i)})
	}
	f.state.Set(old)
	view := ui.NewTester(func() { a.browse(theme.Light, tabs.SectionHot) }, 1060, 650)
	defer view.Close()
	step := func() { view.Advance(150 * time.Millisecond) }
	step()
	scroll := a.scroll[tabs.SectionHot]
	scroll.ScrollTo(0, 410)
	step()
	y := scroll.Y()
	if y <= 0 {
		t.Fatal("grid has no scroll range")
	}
	for _, label := range []string{"刷新", "重试"} {
		if err := view.Click(label); err != nil {
			t.Fatal(err)
		}
		step()
		d := f.state.Peek()
		if !d.loading || !sameGridRows(d, old) || canAppend(d) || scroll.Y() != y {
			t.Fatal("discarded visible page while refreshing", scroll.Y(), y)
		}
		if _, ok := view.Find("正在刷新"); !ok {
			t.Fatal("missing refresh indicator")
		}
		awaitDispatch(t, post)()
		step()
		d = f.state.Peek()
		if label == "刷新" {
			if d.loading || d.refreshError == "" || !sameGridRows(old, d) || d.page != 3 || !d.more || scroll.Y() != y {
				t.Fatal("failed refresh lost previous page", scroll.Y(), y)
			}
		} else if len(d.items) != 1 || d.items[0].Title != "新榜单" || d.page != 1 || d.refreshError != "" || scroll.Y() != 0 {
			t.Fatal("retry did not replace the page", scroll.Y(), d.page)
		}
	}
}

func TestHomeRefreshScopeAndSupersession(t *testing.T) {
	a, _, post := batchPlayback(t)
	f := a.feeds[tabs.SectionHome]
	old := &feedData{items: []bili.VideoItem{{BVID: "BVold", Title: "推荐"}}}
	f.state.Set(old)
	load := func(category int) func() {
		a.request(f, feedData{homeCategory: category}, func(_ context.Context, d *feedData) error {
			d.appendPage([]bili.VideoItem{{BVID: "BVnext"}})
			return nil
		}, nil)
		return awaitDispatch(t, post)
	}
	stale := load(0)
	if !sameGridRows(old, f.state.Peek()) {
		t.Fatal("matching feed was cleared")
	}
	latest := load(3)
	if f.state.Peek().hasItems() {
		t.Fatal("recommendations leaked across categories")
	}
	stale()
	if !f.state.Peek().loading || f.state.Peek().hasItems() {
		t.Fatal("superseded refresh replaced new category")
	}
	latest()
	if got := f.state.Peek(); got.homeCategory != 3 || len(got.items) != 1 || got.items[0].BVID != "BVnext" {
		t.Fatal(got)
	}
}

func TestLibraryGridMovesRetainedCards(t *testing.T) {
	for _, sec := range []tabs.BrowseSection{tabs.SectionHistory, tabs.SectionFavorites, tabs.SectionWatchLater} {
		t.Run(string(sec), func(t *testing.T) {
			a, _, _ := batchPlayback(t)
			f := a.feeds[sec]
			items := []bili.VideoItem{{BVID: "BVone", Title: "首条"}, {BVID: "BVtwo", Title: "次条"}}
			set := func(rows []bili.VideoItem) {
				f.state.Set(&feedData{items: rows})
				if sec == tabs.SectionWatchLater {
					var later []tabs.VideoSnapshot
					for _, v := range rows {
						later = append(later, snapshot(v))
					}
					a.setWatchLater(later)
				}
			}
			set(items)
			view := ui.NewTester(func() { a.feedGrid(theme.Light, feedScope(sec), sec, f.state.Get, func() float32 { return 1040 }, nil) }, 1040, 600)
			defer view.Close()
			view.Advance(time.Second)
			first, _ := view.Find("首条")
			before, _ := view.Find("次条")
			set(items[1:])
			view.Advance(16 * time.Millisecond)
			view.Advance(30 * time.Millisecond)
			middle, _ := view.Find("次条")
			view.Advance(time.Second)
			after, ok := view.Find("次条")
			if !ok || after.X != first.X || middle.X <= after.X || middle.X >= before.X {
				t.Fatal(before, middle, after, first)
			}
		})
	}
}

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
