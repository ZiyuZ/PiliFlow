package app

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type preloadSpy struct {
	player.Backend
	loads  *atomic.Int32
	closed chan struct{}
}

func (b *preloadSpy) Load(src player.MediaSource) error {
	b.loads.Add(1)
	return b.Backend.Load(src)
}

func (b *preloadSpy) Close() error {
	close(b.closed)
	return b.Backend.Close()
}

func TestCountdownPreload(t *testing.T) {
	var loads atomic.Int32
	created := make(chan *preloadSpy, 8)
	pool := player.NewPoolBackend(3, func() player.Backend {
		b := &preloadSpy{player.NewMockBackend(), &loads, make(chan struct{})}
		created <- b
		return b
	})
	cfg := store.DefaultConfig()
	cfg.Player.AutoResume = true
	a := New(cfg, "", tabs.NewManager(), func() player.Backend { return pool })
	defer a.ctrl.Close()
	defer a.endLifetime()
	tr := new(keepAliveTransport)
	client := bili.NewClientWithTransport(tr)
	client.SetCookies(bili.AuthCookies{Buvid3: "3", Buvid4: "4", BNut: "1"})
	queue := make(chan func(), 64)
	a.SetBili(client, func(fn func()) { queue <- fn })
	defer a.stopSession()
	a.open(tabs.VideoSnapshot{ID: "local", LocalPath: "sample", DurationSec: 60}, true)
	<-created
	id := a.tabs.PlayingID.Peek()
	to := a.tabs.OpenVideo(tabs.VideoSnapshot{ID: "BV1", BVID: "BV1"}, false)
	view := ui.NewTester(func() {
		a.upNext(id, theme.ResolveCinema(), func() s.Transform { return s.Transform{Scale: 1} })
	}, 1200, 720)
	defer view.Close()
	view.Advance(time.Second)
	end := func() *preloadSpy {
		t.Helper()
		pool.Engine().Play()
		a.ctrl.Seek(time.Minute)
		view.Advance(100 * time.Millisecond)
		select {
		case b := <-created:
			deadline := time.Now().Add(time.Second)
			for b.Engine().Duration() == 0 && time.Now().Before(deadline) {
				time.Sleep(time.Millisecond)
			}
			if a.tabs.PlayingID.Peek() != id || a.ctrl.Status.Peek() != player.Ended || a.live.Peek() != nil {
				t.Fatal("preload changed playing tab")
			}
			return b
		case <-time.After(2 * time.Second):
			t.Fatal("countdown did not start preload", a.ctrl.Status.Peek())
			return nil
		}
	}
	first := end()
	if err := view.Click("取消"); err != nil {
		t.Fatal(err)
	}
	view.Advance(100 * time.Millisecond)
	select {
	case <-first.closed:
	case <-time.After(time.Second):
		t.Fatal("cancelled load was not released")
	}
	a.ctrl.Play()
	view.Advance(100 * time.Millisecond)
	next := end()
	for range 3 {
		view.Advance(time.Second)
	}
	if a.tabs.PlayingID.Peek() != to || !healthyVOD(a.live.Peek()) || loads.Load() != 3 || tr.plays.Load() != 2 || tr.details.Load() != 2 {
		t.Fatalf("handoff reloaded or failed: tab %v, loads %v, stream requests %v, detail requests %v", a.tabs.PlayingID.Peek(), loads.Load(), tr.plays.Load(), tr.details.Load())
	}
	if a.ctrl.Position.Peek() != 18*time.Second {
		t.Fatal("cloud resume lost", a.ctrl.Position.Peek())
	}
	select {
	case <-next.closed:
		t.Fatal("prepared engine released on handoff")
	default:
	}
}

func TestUpNextClearance(t *testing.T) {
	bar := ui.Size{Width: 740, Height: 94}
	if upNextPose(1600, bar, false, false).Y != 0 || upNextPose(1220, bar, false, false).Y != -106 || upNextPose(1600, bar, true, true).Y >= 0 || upNextPose(2600, bar, true, true).Y != 0 {
		t.Fatal("unexpected countdown clearance")
	}
}

func TestUpNextResizesWithPlayer(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.open(catalog[0].snapshot(), true)
	a.open(catalog[1].snapshot(), false)
	v := ui.NewTester(a.View, 1800, 840)
	defer v.Close()
	v.Advance(time.Second)
	a.ctrl.Seek(a.ctrl.Duration.Peek())
	v.Advance(500 * time.Millisecond)
	check := func(wide bool) {
		t.Helper()
		panel, found := v.Find("即将播放")
		bar, visible := v.Find("播放控制栏")
		gap := panel.X - (bar.X + bar.W)
		if !found || !visible || wide && (gap < 11 || panel.Y+panel.H != bar.Y+bar.H) || !wide && panel.Y+panel.H > bar.Y-11 {
			t.Fatalf("wide %t: panel %+v controls %+v", wide, panel, bar)
		}
	}
	check(true)
	v.Resize(1150, 840)
	v.Advance(600 * time.Millisecond)
	check(false)
}
