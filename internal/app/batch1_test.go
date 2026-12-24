package app

import (
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type batchTransport struct{ requests chan url.Values }

func (tr batchTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	_ = r.ParseForm()
	data := "{}"
	code := "0"
	switch r.URL.Path {
	case "/x/web-interface/nav":
		data := `{"wbi_img":{"img_url":"https://i/7cd084941338484aae1ad9425b84077c.png","sub_url":"https://i/4932caff0ff746eab6f01bf08b70ac45.png"}}`
		return batchResponse("0", data), nil
	case "/x/v2/history/toview/del":
		code = "-400"
	case "/x/v2/history/shadow":
		data = "true"
	case "/x/v3/fav/folder/add":
		data = `{"id":2,"title":"新夹","attr":1}`
	case "/x/v3/fav/resource/list":
		data = `{"medias":[{"id":10,"bvid":"BV10"}],"has_more":true}`
	case "/x/web-interface/wbi/search/type":
		data = `{"num_pages":2,"result":[{"mid":42,"uname":"测试用户","bvid":"BV10","title":"测试视频"}]}`
	case "/main/suggest":
		tr.requests <- r.Form
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"code":0,"result":{"tag":[{"value":"音乐节"}]}}`))}, nil
	}
	r.Form.Set("path", r.URL.Path)
	tr.requests <- r.Form
	return batchResponse(code, data), nil
}
func batchResponse(code, data string) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"code":` + code + `,"data":` + data + `}`))}
}
func batchApp(t *testing.T) (*App, func() url.Values) {
	old := http.DefaultTransport
	tr := batchTransport{make(chan url.Values, 16)}
	http.DefaultTransport = tr
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	dispatch := make(chan func(), 16)
	c := bili.NewClient()
	c.SetCookies(bili.AuthCookies{SESSDATA: "test", BiliJCT: "csrf", Buvid3: "3", Buvid4: "4", BNut: "1"})
	a.SetBili(c, func(fn func()) { dispatch <- fn })
	a.auth.Set(AuthSnapshot{Status: AuthSignedIn})
	t.Cleanup(func() { a.stopSession(); a.ctrl.Close(); http.DefaultTransport = old })
	return a, func() url.Values {
		awaitDispatch(t, dispatch)()
		select {
		case q := <-tr.requests:
			return q
		default:
			t.Fatal("no request")
			return nil
		}
	}
}
func TestBatchLaterRollback(t *testing.T) {
	a, next := batchApp(t)
	list := []bili.VideoItem{{AID: 1, BVID: "BV1", DurationSec: 20}, {AID: 2, BVID: "BV2", DurationSec: 10}}
	f := a.feeds[tabs.SectionWatchLater]
	f.state.Set(&feedData{items: list})
	a.watchLater.Set([]tabs.VideoSnapshot{snapshot(list[0]), snapshot(list[1])})
	if sortedLater(a.watchLater.Peek(), "时长升序")[0].AID != 2 || sortedLater(a.watchLater.Peek(), "时长降序")[0].AID != 1 || a.watchLater.Peek()[0].AID != 1 {
		t.Fatal("sort mutated source")
	}
	var toast string
	a.toast = func(msg string) { toast = msg }
	a.removeLibraryItem(tabs.SectionWatchLater, snapshot(list[0]))
	if len(f.state.Peek().items) != 1 || a.watchLater.Peek()[0].AID != 2 {
		t.Fatal("removal was not optimistic")
	}
	if next().Get("aid") != "1" || len(f.state.Peek().items) != 2 || len(a.watchLater.Peek()) != 2 || toast == "" {
		t.Fatal("failed rollback")
	}
}
func TestBatchHistory(t *testing.T) {
	a, next := batchApp(t)
	a.fetchPause()
	next()
	if !a.paused.Peek() {
		t.Fatal("pause state")
	}
	a.togglePause()
	if next().Get("switch") != "false" || a.paused.Peek() {
		t.Fatal("resume")
	}
	f := a.feeds[tabs.SectionHistory]
	v := bili.VideoItem{AID: 10, BVID: "BV10"}
	f.state.Set(&feedData{items: []bili.VideoItem{v}})
	a.removeLibraryItem(tabs.SectionHistory, snapshot(v))
	if len(f.state.Peek().items) != 0 || next().Get("kid") != "archive_10" || len(f.state.Peek().items) != 0 {
		t.Fatal("delete")
	}
}
func TestBatchFolders(t *testing.T) {
	a, next := batchApp(t)
	sec := tabs.SectionFavorites
	f := a.feeds[sec]
	f.state.Set(&feedData{folderID: 1, folders: []bili.FavFolder{{ID: 1, MediaCount: 3}}})
	a.loadPage(sec, 1, false, &folderFilter{order: "view", keyword: "音乐"})
	if q := next(); q.Get("order") != "view" || q.Get("keyword") != "音乐" || !f.state.Peek().more {
		t.Fatal(q)
	}
	a.loadFeed(sec, 0, true)
	if q := next(); q.Get("pn") != "2" || q.Get("keyword") != "音乐" || q.Get("order") != "view" {
		t.Fatal(q)
	}
	a.removeLibraryItem(sec, snapshot(f.state.Peek().items[0]))
	if f.state.Peek().folders[0].MediaCount != 2 {
		t.Fatal("count")
	}
	next()
	a.saveFolder(bili.FavFolder{}, "新夹", "简介", true)
	if next().Get("privacy") != "1" || len(f.state.Peek().folders) != 2 {
		t.Fatal("create")
	}
	if next().Get("media_id") != "2" {
		t.Fatal("selection")
	}
	a.deleteFolder(2)
	if next().Get("media_ids") != "2" || len(f.state.Peek().folders) != 1 {
		t.Fatal("delete")
	}
	if next().Get("media_id") != "1" {
		t.Fatal("default folder")
	}
}
func TestBatchHistoryPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	flush := a.AttachSessionPersistence(path, "home")
	for _, q := range []string{"音乐", "科技", "游戏", "音乐"} {
		a.recordQuery(q)
	}
	a.forgetQuery("科技")
	flush()
	b := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer b.ctrl.Close()
	save := b.AttachSessionPersistence(path, "home")
	if !slices.Equal(b.searchHistory.Peek(), []string{"音乐", "游戏"}) {
		t.Fatal(b.searchHistory.Peek())
	}
	b.clearQueries()
	save()
	snap, err := store.LoadSession(path)
	if err != nil || len(snap.SearchHistory) != 0 {
		t.Fatal(snap, err)
	}
}
func TestBatchSearch(t *testing.T) {
	a, next := batchApp(t)
	f := newFeed()
	id := a.tabs.OpenNewTab()
	a.search(id, f, "音乐")
	if next().Get("keyword") != "音乐" || len(a.searchHistory.Peek()) != 1 {
		t.Fatal("keyword")
	}
	a.filterSearch(f, "音乐", false, bili.SearchOptions{Order: "click", Duration: 2, TID: 3})
	if q := next(); q.Get("order") != "click" || q.Get("duration") != "2" || q.Get("tids") != "3" || q.Get("page") != "1" {
		t.Fatal(q)
	}
	scroll := ui.NewScrollState()
	v := ui.NewTester(func() {
		ui.Column().Children(func() {
			ui.DynamicOn(f.state.Get, func(d *feedData) { a.resultView(theme.Resolve(false), f, d, func() float32 { return 780 }, scroll) })
		})
	}, 800, 600)
	defer v.Close()
	v.Advance(time.Second)
	if err := v.Click("UP 主"); err != nil {
		t.Fatal(err)
	}
	if q := next(); q.Get("search_type") != "bili_user" || !f.state.Peek().more {
		t.Fatal(q)
	}
	v.Advance(time.Second)
	if err := v.Click("测试用户"); err != nil {
		t.Fatal(err)
	}
	tab, ok := a.tabs.TabByID(a.tabs.ActiveID.Peek())
	if !ok || tab.Kind != tabs.KindUser || tab.User.MID != 42 {
		t.Fatal(tab)
	}
}
func TestBatchSuggestions(t *testing.T) {
	a, next := batchApp(t)
	stop, items, request := a.autocomplete()
	defer stop()
	request("音")
	request("音乐")
	if q := next(); q.Get("term") != "音乐" || !slices.Equal(items.Peek(), []string{"音乐节"}) {
		t.Fatal(q, items.Peek())
	}
	request("https://example.org")
	if len(items.Peek()) != 0 {
		t.Fatal("stale suggestions")
	}
}

func TestBatchLibraryDialogs(t *testing.T) {
	a, _ := batchApp(t)
	a.feeds[tabs.SectionFavorites].state.Set(&feedData{folderID: 1, folders: []bili.FavFolder{{ID: 1, Title: "默认收藏夹"}}})
	p := theme.Resolve(false)
	v := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			ui.Row().Children(func() { a.laterActions(p) })
			a.folderActions(p, ui.NewScrollState())
		})
	}, 920, 630)
	defer v.Close()
	for _, label := range []string{"清空", "新建收藏夹"} {
		v.Advance(time.Second)
		if err := v.Click(label); err != nil {
			t.Fatal(err)
		}
		v.Advance(time.Second)
		if err := v.Click("取消"); err != nil {
			t.Fatal(label, err)
		}
		if a.libraryBusy.Peek() {
			t.Fatal("cancel wrote changes")
		}
	}
}
func TestBatchWatchRowClick(t *testing.T) {
	a, next := batchApp(t)
	item := bili.VideoItem{AID: 12, BVID: "BV12", Title: "稍后视频"}
	a.feeds[tabs.SectionWatchLater].state.Set(&feedData{items: []bili.VideoItem{item}})
	a.watchLater.Set([]tabs.VideoSnapshot{snapshot(item)})
	v := ui.NewTester(func() { a.videoRow(theme.Resolve(false), tabs.SectionWatchLater, 0, snapshot(item), liveCard(item)) }, 720, 260)
	defer v.Close()
	v.Advance(time.Second)
	if err := v.Click("移出稍后再看"); err != nil {
		t.Fatal(err)
	}
	if len(a.watchLater.Peek()) != 0 || a.tabs.ActiveID.Peek() != tabs.BrowseTabID {
		t.Fatal("row click leaked")
	}
	next()
}
