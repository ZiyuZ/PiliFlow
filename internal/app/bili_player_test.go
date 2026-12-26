package app

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo/ui"
)

type authorTransport struct {
	requests chan url.Values
	retried  bool
}

func (tr *authorTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	switch r.URL.Path {
	case "/x/web-interface/nav":
		return batchTransport{}.RoundTrip(r)
	case "/x/space/wbi/arc/search":
	default:
		return batchResponse("0", "{}"), nil
	}
	q := r.URL.Query()
	tr.requests <- q
	if q.Get("pn") == "1" {
		return batchResponse("0", `{"page":{"count":31},"list":{"vlist":[{"bvid":"BV1","title":"当前视频"},{"bvid":"BV2","title":"这是一个很长的视频标题，检查第二行的展示以及下面的其他信息","author":"视频作者","created":1704110400,"play":12345,"video_review":98,"length":"03:15"}]}}`), nil
	}
	if !tr.retried {
		tr.retried = true
		return batchResponse("-400", "{}"), nil
	}
	return batchResponse("0", `{"page":{"count":31},"list":{"vlist":[{"bvid":"BV2"},{"bvid":"BV3","title":"更早的投稿","created":1704000000}]}}`), nil
}

func TestAuthorDrawerAndVideoMetadata(t *testing.T) {
	requests := make(chan url.Values, 8)
	a, b, dispatch := playbackWithClient(t, bili.NewClientWithTransport(&authorTransport{requests: requests}))
	a.bili.SetCookies(bili.AuthCookies{Buvid3: "3", Buvid4: "4", BNut: "1"})
	detail := b.vod.detail.Peek()
	detail.Author, detail.AuthorMID = "视频作者", 42
	b.vod.related.Set(&result[bili.VideoItem]{items: []bili.VideoItem{{BVID: "BV4", Title: "推荐视频", Author: "另一个作者", PubDate: 1704110400, DurationSec: 125, Views: 555, Danmaku: 9}}})
	a.tabs.UpdateVideo(b.id, func(v *tabs.VideoSnapshot) { v.DrawerTab = tabs.DrawerTabAuthor })
	open := ui.NewSignal(false)
	p := theme.Resolve(false)
	view := ui.NewTester(func() {
		a.drawerPanel(b.id, open.Get, func() { open.Set(false) }, p, func() bool { return false })
	}, 400, 640)
	defer view.Close()
	step := func() { view.Advance(500 * time.Millisecond) }
	click := func(label string) {
		t.Helper()
		if err := view.Click(label); err != nil {
			t.Fatal(err, view.Texts())
		}
		step()
	}
	check := func(labels ...string) {
		t.Helper()
		for _, label := range labels {
			if _, ok := view.Find(label); !ok {
				t.Fatal(label, view.Texts())
			}
		}
	}
	page := func(pn string) {
		t.Helper()
		awaitDispatch(t, dispatch)()
		if len(requests) == 0 {
			t.Fatal("no submissions request", b.vod.authorVideos.state.Peek())
		}
		q := <-requests
		if q.Get("mid") != "42" || q.Get("order") != "pubdate" || q.Get("pn") != pn {
			t.Fatal(q)
		}
		step()
	}
	step()
	if b.vod.authorVideos.state.Peek() != nil {
		t.Fatal("hidden drawer fetched submissions")
	}
	open.Set(true)
	step()
	page("1")
	date := time.Unix(1704110400, 0).Format("2006-01-02")
	check("视频作者 · 最新投稿", "03:15", date, "1.2万 播放 · 98 弹幕")
	click("加载更多")
	page("2")
	check("03:15", "重试")
	click("重试")
	page("2")
	check("更早的投稿")
	items := b.vod.authorVideos.state.Peek().items
	if len(items) != 2 || items[0].BVID != "BV2" || items[1].BVID != "BV3" || items[1].AuthorMID != 42 || items[1].Author != detail.Author {
		t.Fatal(items)
	}
	click("推荐")
	check("推荐视频", "02:05", date, "555 播放 · 9 弹幕")
	click("投稿")
	check("更早的投稿")
	if len(requests) > 0 || len(view.Untracked())+len(view.OwnedWrites())+len(view.StaticEffects()) != 0 {
		t.Fatal(len(requests), view.Untracked(), view.OwnedWrites(), view.StaticEffects())
	}
}

func TestDrawerSelectorAndCoverAlignment(t *testing.T) {
	a, b, _ := batchPlayback(t)
	a.tabs.UpdateVideo(b.id, func(v *tabs.VideoSnapshot) { v.DrawerTab = tabs.DrawerTabQueue })
	open, overlay := ui.NewSignal(true), ui.NewSignal(false)
	view := ui.NewTester(func() {
		a.drawerPanel(b.id, open.Get, func() { open.Set(false) }, theme.Dark, overlay.Get)
	}, 480, 640)
	defer view.Close()
	step := func() { view.Advance(500 * time.Millisecond) }
	find := func(name string) ui.Rect {
		t.Helper()
		r, ok := view.Find(name)
		if !ok || r.W <= 0 {
			t.Fatalf("missing %s: %v", name, view.Texts())
		}
		return r
	}
	for _, floating := range []bool{false, true} {
		overlay.Set(floating)
		step()
		tabsRow, sortRow := find("详情分页"), find("队列排序")
		closeButton := find("关闭抽屉")
		panel := find("视频详情")
		if !floating && a.liquidDrawer() && (panel.X < 480-drawerWidth() || panel.X+panel.W >= 480) {
			t.Fatal("docked glass must stay inside the reserved rail", panel)
		}
		if tabsRow.X != sortRow.X || sortRow.X+sortRow.W != closeButton.X+closeButton.W {
			t.Fatal("queue selector should span the full content width", floating, tabsRow, sortRow, closeButton)
		}
		if _, ok := view.Find("已打开视频标签"); ok {
			t.Fatal("unexpected heading for open tabs")
		}
	}
	item := bili.VideoItem{BVID: "BV2", Title: "足够长的标题，让标题换成两行，封面仍应与操作按钮保持对齐", Author: "作者", CoverURL: "mock:video", DurationSec: 125, Views: 555, Danmaku: 9}
	b.vod.related.Set(&result[bili.VideoItem]{items: []bili.VideoItem{item}})
	item.PlaybackPercent = 100
	b.vod.authorVideos.state.Set(&feedData{items: []bili.VideoItem{item}, page: 1})
	b.vod.detail.Peek().AuthorMID = 42
	for _, tab := range []string{"推荐", "投稿"} {
		if err := view.Click(tab); err != nil {
			t.Fatal(err)
		}
		step()
		cover := find("视频封面")
		if tab == "投稿" {
			bar, tint := find("观看进度"), find("已看完")
			if bar.W != cover.W || bar.Y+bar.H != cover.Y+cover.H || tint != cover {
				t.Fatal("progress must stay inside the cover", cover, bar, tint)
			}
		} else if _, ok := view.Find("观看进度"); ok {
			t.Fatal("missing history must not imply a view")
		}
		view.MoveTo(cover.Center())
		step()
		button := find("在后台新标签页打开")
		duration := find("02:05")
		if button.W != 24 || button.H != 24 || button.X-cover.X != 6 || button.Y-cover.Y != 6 || button.Y+button.H > duration.Y || cover.X+cover.W-duration.X-duration.W != 6 {
			t.Fatal(tab, cover, button)
		}
	}
	before, count := a.tabs.ActiveID.Peek(), len(a.tabs.Tabs.Peek())
	if err := view.Click("在后台新标签页打开"); err != nil {
		t.Fatal(err)
	}
	step()
	if a.tabs.ActiveID.Peek() != before || len(a.tabs.Tabs.Peek()) != count+1 {
		t.Fatal("cover action should only open a background tab")
	}
}

func TestDrawerListVirtualizationAndFiltering(t *testing.T) {
	a, b, _ := batchPlayback(t)
	items := make([]bili.VideoItem, 300)
	for i := range items {
		items[i] = bili.VideoItem{BVID: fmt.Sprintf("BV%d", i+2), Title: fmt.Sprintf("视频 %d", i), DurationSec: 60}
	}
	b.vod.detail.Peek().AuthorMID = 42
	b.vod.authorVideos.state.Set(&feedData{items: items, page: 10, more: true})
	a.tabs.UpdateVideo(b.id, func(v *tabs.VideoSnapshot) { v.DrawerTab = tabs.DrawerTabAuthor })
	open := ui.NewSignal(true)
	p := theme.Resolve(false)
	view := ui.NewTester(func() {
		a.drawerPanel(b.id, open.Get, func() { open.Set(false) }, p, func() bool { return false })
	}, 400, 640)
	defer view.Close()
	step := func() { view.Advance(500 * time.Millisecond) }
	step()
	if _, ok := view.Find("视频 0"); !ok || len(view.Texts()) > 100 {
		t.Fatal("expected just the visible rows", len(view.Texts()))
	}
	if r, ok := view.Find("加载更多"); !ok || r.Y+r.H > 640 {
		t.Fatal("pagination outside drawer", r)
	}
	scroll := b.vod.authorScroll
	scroll.ScrollTo(0, 3000)
	step()
	if scroll.Y() < 2500 {
		t.Fatal("long list did not scroll", scroll.Y(), scroll.MaxY())
	}
	open.Set(false)
	step()
	open.Set(true)
	step()
	if scroll.Y() < 2500 {
		t.Fatal("lost position on reopening", scroll.Y())
	}
	scroll.ScrollTo(0, 0)
	b.vod.authorVideos.state.Set(&feedData{items: items[:1], page: 1})
	a.dismissVideo(snapshot(items[0]))
	step()
	if _, ok := view.Find("视频已全部过滤"); !ok {
		t.Fatal("blank filtered list", view.Texts())
	}
}

func TestAuthorPageIgnoredAfterPlaybackEnds(t *testing.T) {
	tr := &authorTransport{requests: make(chan url.Values, 1)}
	a, b, dispatch := playbackWithClient(t, bili.NewClientWithTransport(tr))
	a.bili.SetCookies(bili.AuthCookies{Buvid3: "3", Buvid4: "4", BNut: "1"})
	f := b.vod.authorVideos
	a.loadSubmissions(b.ctx, f, 42, "pubdate", false, b.vod.detail.Peek())
	late := awaitDispatch(t, dispatch)
	a.endPlayback()
	late()
	if f.state.Peek().hasItems() {
		t.Fatal("cancelled playback accepted a late page")
	}
}

func TestPlaybackDispatchAfterTabClose(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	dispatch := make(chan func(), 1)
	a.SetBili(bili.NewClient(), func(fn func()) { dispatch <- fn })
	defer a.stopSession()
	id := a.tabs.OpenVideo(tabs.VideoSnapshot{ID: "BV17x411w7KC", Title: "分集测试", DurationSec: 60, DrawerOpen: true, DrawerTab: tabs.DrawerTabEpisodes}, true)
	a.tabs.SetPlaying(id)
	ctx, cancel := context.WithCancel(a.session)
	defer cancel()
	b := newPlayback(ctx, cancel, id)
	a.live.Set(b)
	view := ui.NewTester(a.View, 1320, 820)
	defer view.Close()
	view.Advance(time.Second)
	b.vod.detail.Set(&bili.VideoDetail{Pages: []bili.VideoPage{{CID: 42, Page: 1, Part: "第一集", DurationSec: 60}}})
	b.stream.Set(&streamInfo{options: []bili.QualityOption{{QN: 80, Label: "1080P"}}, label: "1080P"})
	view.Advance(time.Second)
	for _, label := range []string{"第一集", "切换清晰度", "切换弹幕"} {
		if _, ok := view.Find(label); !ok {
			t.Fatal(label)
		}
	}
	a.tabs.UpdateVideo(id, func(v *tabs.VideoSnapshot) { v.DrawerTab = tabs.DrawerTabDanmaku })
	b.dm.Set(&result[bili.DanmakuItem]{items: []bili.DanmakuItem{{ID: 1, Text: "时间轴测试", TimeSec: 5, Mode: 1}}})
	view.Advance(time.Second)
	awaitDispatch(t, dispatch)()
	view.Advance(time.Second)
	if _, ok := view.Find("时间轴测试"); !ok {
		t.Fatal("missing timeline")
	}
	if len(view.Untracked())+len(view.OwnedWrites())+len(view.StaticEffects()) != 0 {
		t.Fatal(view.Untracked(), view.OwnedWrites(), view.StaticEffects())
	}
	fetchPlayback(a, ctx, func(context.Context) (int, error) { return 1, nil }, func(int, error) { t.Fatal("closed tab accepted stale playback") })
	late := awaitDispatch(t, dispatch)
	a.closeRightTabs(tabs.BrowseTabID)
	if a.live.Peek() != nil || ctx.Err() == nil {
		t.Fatal("batch close retained playback")
	}
	late()
}
