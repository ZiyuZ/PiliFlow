package app

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo/ui"
)

func TestNavigationHistory(t *testing.T) {
	m := tabs.NewManager()
	m.JumpToBrowse(tabs.SectionHot)
	a := New(store.DefaultConfig(), "", m, nil)
	defer a.ctrl.Close()
	a.jump(tabs.SectionDynamic)
	a.jump(tabs.SectionDynamic)
	a.goBack()
	if m.BrowseSec.Peek() != tabs.SectionHot || a.canGoBack() {
		t.Fatal(a.nav.items)
	}
	a.goForward()
	a.open(catalog[1].snapshot(), true)
	video := m.ActiveID.Peek()
	a.openUser(77, "甲", "")
	user := m.ActiveID.Peek()
	a.jump(tabs.SectionSettings)
	a.goBack()
	if m.ActiveID.Peek() != user {
		t.Fatal("user missing")
	}
	a.goBack()
	if m.ActiveID.Peek() != video {
		t.Fatal("video missing")
	}
	a.closeTab(user)
	a.goForward()
	if m.BrowseSec.Peek() != tabs.SectionSettings || m.ActiveID.Peek() != tabs.BrowseTabID {
		t.Fatal("closed tab was not skipped")
	}
	a.goBack()
	a.goBack()
	if m.BrowseSec.Peek() != tabs.SectionDynamic {
		t.Fatal(a.nav.items)
	}
	a.jump(tabs.SectionHistory)
	if a.canGoForward() {
		t.Fatal("branch retained forward history")
	}
	a.activate(video)
	a.goBack()
	a.closeTabs(tabs.BrowseTabID, m.CloseOthers)
	if a.canGoForward() {
		t.Fatal("closed group still reachable")
	}
	for i := 0; i < 40; i++ {
		a.jump(tabs.SectionHome)
		a.jump(tabs.SectionHot)
	}
	if len(a.nav.items) != 64 || a.nav.index != 63 {
		t.Fatal(a.nav)
	}
}

func TestRailBadgeSwitches(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.auth.Set(AuthSnapshot{Status: AuthSignedIn})
	a.dynamicUnread.Set(17)
	a.setWatchLater(make([]tabs.VideoSnapshot, 23))
	a.countFavorites([]bili.FavFolder{{MediaCount: 11}, {MediaCount: 20}})
	off := func() bool { return false }
	v := ui.NewTester(func() { a.rail(theme.Resolve(false), off, off) }, 920, 820)
	defer v.Close()
	check := func(d, w, f bool) {
		t.Helper()
		v.Advance(time.Second)
		for name, want := range map[string]bool{"17": d, "23": w, "31": f} {
			if _, ok := v.Find(name); ok != want {
				t.Fatalf("%s: %v", name, v.Texts())
			}
		}
	}
	check(true, false, false)
	c := a.cfg.Peek()
	c.Navigation.ShowDynamicBadge = false
	c.Navigation.ShowWatchLaterBadge = true
	c.Navigation.ShowFavoritesBadge = true
	a.cfg.Set(c)
	check(false, true, true)
	a.auth.Set(AuthSnapshot{Status: AuthGuest})
	check(false, true, false)
	a.setWatchLater(nil)
	check(false, false, false)
}

type discussionTransport struct{ requests chan url.Values }

func (tr discussionTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	switch r.URL.Path {
	case "/x/web-interface/nav":
		return batchTransport{}.RoundTrip(r)
	case "/x/v2/history/toview/web":
		return batchResponse("0", `{"list":[{"bvid":"BV1","aid":1,"title":"待看"}]}`), nil
	case "/x/v3/fav/folder/created/list-all":
		return batchResponse("0", `{"list":[{"id":1,"media_count":2},{"id":2,"media_count":7}]}`), nil
	case "/x/v2/reply/wbi/main":
		tr.requests <- r.URL.Query()
		return batchResponse("0", `{"cursor":{"is_end":true,"all_count":4},"replies":[{"rpid":1,"member":{"uname":"测试用户"},"content":{"message":"显示主评论"},"replies":[{"rpid":2,"content":{"message":"屏蔽回复"}},{"rpid":3,"content":{"message":"显示回复"}}]},{"rpid":4,"content":{"message":"屏蔽主评论"}}]}`), nil
	}
	return batchResponse("0", "{}"), nil
}

func TestDynamicCardInteractions(t *testing.T) {
	cfg := store.DefaultConfig()
	cfg.Filter.CommentBlockKeywords = []string{"屏蔽"}
	a := New(cfg, "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	old := http.DefaultTransport
	tr := discussionTransport{make(chan url.Values, 4)}
	http.DefaultTransport = tr
	defer func() { http.DefaultTransport = old }()
	dispatch := make(chan func(), 4)
	a.SetBili(bili.NewClient(), func(fn func()) { dispatch <- fn })
	defer a.stopSession()
	item := post{live: &bili.DynamicPost{Author: "作者", Text: "正文", CommentOID: 12345, CommentType: 17, Images: []string{"mock:first", "mock:second"}}, when: "刚刚", body: "正文", replies: "4"}
	p := theme.Resolve(false)
	v := ui.NewTester(func() {
		ui.Column().Children(func() { a.feedCard(item, p, true) })
		a.dynamicCommentsDialog(p)
		a.lightboxDialog(p)
	}, 700, 850)
	defer v.Close()
	click := func(label string) {
		t.Helper()
		if err := v.Click(label); err != nil {
			t.Fatal(err, v.Texts())
		}
		v.Advance(time.Second)
	}
	click("动态配图 2")
	if got := a.imageLightbox.Peek(); got.index != 1 || !slices.Equal(got.pics, item.live.Images) {
		t.Fatal(got)
	}
	click("上一张")
	if a.imageLightbox.Peek().index != 0 {
		t.Fatal("wrong image")
	}
	v.Key(0, ui.KeyEscape)
	v.Advance(time.Second)
	click("评论  4")
	awaitDispatch(t, dispatch)()
	v.Advance(time.Second)
	select {
	case q := <-tr.requests:
		if q.Get("oid") != "12345" || q.Get("type") != "17" || q.Get("mode") != "3" {
			t.Fatal(q)
		}
	default:
		t.Fatal("no comment request")
	}
	for _, label := range []string{"动态评论", "显示主评论", "显示回复", "登录后发表评论"} {
		if _, ok := v.Find(label); !ok {
			t.Fatal(label, v.Texts())
		}
	}
	if v.HasExactText("屏蔽回复") || v.HasExactText("屏蔽主评论") {
		t.Fatal(v.Texts())
	}
	a.openLightbox(item.live.Images, 1)
	v.Advance(time.Second)
	if _, ok := v.Find("保存原图"); !ok {
		t.Fatal("missing save button")
	}
	v.Key(0, ui.KeyEscape)
	v.Advance(time.Second)
	if len(a.imageLightbox.Peek().pics) > 0 || a.dynamicComments.Peek() == nil {
		t.Fatal("Escape should close only the lightbox")
	}
	click("最新")
	awaitDispatch(t, dispatch)()
	if q := <-tr.requests; q.Get("mode") != "2" {
		t.Fatal(q)
	}
	ctx := a.dynamicComments.Peek().state.ctx
	v.Key(0, ui.KeyEscape)
	v.Advance(time.Second)
	if ctx.Err() == nil || a.dynamicComments.Peek() != nil {
		t.Fatal("discussion not canceled")
	}
}

func TestOriginalDownload(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Referer() != "https://www.bilibili.com/" || r.UserAgent() == "" {
			t.Error("missing image headers")
		}
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "https://example.org/other", 302)
			return
		}
		if r.URL.Path == "/error" {
			http.Error(w, "missing", 404)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("original"))
	}))
	defer server.Close()
	dir := t.TempDir()
	dest := filepath.Join(dir, "image.png")
	downloadOriginal := func(raw, dest string) error {
		data, err := fetchOriginal(t.Context(), fixtureClient(server), raw)
		if err != nil {
			return err
		}
		return writeOriginal(data, dest)
	}
	for _, raw := range []string{server.URL, fixtureOrigin + "/redirect", "https://i0.hdslb.com.invalid/x"} {
		if err := downloadOriginal(raw, dest); err == nil {
			t.Fatal("accepted", raw)
		}
	}
	if err := downloadOriginal(fixtureOrigin, dest); err != nil {
		t.Fatal(err)
	}
	if err := downloadOriginal(fixtureOrigin+"/error", dest); err == nil {
		t.Fatal("unexpected success")
	}
	data, err := os.ReadFile(dest)
	files, _ := os.ReadDir(dir)
	if err != nil || string(data) != "original" || len(files) != 1 {
		t.Fatal(err, string(data), files)
	}
}

func TestLibraryBadgeFetchOnEnable(t *testing.T) {
	old := http.DefaultTransport
	http.DefaultTransport = discussionTransport{}
	defer func() { http.DefaultTransport = old }()
	a := New(store.DefaultConfig(), filepath.Join(t.TempDir(), "config.toml"), tabs.NewManager(), nil)
	defer a.ctrl.Close()
	defer func() { _ = a.cfgSaver.Close(a.cfg.Peek()) }()
	dispatch := make(chan func(), 4)
	a.SetBili(bili.NewClient(), func(fn func()) { dispatch <- fn })
	defer a.stopSession()
	a.auth.Set(AuthSnapshot{Status: AuthSignedIn, Account: accountInfo{UID: "42"}})
	a.change(func(c *store.Config) { c.Navigation.ShowWatchLaterBadge = true; c.Navigation.ShowFavoritesBadge = true })
	for range 2 {
		awaitDispatch(t, dispatch)()
	}
	if a.badgeCount(tabs.SectionWatchLater) != 1 || a.badgeCount(tabs.SectionFavorites) != 9 {
		t.Fatal(a.watchLaterCount.Peek(), a.favoritesCount.Peek())
	}
	a.loadBadgeCounts()
	if a.folderRequest != nil || a.feeds[tabs.SectionWatchLater].cancel != nil {
		t.Fatal("populated badges triggered redundant refresh")
	}
}

func TestRailCustomization(t *testing.T) {
	const height = 700
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.jump(tabs.SectionSettings)
	v := ui.NewTester(a.View, 1100, height)
	defer v.Close()
	step := func() { v.Advance(400 * time.Millisecond) }
	click := func(label string) {
		t.Helper()
		if err := v.Click(label); err != nil {
			t.Fatal(err)
		}
		step()
	}
	find := func(label string) ui.Rect {
		t.Helper()
		r, ok := v.Find(label)
		if !ok || r.W <= 0 {
			t.Fatal("missing", label)
		}
		return r
	}
	openRail := func() {
		t.Helper()
		step()
		scroll := a.scroll[tabs.SectionSettings]
		scroll.ScrollTo(0, scroll.Y()+find("自定义侧边栏").Center().Y-height/2)
		step()
		click("自定义侧边栏")
	}
	openRail()
	v.ClickAt(find("显示首页").Center())
	click("上移热榜")
	click("显示直播")
	click("动态数字气泡")
	if a.cfg.Peek().Navigation.ShowDynamicBadge {
		t.Fatal("badge did not toggle")
	}
	target := find("拖动首页").Center()
	target.Y -= 12
	v.Drag(find("拖动历史").Center(), target)
	step()
	click("关闭侧边栏设置")
	if _, found := v.Find("直播"); found || find("热榜").Y >= find("历史").Y || find("历史").Y >= find("首页").Y {
		t.Fatal("unexpected rail", a.cfg.Peek().Navigation)
	}
	v.Key(ui.Ctrl, ui.KeyK)
	step()
	click("直播")
	if a.tabs.BrowseSec.Peek() != tabs.SectionLive {
		t.Fatal("hidden page unavailable through quick navigation")
	}
	a.jump(tabs.SectionSettings)
	openRail()
	click("恢复默认侧边栏")
	click("关闭侧边栏设置")
	if find("首页").Y >= find("热榜").Y || find("热榜").Y >= find("直播").Y || !a.cfg.Peek().Navigation.ShowDynamicBadge {
		t.Fatal("rail defaults were not restored")
	}
}

func TestSettingsLongSegments(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.scroll[tabs.SectionSettings] = ui.NewScrollState()
	v := ui.NewTester(func() { a.settings(theme.Resolve(false)) }, 850, 2400)
	defer v.Close()
	for page, labels := range map[int][]string{1: {"当前标签右侧", "最小化到托盘"}, 2: {"关闭（软解）", "优先人工字幕", "自动含 AI"}} {
		a.settingsPage.Set(page)
		v.Advance(time.Second)
		for _, label := range labels {
			r, ok := v.Find(label)
			if !ok || r.W < 96 || r.X+r.W > 850 {
				t.Errorf("page %d: %s %+v", page, label, r)
			}
		}
	}
}

func TestTitlebarNavigation(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	v := ui.NewTester(a.View, 1024, 720)
	defer v.Close()
	a.jump(tabs.SectionHot)
	v.Advance(time.Second)
	v.Key(ui.Alt, ui.KeyLeft)
	if a.tabs.BrowseSec.Peek() != tabs.SectionHome {
		t.Fatal("Alt+Left")
	}
	v.Key(ui.Alt, ui.KeyRight)
	if a.tabs.BrowseSec.Peek() != tabs.SectionHot {
		t.Fatal("Alt+Right")
	}
	v.Advance(time.Second)
	if err := v.Click("后退 (Alt+←)"); err != nil || a.tabs.BrowseSec.Peek() != tabs.SectionHome {
		t.Fatal(err, a.nav)
	}
	v.Advance(time.Second)
	if err := v.Click("前进 (Alt+→)"); err != nil || a.tabs.BrowseSec.Peek() != tabs.SectionHot {
		t.Fatal(err, a.nav)
	}
}
