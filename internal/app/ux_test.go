package app

import (
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/dev"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestNewTabAndSections(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.previewLogin()
	v := ui.NewTester(a.View, 1320, 820)
	defer v.Close()
	step := func() { v.Advance(400 * time.Millisecond) }
	click := func(label string) {
		t.Helper()
		if err := v.Click(label); err != nil {
			t.Fatal(err)
		}
		step()
	}
	step()
	v.Key(ui.Ctrl, ui.KeyT)
	step()
	id := a.tabs.ActiveID.Peek()
	v.Type(catalog[2].author)
	step()
	click(catalog[2].title)
	if a.tabs.ActiveID.Peek() != id || len(a.tabs.Tabs.Peek()) != 3 {
		t.Fatal("background search result")
	}
	click("热榜")
	click("稍后再看")
	click("全部连播")
	if len(a.queue.Peek()) != len(savedVideos()) || a.ctrl.Source.Peek().ID != savedVideos()[0].ID {
		t.Fatal("queue mismatch")
	}
	click("新标签页 (Ctrl+T)")
	v.Type("https://www.bilibili.com/video/BV1AbC/?p=3")
	step()
	v.Key(0, ui.KeyEnter)
	step()
	if a.video(a.tabs.ActiveID.Peek()).BVID != "BV1AbC" {
		t.Fatal("link was not opened", v.Texts())
	}
	click("设置")
	click("播放与画质")
	click("长按临时倍速")
	click("2.5×")
	if a.cfg.Peek().Player.LongPressRate != 2.5 {
		t.Fatal("long press speed not selected")
	}
	click("移除2.5×")
	if cfg := a.cfg.Peek().Player; slices.Contains(cfg.PlaybackRates, 2.5) || cfg.LongPressRate != 2 {
		t.Fatal("removed speed still active", cfg)
	}
	if len(v.Untracked())+len(v.OwnedWrites())+len(v.StaticEffects()) != 0 {
		t.Fatal(v.Untracked(), v.OwnedWrites(), v.StaticEffects())
	}
}
func TestActiveTabMuteIndicator(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.open(catalog[0].snapshot(), true)
	v := ui.NewTester(a.View, 1320, 820)
	defer v.Close()
	v.Advance(time.Second)
	if err := v.RightClick("切换到" + catalog[0].title); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("静音此标签"); err != nil {
		t.Fatal(err)
	}
	v.Advance(400 * time.Millisecond)
	if !a.ctrl.Muted.Peek() {
		t.Fatal("menu did not mute playback")
	}
	if err := v.Click("取消标签静音"); err != nil {
		t.Fatal(err)
	}
	v.Advance(400 * time.Millisecond)
	if _, ok := v.Find("取消标签静音"); ok || a.ctrl.Muted.Peek() {
		t.Fatal("active tab still muted after clicking its indicator")
	}
}

func TestDismissStageMenuKeepsPlayback(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.open(catalog[0].snapshot(), true)
	v := ui.NewTester(a.View, 1320, 820)
	defer v.Close()
	step := func() { v.Advance(400 * time.Millisecond) }
	step()
	r, ok := v.Find("视频画面")
	if !ok {
		t.Fatal("missing surface")
	}
	p := r.Center()
	p.X -= r.W / 4
	for range 2 {
		before := a.ctrl.Status.Peek()
		v.RightClickAt(r.Center())
		if _, ok := v.Find("关闭当前标签页"); !ok {
			t.Fatal("missing video menu")
		}
		v.ClickAt(p)
		step()
		if _, ok := v.Find("关闭当前标签页"); ok || a.ctrl.Status.Peek() != before {
			t.Fatal("dismissing the menu should only close it", before, a.ctrl.Status.Peek())
		}
		v.ClickAt(p)
		step()
		if a.ctrl.Status.Peek() == before {
			t.Fatal("next click did not toggle playback")
		}
	}
}

func TestCanvasGestures(t *testing.T) {
	cfg := store.DefaultConfig()
	cfg.Player.LongPressRate = 2.5
	a := New(cfg, "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.open(catalog[0].snapshot(), true)
	v := ui.NewTester(a.View, 1320, 820)
	defer v.Close()
	step := func() { v.Advance(400 * time.Millisecond) }
	step()
	r, ok := v.Find("视频画面")
	if !ok {
		t.Fatal("missing surface")
	}
	p := r.Center()
	p.Y -= 80
	v.PressButton(p, 0, 1)
	step()
	if a.ctrl.Rate.Peek() != 2.5 {
		t.Fatal("boost", a.ctrl.Rate.Peek())
	}
	v.ReleaseButton(p, 0)
	step()
	if a.ctrl.Rate.Peek() != 1 {
		t.Fatal("restore")
	}
	v.ClickAt(p)
	step()
	status := a.ctrl.Status.Peek()
	q := p
	q.X += r.W / 4
	v.ClickAt(q)
	v.ClickAt(q)
	step()
	if status != a.ctrl.Status.Peek() || a.ctrl.Position.Peek() < 10*time.Second {
		t.Fatal("double click", a.ctrl.Position.Peek())
	}
	before := a.ctrl.Position.Peek()
	v.PressButton(p, 0, 1)
	v.MoveTo(q)
	if a.ctrl.Position.Peek() != before {
		t.Fatal("seek committed before release")
	}
	v.ReleaseButton(q, 0)
	if a.ctrl.Position.Peek() < before+22*time.Second {
		t.Fatal("drag")
	}
	v.Scroll(q, 0, 40)
	if d := a.ctrl.Volume.Peek(); d < .749 || d > .751 {
		t.Fatal("wheel", d)
	}
	bar, _ := v.Find("播放控制栏")
	v.Scroll(bar.Center(), 0, 40)
	if a.ctrl.Volume.Peek() < .749 {
		t.Fatal("wheel passed through controls")
	}

	down := q
	down.Y += 130
	v.PressButton(q, 0, 1)
	v.MoveTo(down)
	v.ReleaseButton(down, 0)
	if d := a.ctrl.Volume.Peek(); d < .249 || d > .251 {
		t.Fatal("right drag", d)
	}
	down.X = p.X
	v.PressButton(p, 0, 1)
	v.MoveTo(down)
	v.ReleaseButton(down, 0)
	step()
	if d := a.ctrl.Volume.Peek(); d < .249 || d > .251 || a.ctrl.Status.Peek() != status {
		t.Fatal("center drag", d)
	}
}

func TestVideoInput(t *testing.T) {
	for q, want := range map[string]string{"av12345": "av12345", "b23.tv/xYz?share=1": "b23.tv/xYz", "https://evil.example/video/BV123": "", "夏日": ""} {
		if v, ok := parseVideo(q); ok != (want != "") || v.ID != want {
			t.Fatal(q, v, ok)
		}
	}
	path := "ux_test.go"
	if v, ok := parseVideo(path); !ok || v.LocalPath != path {
		t.Fatal("local file", v)
	}
}

func TestLocalVideoSearchIsDevOnly(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.newTab()
	id := a.tabs.ActiveID.Peek()
	view := ui.NewTester(a.View, 1000, 700)
	defer view.Close()
	view.Advance(time.Second)
	if _, found := view.Find("打开本地视频…"); found != dev.Enabled() {
		t.Fatal("unexpected local file button", view.Texts())
	}
	path, err := filepath.Abs("ux_test.go")
	if err != nil {
		t.Fatal(err)
	}
	f := newFeed()
	a.search(id, f, "\""+path+"\"")
	if (a.video(a.tabs.ActiveID.Peek()).LocalPath == path) != dev.Enabled() || f.state.Peek() != nil || len(a.searchHistory.Peek()) != 0 {
		t.Fatal("unexpected local path handling", a.tabs.ActiveID.Peek(), f.state.Peek())
	}
	a.history = []tabs.VideoSnapshot{{LocalPath: path}, {BVID: "BV1"}}
	recent := a.recentSearchVideos()
	if len(recent) == 0 || (recent[0].LocalPath == path) != dev.Enabled() {
		t.Fatal("incorrect local history visibility", recent)
	}
}

func TestSearchPathAndLinkClassification(t *testing.T) {
	for _, q := range []string{`D:\私人目录\视频.mp4`, `\\nas\video\movie`, "./draft", "../movie", "/tmp/private", "file:///D:/video.mp4", "recording.mkv", "子目录/视频.webm"} {
		if !localSearchPath(q) || keyword(q) || keyword("\""+q+"\"") {
			t.Fatal("local input eligible for search or suggestions", q)
		}
	}
	for _, q := range []string{"//www.bilibili.com/video/BV17x411w7KC", "BV17x411w7KC", "av170001", "b23.tv/demo", "live.bilibili.com/42", "https://example.org/test.mp4"} {
		if localSearchPath(q) || keyword(q) {
			t.Fatal("link interpreted as a path or keyword", q)
		}
	}
	for _, q := range []string{"夏日", "Go/Java", "C++ 教程", "4K 60FPS"} {
		if !keyword(q) {
			t.Fatal("missing keyword", q)
		}
	}
}

func TestAccountPreview(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	v := ui.NewTester(a.View, 920, 580)
	defer v.Close()
	click := func(label string) {
		t.Helper()
		if err := v.Click(label); err != nil {
			t.Fatal(err, v.Texts())
		}
		v.Advance(350 * time.Millisecond)
	}
	v.Advance(time.Second)
	click("登录哔哩哔哩账号")
	v.Advance(2 * time.Second)
	click("刷新二维码")
	click("手机验证码")
	click("获取验证码")
	if _, ok := v.Find("请检查区号和手机号"); !ok {
		t.Fatal("invalid phone accepted", v.Texts())
	}
	click("手机号")
	v.Type("13800138000")
	click("获取验证码")
	click("验证码")
	v.Type("123456")
	click("登录")
	if !a.auth.Peek().IsSignedIn() {
		t.Fatal("preview login failed", v.Texts())
	}
	click("账号设置")
	click("退出登录")
	if a.auth.Peek().IsSignedIn() || a.loginOpen.Peek() {
		t.Fatal("logout failed")
	}
	if len(v.Untracked())+len(v.OwnedWrites())+len(v.StaticEffects()) != 0 {
		t.Fatal(v.Untracked(), v.OwnedWrites(), v.StaticEffects())
	}
}

func TestAuthGateOnPersonalSections(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	v := ui.NewTester(a.View, 1320, 820)
	defer v.Close()
	v.Advance(time.Second)
	gates := []struct {
		sec   tabs.BrowseSection
		title string
	}{
		{tabs.SectionDynamic, "登录后查看关注动态"},
		{tabs.SectionWatchLater, "登录后使用稍后再看"},
		{tabs.SectionFavorites, "登录后查看我的收藏"},
	}
	for _, gate := range gates {
		a.jump(gate.sec)
		v.Advance(400 * time.Millisecond)
		if _, ok := v.Find(gate.title); !ok {
			t.Fatalf("%s: missing auth gate", sections[gate.sec].title)
		}
		if _, ok := v.Find("连播动态视频"); ok {
			t.Fatal("dynamic feed shown while logged out")
		}
		if err := v.Click("立即登录"); err != nil {
			t.Fatal(err)
		}
		v.Advance(400 * time.Millisecond)
		if !a.loginOpen.Peek() {
			t.Fatalf("%s: login dialog did not open", sections[gate.sec].title)
		}
		a.loginOpen.Set(false)
		v.Advance(400 * time.Millisecond)
	}
	for _, sec := range []tabs.BrowseSection{tabs.SectionHome, tabs.SectionHot, tabs.SectionHistory, tabs.SectionSettings} {
		a.jump(sec)
		v.Advance(400 * time.Millisecond)
		for _, gate := range gates {
			if _, ok := v.Find(gate.title); ok {
				t.Fatalf("%s: unexpected auth gate", sections[sec].title)
			}
		}
	}
	if len(v.Untracked())+len(v.OwnedWrites())+len(v.StaticEffects()) != 0 {
		t.Fatal(v.Untracked(), v.OwnedWrites(), v.StaticEffects())
	}
}

func TestResponsiveVideoLists(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.previewLogin()
	v := ui.NewTester(a.View, 920, 820)
	defer v.Close()
	for _, sec := range []tabs.BrowseSection{tabs.SectionHot, tabs.SectionWatchLater} {
		a.jump(sec)
		videos := savedVideos()
		if sec == tabs.SectionHot {
			videos = nil
			for _, f := range rankedFilms() {
				videos = append(videos, f.snapshot())
			}
		}
		for i, width := range []float32{920, 1320, 1680} {
			v.Resize(width, 820)
			v.Advance(400 * time.Millisecond)
			first, ok := v.Find(videos[0].Title)
			if !ok {
				t.Fatal("first video missing")
			}
			for j := 1; j <= i+1; j++ {
				r, ok := v.Find(videos[j].Title)
				if !ok || (r.Y == first.Y) != (j <= i) {
					t.Fatalf("%s width %.0f: expected %d columns, first %v, card %d %v", sections[sec].title, width, i+1, first, j, r)
				}
			}
		}
	}
}

func TestDrawerClicksAndHover(t *testing.T) {
	cfg := store.DefaultConfig()
	cfg.Player.DrawerMode = "adaptive"
	cfg.Player.AdaptiveFallback = "overlay"
	cfg.Player.DrawerHoverReveal = true
	a := New(cfg, "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.open(catalog[0].snapshot(), true)
	id := a.tabs.ActiveID.Peek()
	v := ui.NewTester(a.View, 1320, 820)
	defer v.Close()
	step := func() { v.Advance(600 * time.Millisecond) }
	step()
	r, ok := v.Find("视频画面")
	if !ok {
		t.Fatal("missing stage")
	}
	p := r.Center()
	edge := p
	edge.X = r.X + r.W - 5
	v.MoveTo(edge)
	step()
	visible := func() bool { b, ok := v.Find("关闭抽屉"); return ok && b.Center().X < r.X+r.W }
	if !visible() || a.video(id).DrawerOpen {
		t.Fatal("hover should only preview")
	}
	v.MoveTo(p)
	step()
	if visible() {
		t.Fatal("preview stayed open")
	}
	v.MoveTo(edge)
	step()
	v.Key(0, ui.KeyD)
	v.MoveTo(p)
	step()
	if !visible() || !a.video(id).DrawerOpen {
		t.Fatal("D did not pin drawer")
	}
	status := a.ctrl.Status.Peek()
	v.ClickAt(p)
	step()
	if a.video(id).DrawerOpen || status != a.ctrl.Status.Peek() {
		t.Fatal("adaptive overlay click should only dismiss")
	}
	a.change(func(c *store.Config) { c.Player.DrawerMode = "squeeze" })
	v.Key(0, ui.KeyD)
	step()
	v.ClickAt(p)
	step()
	if !a.video(id).DrawerOpen || status == a.ctrl.Status.Peek() {
		t.Fatal("squeeze click should only toggle playback")
	}
}

func TestDrawerLayoutKeepsCenteredWhenRightPillarboxFits(t *testing.T) {
	// Portrait 9:16 video in 1600x900 stage: fitted=506.25, rightMargin=546.875 >= DrawerWidth(340).
	pose, overlay := drawerLayout(ui.Size{Width: 1600, Height: 900}, 9.0/16.0, "adaptive", "squeeze")
	if overlay || pose.X != 0 || pose.Scale != 1 {
		t.Fatalf("portrait with ample right margin: pose=%+v overlay=%v, want X=0 Scale=1 overlay=false", pose, overlay)
	}
	// Squeeze mode should also stay still when the right black bar fits the drawer.
	pose, overlay = drawerLayout(ui.Size{Width: 1600, Height: 900}, 9.0/16.0, "squeeze", "squeeze")
	if overlay || pose.X != 0 || pose.Scale != 1 {
		t.Fatalf("squeeze with ample right margin: pose=%+v overlay=%v, want X=0 Scale=1 overlay=false", pose, overlay)
	}
	// 4:3 video in 1600x900 stage: fitted=1200, rightMargin=200, total black=400 >= DrawerWidth(340).
	// Should nudge only by DrawerWidth-rightMargin (140px) without scaling.
	pose, overlay = drawerLayout(ui.Size{Width: 1600, Height: 900}, 4.0/3.0, "adaptive", "squeeze")
	wantX := -(float32(theme.DrawerWidth) - 200)
	if overlay || pose.Scale != 1 || pose.X != wantX {
		t.Fatalf("partial right margin: pose=%+v overlay=%v, want X=%g Scale=1 overlay=false", pose, overlay, wantX)
	}
	// Control bar stays centered on a wide stage where right margin already clears the drawer.
	if cp := controlsPose(1800, true, false); cp.X != 0 || cp.Scale != 1 {
		t.Fatalf("wide controlsPose = %+v, want X=0 Scale=1", cp)
	}
}

func TestControlsHideDelay(t *testing.T) {
	cfg := store.DefaultConfig()
	cfg.Player.ControlsHideSec = 1.5
	a := New(cfg, "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.open(catalog[0].snapshot(), true)
	v := ui.NewTester(a.View, 1320, 820)
	defer v.Close()
	v.Advance(time.Second)
	r, _ := v.Find("视频画面")
	v.MoveTo(r.Center())
	v.Advance(time.Second)
	if v.Cursor() == s.CursorNone {
		t.Fatal("controls hidden early")
	}
	v.Advance(time.Second)
	if v.Cursor() != s.CursorNone {
		t.Fatal("controls still visible", a.ctrl.Status.Peek())
	}
	a.change(func(c *store.Config) { c.Player.ControlsHideSec = 0 })
	v.Advance(7 * time.Second)
	if v.Cursor() == s.CursorNone {
		t.Fatal("zero delay should keep controls visible")
	}
}

func TestVerificationCallback(t *testing.T) {
	const host = "127.0.0.1:12345"
	var results []verification
	h := geetestHandler(host, "secret", bili.CaptchaChallenge{GT: "site", Token: "private", Challenge: "initial"}, func(v verification) { results = append(results, v) })
	request := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://"+host+path, strings.NewReader(body))
		r.Header.Set("Origin", "http://"+host)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	page := request("GET", "/geetest?nonce=secret", "").Body.String()
	if !strings.Contains(page, "t.verify()") || strings.Contains(page, "private") {
		t.Fatal("invalid verification page")
	}
	if request("POST", "/result?nonce=wrong", `{"status":"close"}`).Code != 403 || len(results) != 0 {
		t.Fatal("invalid nonce accepted")
	}
	request("POST", "/result?nonce=secret", `{"status":"success","data":{"geetest_challenge":"returned","geetest_validate":"value","geetest_seccode":"code"}}`)
	if len(results) != 1 || results[0].result != (bili.SMSChallengeResult{Token: "private", Challenge: "returned", Validate: "value", Seccode: "code"}) {
		t.Fatal("incorrect callback mapping", results)
	}
}
