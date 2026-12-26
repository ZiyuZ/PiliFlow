package app

import (
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/netimage"
)

type articleTransport struct{}

func (articleTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	switch r.URL.Path {
	case "/x/polymer/web-dynamic/v1/feed/all":
		var items []string
		for i := 6; i <= 20; i++ {
			items = append(items, fmt.Sprintf(`{"id_str":"%d","type":"DYNAMIC_TYPE_WORD","modules":{"module_author":{"name":"创作者 %02d","pub_time":"今天"},"module_dynamic":{"desc":{"text":"沿海边的小路一直向北走。"}}}}`, i, i))
		}
		return batchResponse("0", `{"items":[`+strings.Join(items, ",")+`]}`), nil
	case "/x/web-interface/nav":
		return batchTransport{}.RoundTrip(r)
	case "/x/article/view":
		return batchResponse("0", `{"title":"山海之间，沿着海岸线的一天","author":{"name":"青屿笔记"},"publish_time":1735689600,"content":"<h2>清晨的渡口</h2><p>第一班船还没有靠岸，卖早点的小车已经沿着防波堤排开。远处的雾很薄，灯塔顶上还能看见一圈暖黄色的光。</p><blockquote>潮水退去的时候，礁石露出一排小小的水洼。</blockquote><p>我们沿海边的小路一直向北走，到下一个村子恰好是正午。</p><img data-src='//i0.hdslb.com/bfs/test/piliflow-reader-fixture.jpg'>"}`), nil
	}
	return batchResponse("-400", "{}"), nil
}
func TestReaderNavigation(t *testing.T) {
	a, _, post := playbackWithClient(t, bili.NewClientWithTransport(articleTransport{}))
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_ = png.Encode(w, image.NewRGBA(image.Rect(0, 0, 500, 180)))
	}))
	defer server.Close()
	a.imageClient = fixtureClient(server)
	netimage.SetClient(a.imageClient)
	defer netimage.SetClient(nil)
	a.bili.SetCookies(bili.AuthCookies{Buvid3: "3", Buvid4: "4", BNut: "1"})
	under := ui.NewScrollState()
	v := ui.NewTester(func() {
		ui.Column().Style(s.Size(s.Fill)).Children(func() {
			a.topButton(theme.Light, under)
			ui.ScrollView().TrackScroll(under).Style(s.Height(0), s.Grow(1)).Children(func() { ui.Box().Style(s.Height(3000), s.NoShrink(true)) })
		})
		a.articleDialog(theme.Light)
		a.lightboxDialog(theme.Light)
	}, 960, 780)
	defer v.Close()
	step := func() { v.Advance(300 * time.Millisecond) }
	step()
	under.ScrollTo(0, 870)
	step()
	a.openTarget(bili.LinkTarget{ArticleID: 123})
	step()
	awaitDispatch(t, post)()
	step()
	if !v.HasExactText("清晨的渡口") {
		t.Fatal(v.Texts())
	}
	// Without size metadata the bitmap must replace the placeholder ratio.
	deadline := time.Now().Add(4 * time.Second)
	for {
		box, ok := v.Find("查看文章配图 1")
		if ok && box.H > 0 && box.W/box.H > 2.7 && box.W/box.H < 2.9 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("image size not resolved", box, v.Texts())
		}
		time.Sleep(10 * time.Millisecond)
		v.Advance(16 * time.Millisecond)
	}
	v.Resize(960, 360)
	step()
	title, found := v.Find("山海之间，沿着海岸线的一天")
	if !found {
		t.Fatal("no article title")
	}
	v.Scroll(ui.Point{X: 410, Y: 240}, 0, 520)
	step()
	if b, ok := v.Find("回到顶部"); !ok || b.X < 300 {
		t.Fatal("article return missing", b, v.Texts())
	}
	v.Key(0, ui.KeyHome)
	step()
	if b, ok := v.Find("山海之间，沿着海岸线的一天"); !ok || b.Y != title.Y || under.Y() != 870 {
		t.Fatal("wrong scroll target", title, b, under.Y(), v.Texts())
	}
	v.Resize(960, 780)
	step()
	if err := v.Click("增大字号"); err != nil {
		t.Fatal(err)
	}
	step()
	if err := v.Click("查看文章配图 1"); err != nil {
		t.Fatal(err)
	}
	step()
	if _, ok := v.Find("关闭图片"); !ok {
		t.Fatal("image viewer missing", v.Texts())
	}
	v.Key(0, ui.KeyEscape)
	step()
	if !v.HasExactText("清晨的渡口") || len(a.imageLightbox.Peek().pics) != 0 {
		t.Fatal("lost reader after closing photo", v.Texts())
	}
	v.Key(0, ui.KeyEscape)
	step()
	if a.article.Peek() != (bili.LinkTarget{}) {
		t.Fatal("reader failed to close")
	}
	a.openTarget(bili.LinkTarget{ArticleID: 124})
	step()
	late := awaitDispatch(t, post)
	v.Key(0, ui.KeyEscape)
	step()
	late()
	step()
	if v.HasExactText("清晨的渡口") {
		t.Fatal("response after close")
	}
}

func TestDynamicParagraph(t *testing.T) {
	v := ui.NewTester(func() {
		ui.Column().Children(func() {
			dynamicParagraph(strings.Repeat("正文\n", 10), theme.Light, false)
			dynamicParagraph("短引用", theme.Light, true)
		})
	}, 500, 540)
	defer v.Close()
	step := func() { v.Advance(150 * time.Millisecond) }
	step()
	before, _ := v.Find("短引用")
	if err := v.Click("展开全文"); err != nil {
		t.Fatal(err, v.Texts())
	}
	step()
	after, _ := v.Find("短引用")
	if after.Y <= before.Y {
		t.Fatal(before, after)
	}
	if err := v.Click("收起全文"); err != nil {
		t.Fatal(err)
	}
	step()
	if end, _ := v.Find("短引用"); end.Y != before.Y {
		t.Fatal(before, end)
	}
}

func TestWaterfallReadingReturn(t *testing.T) {
	for _, width := range []float32{1120, 1500} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a, _, _ := playbackWithClient(t, bili.NewClientWithTransport(articleTransport{}))
			a.auth.Set(AuthSnapshot{Status: AuthSignedIn, Account: accountInfo{UID: "88"}})
			a.social.groups.Set(&result[bili.FollowGroup]{})
			d := &feedData{}
			for i := range 40 {
				d.posts = append(d.posts, bili.DynamicPost{ID: fmt.Sprint(i + 1), Author: "作者", Text: strings.Repeat("动态内容。\n", 5+i%2)})
			}
			a.feeds[tabs.SectionDynamic].state.Set(d)
			a.feeds[tabs.SectionHome].state.Set(&feedData{})
			scope := a.readingScope(0)
			// A first visit establishes the initial checkpoint.
			a.tabs.BrowseScroll[tabs.SectionDynamic] = 620
			a.jump(tabs.SectionDynamic)
			v := ui.NewTester(a.View, width, 800)
			defer v.Close()
			step := func() { v.Advance(time.Second) }
			step()
			scroll := a.scroll[tabs.SectionDynamic]
			if _, ok := v.Find("上次阅读分割线"); ok || scroll.Y() != 0 {
				t.Fatal("first row should have no divider or restored offset")
			}
			if _, ok := v.Find("回到上次阅读"); ok {
				t.Fatal("redundant first-row jump")
			}
			cols := a.dynamicColumns(width - theme.RailWidth - 2*theme.PagePadX)
			row := a.activeReading.cards[fmt.Sprint(6*cols+1)].Bounds()
			scroll.ScrollTo(0, row.Y-a.activeReading.viewport.Bounds().Y+114)
			if cols == 3 {
				v.Advance(80 * time.Millisecond) // Leave before the idle checkpoint.
			} else {
				step()
			}
			id := a.activeReading.visibleCard()
			if id == "" || id == "1" {
				t.Fatal("missing scroll target", id)
			}
			revisit := func(want string) {
				t.Helper()
				a.jump(tabs.SectionHome)
				step()
				a.jump(tabs.SectionDynamic)
				step()
				r := a.activeReading
				if scroll.Y() != 0 || r.seeking.Peek() || r.anchor.Peek() != want {
					t.Fatalf("expected latest posts and boundary %s, got scroll %v, boundary %s", want, scroll.Y(), r.anchor.Peek())
				}
			}
			revisit(id)
			line, ok := v.Find("上次阅读分割线")
			if !ok || line.Y <= a.activeReading.viewport.Bounds().Y+100 {
				t.Fatal("missing in-flow divider", line)
			}
			scroll.ScrollTo(0, 90)
			step()
			v.Key(0, ui.KeyHome)
			step()
			if a.lastDynamic(scope) != id || a.activeReading.anchor.Peek() != id {
				t.Fatal("small scroll or return to top moved the boundary")
			}
			scroll.ScrollTo(0, 620)
			step()
			revisit(id)
			if a.lastDynamic(scope) != id {
				t.Fatal("unseen divider advanced on navigation")
			}
			line, _ = v.Find("上次阅读分割线")
			scroll.ScrollTo(0, line.Y-a.activeReading.viewport.Bounds().Y-150)
			step()
			if a.lastDynamic(scope) != "1" || a.activeReading.anchor.Peek() != id {
				t.Fatal("seeing the divider must advance only the next visit", a.lastDynamic(scope), a.activeReading.anchor.Peek())
			}
			before, _ := v.Find("上次阅读分割线")
			v.Advance(time.Hour)
			if after, ok := v.Find("上次阅读分割线"); !ok || after != before {
				t.Fatal("divider moved during the visit", before, after)
			}
			v.Key(0, ui.KeyHome)
			step()
			if _, ok := v.Find("上次阅读分割线"); !ok {
				t.Fatal("returning to the top removed the divider")
			}
			revisit("1")
			if _, ok := v.Find("上次阅读分割线"); ok {
				t.Fatal("completed divider survived next visit")
			}
			if _, ok := v.Find("回到上次阅读"); ok {
				t.Fatal("completed divider still has a jump button")
			}
		})
	}
}

func TestDynamicReadingPosition(t *testing.T) {
	a, _, dispatch := playbackWithClient(t, bili.NewClientWithTransport(articleTransport{}))
	path := filepath.Join(t.TempDir(), "session.json")
	flush := a.AttachSessionPersistence(path, "home")
	a.auth.Set(AuthSnapshot{Status: AuthSignedIn, Account: accountInfo{UID: "88"}})
	a.social.groups.Set(&result[bili.FollowGroup]{})
	scroll := ui.NewScrollState()
	a.scroll[tabs.SectionDynamic] = scroll
	f := a.feeds[tabs.SectionDynamic]
	d := &feedData{more: true, offset: "page2"}
	for i := 1; i <= 5; i++ {
		d.posts = append(d.posts, bili.DynamicPost{ID: fmt.Sprint(i), Author: fmt.Sprintf("创作者 %02d", i), TimeLabel: "今天", Text: strings.Repeat("沿海边的小路一直向北走。", 2), Likes: 13})
	}
	f.state.Set(d)
	scope := a.readingScope(0)
	a.saveDynamic(scope, "6")
	v := ui.NewTester(func() { a.dynamicFeed(theme.Light, scroll) }, 794, 614)
	defer v.Close()
	step := func() { v.Advance(time.Second) }
	step()
	if a.lastDynamic(scope) != "6" {
		t.Fatal("opening the feed erased the checkpoint")
	}
	if err := v.Click("回到上次阅读"); err != nil {
		t.Fatal(err, v.Texts())
	}
	step()
	if !f.state.Peek().loadingMore {
		t.Fatal("missing next page request")
	}
	awaitDispatch(t, dispatch)()
	step()
	d = f.state.Peek()
	if len(d.posts) != 20 {
		t.Fatal(d.errText, len(d.posts))
	}
	mark, ok := v.Find("上次看到这里")
	if !ok || mark.Y < 0 || mark.Y > 210 || scroll.Y() <= 100 {
		t.Fatal(mark, scroll.Y(), v.Texts())
	}
	for _, tc := range []struct {
		width float32
		cols  int
	}{{1040, 2}, {1400, 3}} {
		v.Resize(tc.width, 700)
		step()
		if err := v.Click("回到上次阅读"); err != nil {
			t.Fatal(err)
		}
		step()
		line, ok := v.Find("上次阅读分割线")
		r := a.activeReading
		first := r.cards["6"].Bounds()
		last := r.cards[fmt.Sprint(5+tc.cols)].Bounds()
		if !ok || line.Y < r.viewport.Bounds().Y || line.Y > r.viewport.Bounds().Y+20 ||
			line.X != first.X || line.X+line.W < last.X+last.W-1 || last.X <= first.X ||
			first.Y != last.Y || first.Y < line.Y+line.H {
			t.Fatalf("%d columns: divider %v, first %v, last %v", tc.cols, line, first, last)
		}
		for i := 1; i <= 5; i++ {
			if b := r.cards[fmt.Sprint(i)].Bounds(); b.Y+b.H > line.Y {
				t.Fatalf("card %d crosses divider: %v, %v", i, b, line)
			}
		}
	}
	scroll.ScrollTo(0, scroll.MaxY())
	step()
	if a.lastDynamic(scope) != "1" || a.activeReading.anchor.Peek() != "6" {
		t.Fatal("scrolling past the line overwrote the next boundary")
	}
	refresh := func(result *feedData) {
		scroll.ScrollTo(0, 0)
		f.state.Set(&feedData{loading: true})
		step()
		f.state.Set(result)
		step()
	}
	refresh(&feedData{errText: "failed"})
	if a.activeReading.anchor.Peek() != "6" {
		t.Fatal("failed refresh changed the visit")
	}
	refresh(d)
	if _, ok := v.Find("上次阅读分割线"); ok || a.activeReading.anchor.Peek() != "1" {
		t.Fatal("same feed should not show a divider after refresh")
	}
	updated := *d
	for i := 1; i <= 15; i++ {
		updated.posts = append([]bili.DynamicPost{{ID: fmt.Sprintf("new%d", i), Author: "作者", Text: "新动态"}}, updated.posts...)
	}
	refresh(&updated)
	if _, ok := v.Find("上次阅读分割线"); !ok || a.activeReading.anchor.Peek() != "1" {
		t.Fatal("new posts should be separated from the previous first post")
	}
	refresh(&updated)
	if a.activeReading.anchor.Peek() != "1" {
		t.Fatal("refresh discarded unseen boundary")
	}
	a.dynamicFilter.Set(1)
	step()
	if _, ok := v.Find("上次看到这里"); ok {
		t.Fatal("filter leaked mark")
	}
	a.dynamicFilter.Set(0)
	step()
	if _, ok := v.Find("上次看到这里"); !ok {
		t.Fatal("did not restore mark")
	}
	latest := a.lastDynamic(scope)
	a.change(func(c *store.Config) { c.Player.Incognito = true })
	step()
	if _, ok := v.Find("回到上次阅读"); ok {
		t.Fatal("private position visible")
	}
	scroll.ScrollTo(0, scroll.MaxY()/2)
	step()
	if a.lastDynamic(scope) != latest {
		t.Fatal("incognito updated checkpoint")
	}
	a.change(func(c *store.Config) { c.Player.Incognito = false })
	flush()
	snap, err := store.LoadSession(path)
	if err != nil || len(snap.DynamicMarks) != 1 || snap.DynamicMarks[0].ID != latest {
		t.Fatal(snap.DynamicMarks, err)
	}
}
