package app

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo/ui"
)

func searchViewApp(t *testing.T) (*App, chan func()) {
	t.Helper()
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	dispatch := make(chan func(), 16)
	client := bili.NewClientWithTransport(batchTransport{make(chan url.Values, 16)})
	client.SetCookies(bili.AuthCookies{Buvid3: "a", Buvid4: "b", BNut: "1"})
	a.SetBili(client, func(fn func()) { dispatch <- fn })
	t.Cleanup(func() { a.stopSession(); a.ctrl.Close() })
	a.hot.Set([]string{"风光摄影", "手工制作", "吉他教学", "天文科普"})
	a.newTab()
	return a, dispatch
}

func TestSearchSuggestionsAndKeyboard(t *testing.T) {
	a, dispatch := searchViewApp(t)
	v := ui.NewTester(a.View, 920, 580)
	defer v.Close()
	step := func() { v.Advance(time.Second) }
	step()
	tab := a.searches[a.tabs.ActiveID.Peek()]
	v.Type("音")
	awaitDispatch(t, dispatch)()
	step()
	if _, ok := v.Find("音乐节"); !ok {
		t.Fatal(v.Texts())
	}
	v.Key(0, ui.KeyDown)
	v.Key(0, ui.KeyEscape)
	step()
	if _, ok := v.Find("音乐节"); ok || tab.input.Peek() != "音" {
		t.Fatal("dismiss changed query", v.Texts())
	}
	v.Type("乐")
	awaitDispatch(t, dispatch)()
	step()
	v.Key(0, ui.KeyUp)
	v.Key(0, ui.KeyEnter)
	step()
	if d := tab.state.Peek(); d == nil || d.query != "音乐节" || !slices.Equal(a.searchHistory.Peek(), []string{"音乐节"}) {
		t.Fatal(d, a.searchHistory.Peek())
	}
	late := awaitDispatch(t, dispatch)
	if err := v.Click("清除搜索"); err != nil {
		t.Fatal(err)
	}
	late()
	step()
	if tab.state.Peek() != nil || tab.input.Peek() != "" {
		t.Fatal("late result restored cleared search")
	}
	v.Type("abc")
	step()
	v.Key(ui.Ctrl, ui.KeyK)
	v.Type("av12345")
	step()
	if _, ok := v.Find("打开"); !ok || tab.input.Peek() != "av12345" {
		t.Fatal("shortcut failed", tab.input.Peek(), v.Texts())
	}
	if len(v.Untracked())+len(v.OwnedWrites())+len(v.StaticEffects()) != 0 {
		t.Fatal(v.Untracked(), v.OwnedWrites(), v.StaticEffects())
	}
}

func TestSearchHistoryDiscoveryAndPrivacy(t *testing.T) {
	a, _ := searchViewApp(t)
	a.searchHistory.Set([]string{"第一", "第二", "第三", "第四", "第五", "第六", "第七"})
	a.history = []tabs.VideoSnapshot{{ID: "one", Title: "上次看到这里", DurationSec: 160, PositionSec: 45}}
	v := ui.NewTester(a.View, 1100, 820)
	defer v.Close()
	step := func() { v.Advance(time.Second) }
	click := func(label string) {
		t.Helper()
		if err := v.Click(label); err != nil {
			t.Fatal(err)
		}
		step()
	}
	step()
	if _, ok := v.Find("第七"); ok {
		t.Fatal("history should be collapsed")
	}
	click("展开全部")
	click("删除搜索词 第七")
	if len(a.searchHistory.Peek()) != 6 {
		t.Fatal(a.searchHistory.Peek())
	}
	a.change(func(c *store.Config) { c.Player.Incognito = true })
	step()
	for _, label := range []string{"搜索历史", "最近观看", "上次看到这里"} {
		if _, ok := v.Find(label); ok {
			t.Fatal(label, v.Texts())
		}
	}
	click("天文科普")
	if d := a.searches[a.tabs.ActiveID.Peek()].state.Peek(); d == nil || d.query != "天文科普" || len(a.searchHistory.Peek()) != 6 {
		t.Fatal("trending search", d)
	}
}

func TestSearchResultsAcrossTabsAndSizes(t *testing.T) {
	a, _ := searchViewApp(t)
	id := a.tabs.ActiveID.Peek()
	tab := a.searchTab(id)
	tab.input.Set("风景")
	d := &feedData{query: "风景", page: 1, options: bili.SearchOptions{Order: "click", Duration: 2}}
	for i := range 24 {
		d.items = append(d.items, bili.VideoItem{BVID: fmt.Sprintf("BV%d", i), Title: fmt.Sprintf("风景 %d", i)})
	}
	tab.state.Set(d)
	v := ui.NewTester(a.View, 920, 580)
	defer v.Close()
	step := func() { v.Advance(time.Second) }
	step()
	for _, tc := range []struct {
		width float32
		order string
	}{{920, "排序方式"}, {1320, "最多播放"}} {
		v.Resize(tc.width, 700)
		step()
		top, _ := v.Find("视频")
		for _, label := range []string{tc.order, "时长筛选", "分区筛选", "重置筛选"} {
			r, ok := v.Find(label)
			if !ok || r.X+r.W > tc.width || r.Y < top.Y-12 || r.Y > top.Y+24 {
				t.Fatal(tc, label, r, top, v.Texts())
			}
		}
	}
	field, _ := v.Find("搜索视频或 UP 主")
	tab.scroll.ScrollTo(0, 640)
	step()
	if r, ok := v.Find("搜索视频或 UP 主"); !ok || r != field || tab.scroll.Y() < 600 {
		t.Fatal("search bar scrolled", r, field, tab.scroll.Y(), tab.scroll.MaxY())
	}
	a.newTab()
	step()
	if tab.scroll.Y() < 600 {
		t.Fatal("lost offset on unmount", tab.scroll.Y())
	}
	if err := v.Click("切换到搜索 · 风景"); err != nil {
		t.Fatal(err)
	}
	step()
	if tab.scroll.Y() < 600 || a.tabs.ActiveID.Peek() != id {
		t.Fatal("lost results position", tab.scroll.Y(), tab.scroll.MaxY())
	}
	if strings.Contains(a.tabs.ExportSession().Tabs[0].Title, "风景") {
		t.Fatal("query in session title")
	}
	tab.scroll.ScrollTo(0, 0)
	tab.state.Set(&feedData{query: "风景", options: d.options})
	step()
	if err := v.Click("清除筛选"); err != nil {
		t.Fatal(err)
	}
	if current := tab.state.Peek(); current.query != "风景" || current.options != (bili.SearchOptions{}) {
		t.Fatal(current)
	}
	a.closeTab(id)
	step()
	if a.searches[id] != nil || tab.cancel != nil {
		t.Fatal("search survived tab close")
	}
}
