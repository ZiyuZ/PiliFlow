package app

import (
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo/ui"
)

func TestDanmakuSpeed(t *testing.T) {
	for scale, want := range map[float64]float64{-1: 96, 0: 96, .2: 48, .5: 48, 1: 96, 1.25: 120, 2.5: 240, 4: 240} {
		if got := danmakuSpeed(scale); got != want {
			t.Errorf("scale %g: got %g, want %g", scale, got, want)
		}
	}
}

func TestDanmakuConstantMotion(t *testing.T) {
	speed := danmakuSpeed(1)
	for _, view := range []float32{640, 1280, 3840} {
		for _, width := range []float32{32, 480, 1024} {
			b := bullet{mode: 1, start: 2, width: width}
			b.enter(view, speed)
			if b.scrollX(2, speed) != view || b.scrollX(3, speed)-b.scrollX(5, speed) != 192 || b.scrollX(b.end, speed) != -width {
				t.Fatalf("unexpected motion for viewport %g, text %g", view, width)
			}
			x := b.scrollX(5, speed)
			b.reframe(5, speed, speed, view*2)
			if b.scrollX(5, speed) != x {
				t.Fatal("jump on expansion")
			}
			b.reframe(5, speed, speed, 320)
			if b.scrollX(6, speed) != 224 {
				t.Fatal("message did not resume at the smaller right edge")
			}
		}
	}
	for _, mode := range []int{4, 5} {
		b := bullet{mode: mode, start: 10, width: 80}
		b.enter(1920, speed)
		b.reframe(11, speed, speed*2, 640)
		if b.end != 14 {
			t.Fatal("fixed duration changed")
		}
	}
}

func TestSliderInputCommit(t *testing.T) {
	value := ui.NewSignal(1.0)
	changes := 0
	p := theme.Resolve(false)
	v := ui.NewTester(func() {
		ui.Column().Children(func() {
			w.SliderInput(p, w.SliderInputOptions{Label: "速度", Min: .5, Max: 2.5, Step: .1, Decimals: 2, Value: value.Get, OnChange: func(n float64) { changes++; value.Set(n) }})
			ui.Button("完成")
		})
	}, 400, 160)
	defer v.Close()
	typeValue := func(text string) {
		t.Helper()
		if err := v.Click("速度数值"); err != nil {
			t.Fatal(err)
		}
		v.Key(ui.Ctrl, ui.KeyA)
		v.Type(text)
	}
	typeValue("1.25")
	v.Key(0, ui.KeyEnter)
	if value.Peek() != 1.25 || changes != 1 {
		t.Fatal(value.Peek(), changes)
	}
	typeValue("9")
	if err := v.Click("完成"); err != nil {
		t.Fatal(err)
	}
	if value.Peek() != 2.5 || changes != 2 {
		t.Fatal(value.Peek(), changes)
	}
	typeValue("NaN")
	v.Key(0, ui.KeyEnter)
	if value.Peek() != 2.5 || changes != 2 {
		t.Fatal(value.Peek(), changes)
	}
	if !slices.Contains(v.Texts(), "2.5") {
		t.Fatal(v.Texts())
	}
	typeValue("-1")
	v.Key(0, ui.KeyEnter)
	if value.Peek() != .5 || changes != 3 {
		t.Fatal(value.Peek(), changes)
	}
	track, ok := v.Find("速度")
	if !ok {
		t.Fatal(v.Texts())
	}
	end := track.Center()
	end.X = track.X + track.W - 1
	v.Drag(track.Center(), end)
	if value.Peek() != 2.5 || !slices.Contains(v.Texts(), "2.5") {
		t.Fatal(value.Peek(), v.Texts())
	}
}

type dynamicTransport struct{}

func (dynamicTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	body := `{"code":0,"data":{"update_baseline":"next","offset":"more","has_more":true,"items":[{"id_str":"123"}]}}`
	if r.URL.Query().Get("offset") == "more" {
		body = `{"code":0,"data":{"update_baseline":"older","items":[{"id_str":"122"}]}}`
	}
	if strings.HasSuffix(r.URL.Path, "/update") {
		body = `{"code":0,"data":{"update_num":101}}`
	}
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestDynamicUnreadRefresh(t *testing.T) {
	old := http.DefaultTransport
	http.DefaultTransport = dynamicTransport{}
	defer func() { http.DefaultTransport = old }()
	path := filepath.Join(t.TempDir(), "session.json")
	if err := store.SaveSession(path, store.SessionSnapshot{DynamicBaseline: "prev"}); err != nil {
		t.Fatal(err)
	}
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	dispatch := make(chan func(), 3)
	a.SetBili(bili.NewClient(), func(f func()) { dispatch <- f })
	defer a.stopSession()
	flush := a.AttachSessionPersistence(path, "home")
	defer flush()
	a.auth.Set(AuthSnapshot{Status: AuthSignedIn})
	a.startDynamicPolling()
	awaitDispatch(t, dispatch)()
	if a.dynamicUnread.Peek() != 101 || a.dynamicBaseline != "prev" {
		t.Fatal(a.dynamicUnread.Peek(), a.dynamicBaseline)
	}
	a.checkDynamicUpdates(a.session)
	stale := awaitDispatch(t, dispatch)
	a.feeds[tabs.SectionHome].state.Set(&feedData{})
	v := ui.NewTester(a.View, 1320, 820)
	defer v.Close()
	v.Advance(time.Second)
	badge, ok := v.Find("99+")
	if !ok {
		t.Fatal(v.Texts())
	}
	v.ClickAt(badge.Center())
	if a.tabs.BrowseSec.Peek() != tabs.SectionDynamic {
		t.Fatal("badge blocked click")
	}

	awaitDispatch(t, dispatch)()
	stale()
	if a.dynamicUnread.Peek() != 0 || a.dynamicBaseline != "next" || len(a.feeds[tabs.SectionDynamic].state.Peek().posts) != 1 {
		t.Fatal(a.dynamicUnread.Peek(), a.dynamicBaseline)
	}
	// Refresh before the short first page auto-appends.
	v.Frame()
	if _, ok := v.Find("99+"); ok {
		t.Fatal("badge still visible")
	}
	a.dynamicUnread.Set(3)
	v.Frame()
	if err := v.Click("有 3 条新动态 · 刷新"); err != nil {
		t.Fatal(err)
	}
	awaitDispatch(t, dispatch)()
	if a.dynamicUnread.Peek() != 0 {
		t.Fatal("refresh did not clear badge")
	}
	flush()
	if snap, err := store.LoadSession(path); err != nil || snap.DynamicBaseline != "next" {
		t.Fatal(snap, err)
	}
}

func TestDynamicSeedAndPagination(t *testing.T) {
	old := http.DefaultTransport
	http.DefaultTransport = dynamicTransport{}
	defer func() { http.DefaultTransport = old }()
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	dispatch := make(chan func(), 2)
	a.SetBili(bili.NewClient(), func(f func()) { dispatch <- f })
	defer a.stopSession()
	a.auth.Set(AuthSnapshot{Status: AuthSignedIn})
	a.startDynamicPolling()
	awaitDispatch(t, dispatch)()
	f := a.feeds[tabs.SectionDynamic]
	if a.dynamicBaseline != "next" || len(f.state.Peek().posts) != 1 {
		t.Fatal("missing seed")
	}
	a.dynamicUnread.Set(6)
	a.loadFeed(tabs.SectionDynamic, 0, true)
	awaitDispatch(t, dispatch)()
	if a.dynamicBaseline != "next" || a.dynamicUnread.Peek() != 6 || len(f.state.Peek().posts) != 2 {
		t.Fatal("pagination changed baseline or unread count", f.state.Peek())
	}
}
