package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestCueLookupOverlapsAndBoundaries(t *testing.T) {
	lookup := cueLookup([]bili.SubtitleCue{{From: 1, To: 6, Content: "长句"}, {From: 2, To: 3, Content: "短句"}, {From: 3, To: 4, Content: "下一句"}})
	for pos, want := range map[float64]string{0: "", 1: "长句", 3: "长句\n短句\n下一句", 4: "长句\n下一句", 6: "长句", 6.1: ""} {
		if got := lookup(pos); got != want {
			t.Errorf("cue at %v = %q, want %q", pos, got, want)
		}
	}
}

func TestResumeBoundaries(t *testing.T) {
	for _, tc := range []struct {
		ms, cid  int64
		pos      float64
		duration int
		want     time.Duration
	}{
		{5000, 7, 0, 120, 0}, {5001, 0, 0, 0, 5001 * time.Millisecond}, {6000, 8, 0, 120, 0}, {6000, 7, 1, 120, 0}, {110000, 7, 0, 120, 0}, {109500, 7, 0, 120, 109500 * time.Millisecond},
	} {
		got := cloudResume(bili.PlayerInfo{LastPlayTimeMS: tc.ms, LastPlayCID: tc.cid}, 7, tc.pos, tc.duration)
		if got != tc.want {
			t.Errorf("%+v returned %v", tc, got)
		}
	}
}

func TestAppendAndRetryPreserveCursor(t *testing.T) {
	d := feedData{more: true, histMax: 42, histViewAt: 20}
	d.appendPage([]bili.VideoItem{{BVID: "a", Title: "first"}, {BVID: "a"}})
	d.appendPage([]bili.VideoItem{{BVID: "a"}, {BVID: "b"}})
	if len(d.items) != 2 || d.items[0].Title != "first" || d.items[1].BVID != "b" || d.page != 2 {
		t.Fatal(d)
	}
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	dispatch := make(chan func(), 1)
	a.SetBili(bili.NewClient(), func(fn func()) { dispatch <- fn })
	defer a.stopSession()
	f := a.feeds[tabs.SectionHistory]
	d.loadingMore = true
	a.request(f, d, func(_ context.Context, d *feedData) error { d.histMax = 0; d.items = nil; return errors.New("offline") }, nil)
	if f.state.Peek().loading || canAppend(f.state.Peek()) {
		t.Fatal("append replaced the list or allowed concurrent requests")
	}
	awaitDispatch(t, dispatch)()
	got := f.state.Peek()
	if !canAppend(got) || got.histMax != 42 || len(got.items) != 2 || got.errText == "" {
		t.Fatal(got)
	}
}

func TestAuthorOpensOnlyUserAndCleansUp(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.SetBili(bili.NewClient(), func(func()) {})
	defer a.stopSession()
	a.feeds[tabs.SectionHome].state.Set(&feedData{items: []bili.VideoItem{{Title: "作品", Author: "测试作者", AuthorMID: 42, BVID: "BV123"}}})
	id := a.tabs.OpenUser(tabs.UserSnapshot{MID: 42, Name: "测试作者", Sort: "pubdate"}, false)
	ctx, cancel := context.WithCancel(a.session)
	defer cancel()
	u := &userSpaceState{id: id, mid: 42, cancel: cancel, card: ui.NewSignal(&bili.UserCard{Name: "测试作者"}), cardError: ui.NewSignal(""), followed: ui.NewSignal(false), videos: newFeed(), scroll: ui.NewScrollState(), order: ui.NewSignal("pubdate")}
	u.videos.state.Set(&feedData{items: []bili.VideoItem{{Title: "空间投稿", BVID: "BV123"}}})
	a.users[id] = u
	view := ui.NewTester(a.View, 1320, 820)
	defer view.Close()
	view.Advance(time.Second)
	if err := view.Click("测试作者"); err != nil {
		t.Fatal(err)
	}
	view.Advance(time.Second)
	if _, ok := view.Find("空间投稿"); !ok || a.tabs.ActiveID.Peek() != id || len(a.tabs.Tabs.Peek()) != 2 {
		t.Fatal("author click opened video or failed to activate space", a.tabs.Tabs.Peek())
	}
	if len(view.Untracked())+len(view.OwnedWrites())+len(view.StaticEffects()) != 0 {
		t.Fatal(view.Untracked(), view.OwnedWrites(), view.StaticEffects())
	}
	a.closeTab(id)
	if ctx.Err() == nil || a.users[id] != nil {
		t.Fatal("user requests survived tab close")
	}
}

func TestHeartbeatGatesAndDuplicate(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b := newPlayback(ctx, cancel, "video")
	b.vod.dmCID = 9
	b.vod.detail.Set(&bili.VideoDetail{VideoItem: bili.VideoItem{AID: 7}})
	b.stream.Set(&streamInfo{})
	a.SetBili(bili.NewClient(), func(func()) {})
	defer a.stopSession()
	a.ctrl.Position.Set(15 * time.Second)
	a.startedTab = b.id
	a.heartbeat(b, true)
	if a.lastHeartbeat != nil {
		t.Fatal("guest reported history")
	}
	a.auth.Set(AuthSnapshot{Status: AuthSignedIn})
	cfg := a.cfg.Peek()
	cfg.Player.ReportHistory = false
	a.cfg.Set(cfg)
	a.heartbeat(b, true)
	if a.lastHeartbeat != nil {
		t.Fatal("reported disabled history")
	}
	cfg.Player.ReportHistory = true
	a.cfg.Set(cfg)
	a.paused.Set(true)
	a.heartbeat(b, true)
	if a.lastHeartbeat != nil {
		t.Fatal("paused history was reported")
	}
	a.paused.Set(false)
	a.startedTab = ""
	a.heartbeat(b, true)
	if a.lastHeartbeat != nil {
		t.Fatal("unplayed tab reported history")
	}
	a.startedTab = b.id
	b.vod.lastCID, b.vod.lastSec = 9, 15
	a.heartbeat(b, true)
	if a.lastHeartbeat != nil {
		t.Fatal("duplicate report")
	}
	// The test client has no CSRF cookie and will never issue a network request.
	a.ctrl.Position.Set(16 * time.Second)
	a.heartbeat(b, true)
	if a.lastHeartbeat == nil || b.vod.lastSec != 16 {
		t.Fatal("signed-in flush was skipped")
	}
	<-a.lastHeartbeat
}

func TestDrawerOverviewGeometry(t *testing.T) {
	for _, size := range [][2]float32{{1440, 900}, {960, 640}} {
		a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
		defer a.ctrl.Close()
		a.SetBili(bili.NewClient(), func(func()) {})
		defer a.stopSession()
		id := a.tabs.OpenVideo(tabs.VideoSnapshot{ID: "BV123", BVID: "BV123", DrawerTab: tabs.DrawerTabOverview, DrawerOpen: true}, true)
		ctx, cancel := context.WithCancel(a.session)
		defer cancel()
		b := newPlayback(ctx, cancel, id)
		a.live.Set(b)
		b.vod.detail.Set(&bili.VideoDetail{VideoItem: bili.VideoItem{Title: "标题", Author: "昵称特别特别长的测试作者长名字测试关注按钮", AuthorMID: 7}, Likes: 80000, Coins: 12345, Favorites: 99999})
		view := ui.NewTester(a.View, size[0], size[1])
		view.Advance(time.Second)
		drawer, ok := view.Find("视频详情")
		if !ok {
			t.Fatal("missing drawer")
		}
		for _, label := range []string{"点赞", "投币", "收藏", "三连", "关注"} {
			var node ui.AccessInfo
			for _, candidate := range view.AccessAll() {
				if candidate.Name == label && candidate.UnclippedBounds.X >= drawer.X && (candidate.Role == ui.RoleButton || candidate.Role == ui.RoleMenuButton) {
					node = candidate
					break
				}
			}
			r := node.Bounds
			if node.Offscreen || r.W < 40 || r.H < 24 || r != node.UnclippedBounds || r.X <= drawer.X || r.Y <= drawer.Y || r.X+r.W >= drawer.X+drawer.W || r.Y+r.H >= drawer.Y+drawer.H {
				t.Errorf("%v %s: visible=%v full=%v drawer=%v", size, label, r, node.UnclippedBounds, drawer)
			}
		}
		view.Close()
	}
}

func TestOnlineNewTabDiscoveryAndLinks(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	dispatch := make(chan func(), 4)
	a.SetBili(bili.NewClient(), func(fn func()) { dispatch <- fn })
	defer a.stopSession()
	a.newTab()
	view := ui.NewTester(a.View, 960, 640)
	defer view.Close()
	view.Advance(time.Second)
	if _, ok := view.Find("发现视频"); !ok {
		t.Fatal(view.Texts())
	}
	for _, tc := range []struct{ input, title, message string }{
		{"https://bilibili.com.example.org/video/abc", "无法打开链接", errUnsupportedLink.Error()},
		{"https://www.bilibili.com/video/invalid", "链接解析失败", errResolveLink.Error()},
	} {
		view.Type(tc.input)
		view.Key(0, ui.KeyEnter)
		awaitDispatch(t, dispatch)()
		view.Advance(time.Second)
		for _, label := range []string{tc.title, tc.message} {
			if _, ok := view.Find(label); !ok {
				t.Fatal(view.Texts())
			}
		}
		a.history = []tabs.VideoSnapshot{{ID: "seen", Title: "看过的视频"}}
		view.Key(ui.Ctrl, ui.KeyA)
		view.Key(0, ui.KeyBackspace)
		view.Advance(time.Second)
		if _, ok := view.Find("看过的视频"); !ok {
			t.Fatal(view.Texts())
		}
	}
}

func TestNewTabHotChipSubmits(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.SetBili(bili.NewClient(), func(func()) {})
	a.stopSession() // Check synchronous submission without sending a network request.
	a.newTab()
	view := ui.NewTester(a.View, 960, 640)
	defer view.Close()
	view.Advance(time.Second)
	if err := view.Click(categories[1]); err != nil {
		t.Fatal(err)
	}
	view.Advance(time.Second)
	f := a.searches[a.tabs.ActiveID.Peek()]
	if d := f.state.Peek(); d == nil || d.query != categories[1] || !d.loading {
		t.Fatal("chip did not submit", d)
	}
}

func TestFriendlyError(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{errors.New("bili /x/web-interface/search: HTTP 412"), "触发平台频控校验，请稍后重试或登录后查看"},
		{&bili.APIError{Code: -352}, "触发平台频控校验，请稍后重试或登录后查看"},
		{&bili.APIError{Code: -101}, "需要登录哔哩哔哩账号"},
		{&bili.APIError{Code: -400}, "当前内容暂不可用"},
		{errors.New("bili: -404 missing"), "当前内容暂不可用"},
		{context.DeadlineExceeded, "网络连接异常，请检查网络后重试"},
		{errors.New("bili /x: HTTP 500"), "请求失败，请稍后重试"},
	} {
		if got := friendlyError(tc.err); got != tc.want {
			t.Errorf("%v: got %q want %q", tc.err, got, tc.want)
		}
	}
}

func TestCloseNonVideoReturnsToOrigin(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.tabs.OpenVideo(tabs.VideoSnapshot{ID: "old"}, false)
	a.openUser(42, "作者", "")
	user := a.tabs.ActiveID.Peek()
	a.newTab()
	a.closeTab(a.tabs.ActiveID.Peek())
	if a.tabs.ActiveID.Peek() != user {
		t.Fatal("lost user tab origin")
	}
	a.closeTab(user)
	if a.tabs.ActiveID.Peek() != tabs.BrowseTabID || a.tabs.PlayingID.Peek() != "" || a.ctrl.Source.Peek().ID != "" || len(a.tabOrigin) != 0 {
		t.Fatal("unexpected playback or stale origin")
	}
}

func TestShortFeedDoesNotAppendAtTop(t *testing.T) {
	f := newFeed()
	f.state.Set(&feedData{more: true})
	scroll := ui.NewScrollState()
	calls := 0
	view := ui.NewTester(func() {
		watchScrollBottom(scroll, f, func() { calls++ })
		ui.ScrollView().TrackScroll(scroll).Style(s.Size(s.Fill)).Children(func() {
			ui.Box().Style(s.Height(600), s.NoShrink(true))
		})
	}, 640, 480)
	defer view.Close()
	view.Advance(time.Second)
	if scroll.Y() != 0 || scroll.MaxY() <= 0 || scroll.MaxY() > 280 || calls != 0 {
		t.Fatal(scroll.Y(), scroll.MaxY(), calls)
	}
	scroll.ScrollTo(0, 60)
	view.Advance(time.Second)
	if calls != 1 {
		t.Fatal(calls)
	}
}

func TestLiveDrawerAndCaptions(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.SetBili(bili.NewClient(), func(func()) {})
	defer a.stopSession()
	id := a.tabs.OpenVideo(tabs.VideoSnapshot{ID: "BV123", BVID: "BV123", DrawerTab: tabs.DrawerTabOverview, DrawerOpen: true}, true)
	ctx, cancel := context.WithCancel(a.session)
	defer cancel()
	b := newPlayback(ctx, cancel, id)
	a.live.Set(b)
	b.vod.detail.Set(&bili.VideoDetail{VideoItem: bili.VideoItem{Title: "标题", Author: "作者", AuthorMID: 7}})
	b.vod.subtitles.Set([]bili.SubtitleTrack{{ID: 1, LanDoc: "中文"}})
	b.vod.activeSub.Set(1)
	b.vod.subCues.Set([]bili.SubtitleCue{{To: 10, Content: "测试字幕"}})
	view := ui.NewTester(a.View, 1320, 820)
	defer view.Close()
	view.Advance(time.Second)
	for _, label := range []string{"测试字幕", "字幕", "点赞", "收藏", "投币", "关注", "三连"} {
		if _, ok := view.Find(label); !ok {
			t.Fatal(label)
		}
	}
	if err := view.Click("点赞"); err != nil || !a.loginOpen.Peek() || b.vod.busy.Peek() {
		t.Fatal("guest write", err)
	}
	a.loginOpen.Set(false)
	a.auth.Set(AuthSnapshot{Status: AuthSignedIn})
	b.vod.folders.Set(&result[bili.FavFolderWithState]{items: []bili.FavFolderWithState{{ID: 1, Title: "默认", Favored: true}}})
	b.vod.favOpen.Set(true)
	view.Advance(time.Second)
	if _, ok := view.Find("保存"); !ok {
		t.Fatal("no folder picker")
	}
	b.vod.favOpen.Set(false)
	for _, tab := range []tabs.DrawerTab{tabs.DrawerTabComments, tabs.DrawerTabDanmaku} {
		a.tabs.UpdateVideo(id, func(v *tabs.VideoSnapshot) { v.DrawerTab = tab })
		view.Advance(time.Second)
		if _, ok := view.Find("发送"); !ok {
			t.Fatal("no composer", tab)
		}
	}
	if len(view.Untracked())+len(view.OwnedWrites())+len(view.StaticEffects()) != 0 {
		t.Fatal(view.Untracked(), view.OwnedWrites(), view.StaticEffects())
	}
}

func TestScrollAppendOnlyOnceWhileLoading(t *testing.T) {
	f := newFeed()
	f.state.Set(&feedData{more: true})
	scroll := ui.NewScrollState()
	calls := 0
	view := ui.NewTester(func() {
		watchScrollBottom(scroll, f, func() {
			calls++
			next := *f.state.Peek()
			next.loadingMore = true
			f.state.Set(&next)
		})
		ui.ScrollView().TrackScroll(scroll).Style(s.Size(s.Fill)).Children(func() {
			ui.Box().Style(s.Height(1800), s.NoShrink(true))
		})
	}, 640, 480)
	defer view.Close()
	view.Advance(time.Second)
	if scroll.MaxY() <= 280 {
		t.Fatal("test content did not overflow")
	}
	scroll.ScrollTo(0, scroll.MaxY()-281)
	view.Advance(time.Second)
	if calls != 0 {
		t.Fatal("loaded too soon")
	}
	scroll.ScrollTo(0, scroll.MaxY()-280)
	view.Advance(time.Second)
	scroll.ScrollTo(0, scroll.MaxY())
	view.Advance(time.Second)
	if calls != 1 {
		t.Fatalf("got %d requests, want one", calls)
	}
}
