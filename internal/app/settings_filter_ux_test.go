package app

import (
	"strings"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/danmaku"
	"github.com/ZiyuZ/PiliFlow/internal/filter"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/ZiyuZ/PiliFlow/resources"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestChapterHoverLabel(t *testing.T) {
	chapters := []bili.VideoChapter{{From: 5, To: 10, Content: "开头"}, {From: 20, Content: "正文"}, {From: 50, Content: "总结"}}
	drops := []danmaku.AirdropPoint{{TriggerSec: 30, TargetSec: 65}}
	for sec, want := range map[float64]string{0: "00:00", 5: "00:05 · 开头", 10: "00:10", 27: "00:27 · 空降 → 01:05", 52: "00:52 · 总结"} {
		if got := chapterHoverLabel(sec, 100, chapters, drops); got != want {
			t.Errorf("at %g: %q", sec, got)
		}
	}
	if got := chapterHoverLabel(42, 1000, chapters, drops); got != "00:42 · 空降 → 01:05" {
		t.Fatal(got)
	}
}

func TestSelectTracksSettingsAndShowsHelp(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	view := ui.NewTester(func() {
		settingSelect(a, "主题", "跟随外部修改", []string{"日间", "夜间"}, []string{"light", "dark"}, func(c *store.Config) *string { return &c.Appearance.Theme })
	}, 560, 180)
	defer view.Close()
	c := a.cfg.Peek()
	c.Appearance.Theme = "dark"
	a.cfg.Set(c)
	view.Frame()
	if !view.HasExactText("夜间") || !view.HasExactText("跟随外部修改") {
		t.Fatal(view.Texts())
	}
}

func TestFullImageURL(t *testing.T) {
	for _, raw := range []string{"//i0.hdslb.com/p.jpg@320w.jpg", "http://i0.hdslb.com/p.jpg", "https://i0.hdslb.com/p.jpg@320w_320h.webp"} {
		if got := fullImageURL(raw); got != "https://i0.hdslb.com/p.jpg" {
			t.Fatal(got)
		}
	}
}

func TestIndependentTabPreferences(t *testing.T) {
	for _, bg := range []bool{false, true} {
		cfg := store.DefaultConfig()
		cfg.Navigation.ClickOpensInBackground = !bg
		cfg.Navigation.OpenRelatedInBackground = bg
		cfg.Navigation.OpenUserInBackground = bg
		a := New(cfg, "", tabs.NewManager(), nil)
		defer a.ctrl.Close()
		a.openUser(42, "UP", "")
		if (a.tabs.ActiveID.Peek() == tabs.BrowseTabID) != bg || len(a.tabs.Tabs.Peek()) != 2 {
			t.Fatal("user", bg)
		}
		origin := a.tabs.ActiveID.Peek()
		a.openRelated(catalog[0].snapshot())
		if (a.tabs.ActiveID.Peek() == origin) != bg || len(a.tabs.Tabs.Peek()) != 3 {
			t.Fatal("related", bg)
		}
	}
}

func TestLiquidGlassControl(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.jump(tabs.SectionSettings)
	v := ui.NewTester(a.View, 1100, 760)
	defer v.Close()
	step := func() { v.Advance(300 * time.Millisecond) }
	step()
	if _, ok := v.Find("抽屉背景不透明度"); ok {
		t.Fatal("liquid glass should only show the shared strength slider")
	}
	if err := v.Click("液态玻璃强度"); err != nil {
		t.Fatal(err)
	}
	v.Key(0, ui.KeyEnd)
	step()
	for _, m := range []ui.Material{a.overlayMaterial(false, false), a.drawerMaterial(false), a.drawerMaterial(true)} {
		if glass, ok := m.(liquidOverlay); !ok || glass.strength != 1 {
			t.Fatal("strength not applied", m)
		}
	}
	preview, ok := v.Find("播放器外观预览")
	if !ok {
		t.Fatal("missing preview")
	}
	if drawer, ok := v.Find("抽屉预览"); !ok || drawer.W <= 0 || drawer.X+drawer.W > preview.X+preview.W {
		t.Fatal("drawer must fit inside material preview", drawer, preview)
	}
	v.MoveTo(preview.Center())
	step()
	if err := v.Click("毛玻璃"); err != nil {
		t.Fatal(err)
	}
	v.Advance(55 * time.Millisecond)
	during, _ := v.Find("播放器外观预览")
	step()
	after, _ := v.Find("播放器外观预览")
	if !(after.Y < during.Y && during.Y < preview.Y) {
		t.Fatal("preview should move with the collapsing row", preview.Y, during.Y, after.Y)
	}
	if _, ok := v.Find("液态玻璃强度"); ok || a.cfg.Peek().Player.GlassStrength != 100 {
		t.Fatal("changing material must hide the control and retain the preference")
	}
	if _, ok := v.Find("抽屉背景不透明度"); !ok {
		t.Fatal("frosted glass needs drawer opacity")
	}
	if err := v.Click("液态玻璃"); err != nil {
		t.Fatal(err)
	}
	step()
	if _, ok := v.Find("液态玻璃强度"); !ok {
		t.Fatal("switching back should restore the shared slider")
	}
}

func TestDrawerPaletteMaterial(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	light := theme.ResolveDrawer("light", true)
	if light.Dark || light.Surface != s.Hex("#FFFFFF") || light.Text != s.Hex("#14171F") || !theme.ResolveDrawer("dark", false).Dark {
		t.Fatal("palette")
	}
	for _, mode := range []string{"liquid", "frosted", "plain"} {
		a.change(func(c *store.Config) { c.Player.OverlayMaterial = mode; c.Player.DrawerOpacity = .75 })
		if (a.drawerMaterial(false) == nil) != (mode == "plain") {
			t.Fatal(mode)
		}
		before := a.drawerMaterial(true)
		a.change(func(c *store.Config) { c.Player.DrawerOpacity = 1 })
		if mode == "liquid" {
			if !a.liquidDrawer() || a.drawerMaterial(true) != before {
				t.Fatal("the hidden opacity preference changed liquid glass")
			}
			continue
		}
		if a.drawerMaterial(true) != nil || drawerTint(false, 1) != light.Surface {
			t.Fatal("opaque", mode)
		}
	}
}

func TestSettingsPagesAndRules(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.jump(tabs.SectionSettings)
	v := ui.NewTester(a.View, 1320, 1050)
	defer v.Close()
	tick := func() { v.Advance(time.Second) }
	tick()
	click := func(label string) {
		t.Helper()
		if err := v.Click(label); err != nil {
			t.Fatal(err)
		}
		tick()
	}
	for i, name := range []string{"外观", "浏览与标签", "播放与画质", "交互与快捷键", "弹幕", "内容屏蔽", "账号与隐私", "第三方服务", "数据与诊断", "关于"} {
		click(name)
		if a.settingsPage.Peek() != i {
			t.Fatalf("page %s: %d", name, a.settingsPage.Peek())
		}
		if i == 1 {
			for _, want := range []string{"home", "restore"} {
				click("启动时恢复上次会话")
				if got := a.cfg.Peek().Navigation.StartupPage; got != want {
					t.Fatal(got, want)
				}
			}
		}
		if i == 5 {
			click("标题关键词黑名单输入")
			v.Type("/[/")
			tick()
			v.Key(0, ui.KeyEnter)
			tick()
			if len(a.cfg.Peek().Filter.BlockedKeywords) != 0 || !strings.Contains(strings.Join(v.Texts(), ""), "正则表达式无效") {
				t.Fatal("invalid regex", v.Texts())
			}
			v.Key(ui.Ctrl, ui.KeyA)
			v.Type("/foo/")
			tick()
			v.Key(0, ui.KeyEnter)
			tick()
			if !a.blockedIn(filter.ScopeSearch, tabs.VideoSnapshot{Title: "Foo"}) {
				t.Fatal("rule not applied", a.cfg.Peek().Filter)
			}
			click("移除/foo/")
			if a.blocked(tabs.VideoSnapshot{Title: "Foo"}) {
				t.Fatal("rule still active")
			}
		}
	}
	for _, credit := range resources.Credits() {
		if credit.LicenseText == "" {
			continue
		}
		click("查看许可证 " + credit.Name)
		if _, ok := v.Find(credit.LicenseTitle); !ok {
			t.Fatal(credit.Name)
		}
		v.Key(0, ui.KeyEscape)
		tick()
		if _, ok := v.Find("关闭许可证"); ok {
			t.Fatal("dialog still open")
		}
	}
	if len(v.Untracked())+len(v.OwnedWrites())+len(v.StaticEffects()) != 0 {
		t.Fatal(v.Untracked(), v.OwnedWrites(), v.StaticEffects())
	}
}

func TestLightboxKeys(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	v := ui.NewTester(a.View, 920, 580)
	defer v.Close()
	v.Advance(time.Second)
	a.openLightbox([]string{"", ""}, 0)
	v.Advance(time.Second)
	for _, key := range []ui.Key{ui.KeyRight, ui.KeyLeft, ui.KeyEscape} {
		v.Key(0, key)
		v.Advance(time.Second)
		state := a.imageLightbox.Peek()
		if key == ui.KeyRight && state.index != 1 || key == ui.KeyLeft && state.index != 0 || key == ui.KeyEscape && len(state.pics) != 0 {
			t.Fatal(key, state)
		}
	}
}

func TestProgressPreviewBounds(t *testing.T) {
	a, b, _ := batchPlayback(t)
	b.vod.chapters.Set([]bili.VideoChapter{{Content: "章节标题"}})
	v := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.PaddingTop(70)).Children(func() { a.controls(b.id, theme.ResolveCinema(), func() bool { return false }) })
	}, 720, 240)
	defer v.Close()
	v.Advance(time.Second)
	bar, ok := v.Find("播放进度")
	if !ok || bar.W < 100 {
		t.Fatal(bar)
	}
	for _, x := range []float32{bar.X + 2, bar.X + bar.W - 2} {
		pt := bar.Center()
		pt.X = x
		v.MoveTo(pt)
		v.Advance(100 * time.Millisecond)
		r, ok := v.Find("进度预览")
		if !ok || r.X < bar.X-1 || r.X+r.W > bar.X+bar.W+1 || r.Y+r.H > bar.Y || !strings.Contains(strings.Join(v.Texts(), ""), " · 章节标题") {
			t.Fatal(bar, r, v.Texts())
		}
	}
}

func TestCommentQuickBlock(t *testing.T) {
	a, b, _ := batchPlayback(t)
	c := bili.Comment{Author: "甲", AuthorMID: 1, RPID: 1, Content: "主评论", Replies: []bili.Comment{{Author: "乙", AuthorMID: 2, Content: "嵌套回复"}}}
	v := ui.NewTester(func() { a.thread(b.vod.commentState).commentRow(c, 0, theme.ResolveCinema()) }, 480, 540)
	defer v.Close()
	v.Advance(time.Second)
	if err := v.RightClick("嵌套回复"); err != nil {
		t.Fatal(err)
	}
	v.Advance(time.Second)
	if err := v.Click("屏蔽该评论用户"); err != nil {
		t.Fatal(err)
	}
	v.Advance(time.Second)
	if _, ok := v.Find("嵌套回复"); ok {
		t.Fatal("reply still visible")
	}
	if _, ok := v.Find("主评论"); !ok {
		t.Fatal("wrong user blocked")
	}
	if users := a.cfg.Peek().Filter.CommentBlockUsers; len(users) != 1 || users[0].MID != 2 || users[0].Name != "乙" {
		t.Fatal(users)
	}
}

func TestDynamicQuickBlockAndScopes(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	d := &feedData{posts: []bili.DynamicPost{{Author: "作者", AuthorMID: 71, Text: "动态内容"}}}
	v := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill)).Children(func() { ui.Dynamic(func() { a.dynamicPosts(theme.Light, d, 0, 1) }) })
	}, 720, 500)
	defer v.Close()
	v.Advance(time.Second)
	if err := v.RightClick("查看 作者 的空间"); err != nil {
		t.Fatal(err)
	}
	v.Advance(time.Second)
	if err := v.Click("在动态中屏蔽该 UP 主"); err != nil {
		t.Fatal(err)
	}
	v.Advance(time.Second)
	if _, ok := v.Find("动态内容"); ok || a.blocked(tabs.VideoSnapshot{AuthorMID: 71}) {
		t.Fatal("dynamic scope")
	}
	a.change(func(c *store.Config) { c.Filter.Scopes.Dynamic = false })
	v.Advance(time.Second)
	if _, ok := v.Find("动态内容"); !ok {
		t.Fatal("dynamic did not reappear")
	}
}

func TestVideoScopesAndCache(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.blockAuthor(40, "作者")
	a.blockVideo("BV1abcdefghj")
	engine := a.filterEngine()
	a.change(func(c *store.Config) { c.Player.Volume = .5 })
	if engine != a.filterEngine() {
		t.Fatal("unrelated config change recompiled rules")
	}
	a.change(func(c *store.Config) { c.Filter.Scopes.Search = false; c.Filter.Scopes.Related = false })
	for _, v := range []tabs.VideoSnapshot{{AuthorMID: 40}, {BVID: "BV1abcdefghj"}} {
		if !a.blocked(v) || !a.blockedIn(filter.ScopeHot, v) || a.blockedIn(filter.ScopeSearch, v) || a.blockedIn(filter.ScopeRelated, v) {
			t.Fatal(v)
		}
	}
}
