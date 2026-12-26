package app

import (
	"strconv"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestAlphaLayout(t *testing.T) {
	a := &App{}
	if a.cardBaseWidth() != 300 || a.effectiveContentWidth(1920) != 1560 || a.dynamicColumns(1920) != 3 {
		t.Fatal("nil config defaults")
	}
	c := store.DefaultConfig()
	a.cfg = ui.NewSignalFunc(c, nil)
	var got [4]int
	view := ui.NewTester(func() {
		ui.Effect(func() {
			got = [4]int{int(a.cardBaseWidth()), int(a.effectiveContentWidth(1920)), a.cardColumns(1920), a.dynamicColumns(1920)}
		})
	}, 1920, 1080)
	defer view.Close()
	for _, tc := range []struct {
		size, width, layout string
		want                [4]int
	}{
		{"normal", "standard", "auto", [4]int{300, 1560, 5, 3}},
		{"compact", "full", "two", [4]int{246, 1920, 7, 2}},
		{"large", "narrow", "auto", [4]int{360, 1200, 3, 2}},
		{"normal", "full", "single", [4]int{300, 1920, 6, 1}},
	} {
		c.Appearance.CardSize, c.Appearance.ContentWidth, c.Appearance.DynamicLayout = tc.size, tc.width, tc.layout
		a.cfg.Set(c)
		view.Frame()
		if got != tc.want || a.dynamicColumns(650) != 1 {
			t.Fatal(tc, got)
		}
	}
}

func TestAlphaAutoFill(t *testing.T) {
	f := newFeed()
	f.state.Set(&feedData{more: true, items: []bili.VideoItem{{Title: "short"}}})
	scroll := ui.NewScrollState()
	calls := 0
	view := ui.NewTester(func() {
		watchScrollBottom(scroll, f, func() {
			calls++
			next := *f.state.Peek()
			next.page++
			f.state.Set(&next)
		})
		ui.ScrollView().TrackScroll(scroll).Style(s.Size(s.Fill)).Children(func() { ui.Box().Style(s.Height(600), s.NoShrink(true)) })
	}, 640, 480)
	defer view.Close()
	view.Advance(time.Second)
	if calls != 0 {
		t.Fatal("overflowing page appended")
	}
	view.Resize(640, 560)
	view.Frame()
	view.Advance(40 * time.Millisecond)
	if calls != 0 {
		t.Fatal("early append")
	}
	for range 6 {
		view.Advance(100 * time.Millisecond)
	}
	if calls != 3 || scroll.MaxY() != 40 {
		t.Fatal(calls, scroll.MaxY())
	}
	f.reset()
	f.state.Set(&feedData{more: true, rooms: []bili.LiveRoom{{RoomID: 1}}})
	view.Resize(640, 900)
	view.Frame()
	for range 5 {
		view.Advance(100 * time.Millisecond)
	}
	if calls != 6 || scroll.MaxY() != 0 {
		t.Fatal(calls, scroll.MaxY())
	}
}

func TestAlphaBrowseMemory(t *testing.T) {
	for _, sec := range []tabs.BrowseSection{tabs.SectionHome, tabs.SectionDynamic} {
		t.Run(string(sec), func(t *testing.T) {
			a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
			defer a.ctrl.Close()
			a.SetBili(bili.NewClient(), func(func()) {})
			defer a.stopSession()
			a.auth.Set(AuthSnapshot{Status: AuthSignedIn})
			a.jump(sec)
			f := a.feeds[sec]
			d := &feedData{}
			for i := range 36 {
				id := strconv.Itoa(i)
				if sec == tabs.SectionHome {
					d.items = append(d.items, bili.VideoItem{BVID: "BV" + id, Title: id})
				} else {
					d.posts = append(d.posts, bili.DynamicPost{ID: id, Text: "动态" + id, Author: "作者"})
				}
			}
			f.state.Set(d)
			a.dynamicFilter.Set(2)
			canceled := false
			f.cancel = func() { canceled = true }
			view := ui.NewTester(a.View, 1320, 820)
			defer view.Close()
			view.Advance(time.Second)
			scroll := a.scroll[sec]
			scroll.ScrollTo(0, 320)
			view.Advance(time.Second)
			if scroll.Y() != 320 {
				t.Fatal(scroll.Y(), scroll.MaxY())
			}
			a.jump(tabs.SectionSettings)
			view.Frame()
			wantY := float32(320)
			if sec == tabs.SectionDynamic {
				// The divider records the reading position. Reopening starts at the latest post.
				wantY = 0
			}
			if canceled || f.state.Peek() != d || a.tabs.BrowseScroll[sec] != wantY {
				t.Fatal("lost feed on unmount")
			}
			a.scroll[sec] = ui.NewScrollState()
			a.jump(sec)
			view.Frame()
			view.Advance(time.Second)
			if a.scroll[sec].Y() != wantY {
				t.Fatal("scroll after settings", a.scroll[sec].Y())
			}
			a.open(catalog[0].snapshot(), true)
			view.Frame()
			a.activate(tabs.BrowseTabID)
			view.Advance(time.Second)
			if a.scroll[sec].Y() != wantY || a.dynamicFilter.Peek() != 2 || f.state.Peek() != d {
				t.Fatal(a.scroll[sec].Y(), a.dynamicFilter.Peek())
			}
		})
	}
}

func TestAlphaRestoredVideo(t *testing.T) {
	for _, action := range []string{"button", "space", "stage"} {
		a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
		defer a.ctrl.Close()
		v := catalog[0].snapshot()
		v.PositionSec = 73
		id := a.tabs.OpenVideo(v, true)
		a.tabs.RestoreSession(a.tabs.ExportSession())
		view := ui.NewTester(a.View, 1320, 820)
		view.Advance(time.Second)
		for _, label := range []string{"继续观看", "上次看到 01:13", "继续播放"} {
			if _, ok := view.Find(label); !ok {
				t.Fatal(label, view.Texts())
			}
		}
		switch action {
		case "button":
			if err := view.Click("继续播放"); err != nil {
				t.Fatal(err)
			}
		case "space":
			view.Key(0, ui.KeySpace)
		case "stage":
			rect, ok := view.Find("视频画面")
			if !ok {
				t.Fatal("stage missing")
			}
			at := rect.Center()
			at.X = rect.X + 80
			view.ClickAt(at)
			view.Advance(400 * time.Millisecond)
		}
		view.Frame()
		if a.tabs.PlayingID.Peek() != id || a.ctrl.Source.Peek().StartAt != 73*time.Second {
			t.Fatal(a.tabs.PlayingID.Peek(), id, a.ctrl.Source.Peek())
		}
		view.Close()
	}
}

func TestAlphaRecovery(t *testing.T) {
	for _, expired := range []bool{true, false} {
		a, b, _ := batchPlayback(t)
		b.qn = 80
		b.qualities = []bili.QualityOption{{QN: 64}}
		b.stream.Set(&streamInfo{})
		if expired {
			b.loadedAt = time.Now().Add(-21 * time.Minute)
			b.videoURLs = []string{"primary", "stale"}
		}
		a.seek(17 * time.Second)
		a.ctrl.Status.Set(player.Error)
		var got int
		load := func(_ *playback, _ int, pos float64, qn int) {
			if pos != 17 {
				t.Fatal(pos)
			}
			got = qn
		}
		a.recoverStream(b, load)
		if got != 80 || !b.refreshed || b.stepDowns != 0 {
			t.Fatal(got, b.stepDowns)
		}
		b.recovering = false
		b.videoURLs = nil
		a.recoverStream(b, load)
		if got != 64 || b.stepDowns != 1 {
			t.Fatal(got, b.stepDowns)
		}
	}
}

func TestAlphaProgressAndReload(t *testing.T) {
	a, b, tr := resumePlayback(t, false, true)
	dispatch := make(chan func(), 8)
	a.post = func(fn func()) { dispatch <- fn }
	saved := 0
	a.scheduleSessionSave = func() { saved++ }
	a.change(func(c *store.Config) { c.Player.ReportHistory = false })
	a.seek(23 * time.Second)
	b.vod.lastBeat = time.Now().Add(-16 * time.Second)
	a.ctrl.Status.Set(player.Playing)
	a.heartbeat(b, false)
	if saved != 1 || a.video(b.id).PositionSec != 23 || a.lastHeartbeat != nil {
		t.Fatal(saved, a.video(b.id))
	}
	a.seek(26 * time.Second)
	a.heartbeat(b, true)
	if saved != 2 || a.video(b.id).PositionSec != 26 {
		t.Fatal("pause progress", saved, a.video(b.id))
	}
	a.seek(29 * time.Second)
	b.refreshed, b.stepDowns = true, 2
	qn := b.qn
	a.reloadActive()
	for b.stream.Peek() == nil {
		awaitDispatch(t, dispatch)()
	}
	if tr.plays.Load() != 2 || a.ctrl.Source.Peek().StartAt != 29*time.Second {
		t.Fatal(tr.plays.Load(), a.ctrl.Source.Peek())
	}
	if b.refreshed || b.stepDowns != 0 || b.qn != qn || a.video(b.id).PositionSec != 29 {
		t.Fatal(b.qn, b.stepDowns, a.video(b.id))
	}
}
