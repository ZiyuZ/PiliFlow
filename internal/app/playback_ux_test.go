package app

import (
	"fmt"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo/ui"
)

func TestBufferedEnd(t *testing.T) {
	for _, tc := range [][4]float64{{.5, 10, 100, .6}, {.95, 20, 100, 1}, {.2, 0, 100, .2}, {.2, 15, 0, .2}, {.2, math.NaN(), 40, .2}} {
		if got := bufferedEnd(tc[0], tc[1], tc[2]); got != tc[3] {
			t.Fatal(tc, got)
		}
	}
}

func TestTabOverflowAndBackgroundClose(t *testing.T) {
	for _, width := range []float32{920, 1140, 1320, 1720} {
		m := tabs.NewManager()
		a := New(store.DefaultConfig(), "", m, func() player.Backend { return player.NewPoolBackend(3, nil) })
		defer a.ctrl.Close()
		a.open(catalog[0].snapshot(), true)
		first := m.ActiveID.Peek()
		a.open(catalog[1].snapshot(), true)
		a.activate(first)
		a.userPause()
		a.seek(12 * time.Second)
		v := ui.NewTester(a.View, width, 720)
		defer v.Close()
		v.Advance(time.Second)
		old := len(a.nav.items)
		if err := v.Click("关闭" + catalog[1].title); err != nil {
			t.Fatal(err)
		}
		v.Advance(time.Second)
		if len(m.Tabs.Peek()) != 2 || len(a.nav.items) != old || m.ActiveID.Peek() != first || m.PlayingID.Peek() != first || a.ctrl.Position.Peek() != 12*time.Second || a.ctrl.Status.Peek() != player.Paused {
			t.Fatal("closed via activation", m.ActiveID.Peek(), m.PlayingID.Peek(), a.nav.items, a.ctrl.Position.Peek(), a.ctrl.Status.Peek())
		}
		for i := range 14 {
			name := fmt.Sprintf("test%d", i)
			m.OpenVideo(tabs.VideoSnapshot{ID: name, Title: name}, false)
		}
		v.Advance(time.Second)
		check := func() {
			t.Helper()
			r, _ := v.Find("视频标签")
			for i := range 14 {
				tab, ok := v.Find(fmt.Sprintf("切换到test%d", i))
				if ok && tab.X < r.X+r.W && tab.X+tab.W > r.X+r.W {
					if math.Abs(float64(r.X+r.W-tab.X-tab.W/2)) > 2 {
						t.Fatal("partial width", width, r, tab, a.strip.X())
					}
					return
				}
			}
			t.Fatal("no partial tab", width, r, a.strip.X(), a.strip.MaxX())
		}
		check()
		r, _ := v.Find("视频标签")
		v.Scroll(r.Center(), 0, 120)
		v.Advance(200 * time.Millisecond)
		v.Advance(time.Second)
		if a.strip.X() <= 0 {
			t.Fatal("wheel did not advance")
		}
		check()
		a.activate(m.Tabs.Peek()[15].ID)
		v.Advance(time.Second)
		if math.Abs(float64(a.strip.X()-a.strip.MaxX())) > 1 {
			t.Fatal("last tab not visible", a.strip.X(), a.strip.MaxX())
		}
	}
}

func TestAutoAdvanceRewindAndDisable(t *testing.T) {
	for _, mode := range []string{"off", "list", "shuffle"} {
		cfg := store.DefaultConfig()
		cfg.Player.LoopMode = mode
		m := tabs.NewManager()
		a := New(cfg, "", m, func() player.Backend { return player.NewPoolBackend(3, nil) })
		defer a.ctrl.Close()
		a.open(catalog[0].snapshot(), true)
		first := m.ActiveID.Peek()
		a.open(catalog[1].snapshot(), false)
		v := ui.NewTester(a.View, 1320, 820)
		defer v.Close()
		v.Advance(time.Second)
		a.ctrl.Seek(a.ctrl.Duration.Peek())
		for range 5 {
			v.Advance(time.Second)
		}
		if first == m.ActiveID.Peek() || !a.canUndoAdvance() {
			t.Fatal(mode, a.nav.items, a.nav.autoFrom, a.playIntent, a.ctrl.Status.Peek())
		}
		a.userPause()
		a.seek(14 * time.Second)
		a.seekStep(-1)
		if first == m.ActiveID.Peek() {
			t.Fatal("normal seek changed tabs")
		}
		switch mode {
		case "list":
			r, ok := v.Find("播放进度")
			if !ok {
				t.Fatal("missing seek bar")
			}
			v.Drag(r.Center(), ui.Point{X: r.X - 24, Y: r.Center().Y})
		case "shuffle":
			r, ok := v.Find("视频画面")
			if !ok {
				t.Fatal("missing stage")
			}
			v.Drag(r.Center(), ui.Point{X: r.X + 40, Y: r.Center().Y})
		default:
			a.seekStep(-1)
		}
		v.Advance(time.Second)
		if first != m.PlayingID.Peek() || first != m.ActiveID.Peek() || a.ctrl.Source.Peek().ID != string(first) || a.ctrl.Status.Peek() == player.Playing || !a.canGoForward() {
			t.Fatal("did not restore ended tab", a.ctrl.Source.Peek(), a.ctrl.Status.Peek())
		}
		a.change(func(c *store.Config) { c.Player.AutoPlayNext = "off" })
		a.userPlay()
		v.Advance(time.Second)
		a.ctrl.Seek(a.ctrl.Duration.Peek())
		for range 5 {
			v.Advance(time.Second)
		}
		if _, ok := v.Find("立即播放"); ok || first != m.ActiveID.Peek() {
			t.Fatal("off ignored", mode)
		}
	}
}

func TestRestartCheckpoint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	cfg := store.DefaultConfig()
	a := New(cfg, "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	stop := a.AttachSessionPersistence(path, cfg.Navigation.StartupPage)
	defer stop()
	a.settingsPage.Set(2)
	a.newTab()
	id := a.tabs.ActiveID.Peek()
	a.searchTab(id).state.Set(&feedData{query: "风景"})
	a.open(catalog[0].snapshot(), true)
	a.userPause()
	a.seek(37 * time.Second)
	ui.Flush()
	// Wait for the debounced, atomic write without forcing a shutdown flush.
	deadline := time.Now().Add(3 * time.Second)
	for {
		snap, err := store.LoadSession(path)
		if err == nil && snap.ActiveID == string(a.tabs.ActiveID.Peek()) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("missing playback checkpoint: %+v, %v", snap, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	b := New(cfg, "", tabs.NewManager(), nil)
	defer b.ctrl.Close()
	defer b.AttachSessionPersistence(path, cfg.Navigation.StartupPage)()
	if b.tabs.ActiveID.Peek() != a.tabs.ActiveID.Peek() || b.tabs.PlayingID.Peek() != "" || b.video(b.tabs.ActiveID.Peek()).PositionSec != 37 || b.settingsPage.Peek() != 2 || b.searchTab(id).input.Peek() != "风景" {
		t.Fatal(b.tabs.Tabs.Peek(), b.settingsPage.Peek(), b.searchTab(id).input.Peek())
	}
}
