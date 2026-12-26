package app

import (
	"errors"
	"net/http"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo"
)

type keepAliveTransport struct {
	resumeTransport
	details atomic.Int32
}

func (tr *keepAliveTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Path == "/x/web-interface/view" {
		tr.details.Add(1)
		return batchResponse("0", `{"aid":7,"cid":12,"title":"demo","duration":60}`), nil
	}
	return tr.resumeTransport.RoundTrip(r)
}

type audioSpy struct {
	player.Backend
	enabled *bool
}

func (s audioSpy) SetAudioOnly(on bool) {
	*s.enabled = on
	s.Backend.SetAudioOnly(on)
}

type coldTestBackend struct{ *player.MockBackend }

func (b coldTestBackend) Diagnostics() player.Diagnostics {
	d := b.MockBackend.Diagnostics()
	d.BackendName, d.RenderPath = "test-engine", "test-render"
	return d
}

func TestOnlineColdSlotReady(t *testing.T) {
	t.Run("first load", func(t *testing.T) { testOnlineColdSlotReady(t, false) })
	t.Run("retry unavailable engine", func(t *testing.T) { testOnlineColdSlotReady(t, true) })
}
func testOnlineColdSlotReady(t *testing.T, failFirst bool) {
	var calls atomic.Int32
	a := New(store.DefaultConfig(), "", tabs.NewManager(), func() player.Backend {
		return player.NewPoolBackend(2, func() player.Backend {
			return player.NewNativeBackend(func() (player.Backend, error) {
				if calls.Add(1) == 1 && failFirst {
					return nil, errors.New("test engine unavailable")
				}
				return coldTestBackend{player.NewMockBackend()}, nil
			})
		})
	})
	defer a.ctrl.Close()
	defer a.endLifetime()
	dispatch := make(chan func(), 128)
	client := bili.NewClientWithTransport(new(keepAliveTransport))
	client.SetCookies(bili.AuthCookies{Buvid3: "3", Buvid4: "4", BNut: "1"})
	a.SetBili(client, func(fn func()) { dispatch <- fn })
	defer a.stopSession()
	a.open(tabs.VideoSnapshot{ID: "BV1", BVID: "BV1"}, true)
	wait := func() *playback {
		t.Helper()
		b := a.live.Peek()
		deadline := time.After(3 * time.Second)
		for b.stream.Peek() == nil {
			select {
			case f := <-dispatch:
				f()
			case <-deadline:
				t.Fatalf("stalled waiting for cold engine: pending=%v, calls=%d, diagnostics=%+v", a.coldID, calls.Load(), a.ctrl.Diag.Peek())
			}
		}
		return b
	}
	b := wait()
	want := int32(1)
	if failFirst {
		if !errors.Is(b.stream.Peek().err, player.ErrEngineUnavailable) || a.ctrl.Diag.Peek().BackendName != "" {
			t.Fatal(b.stream.Peek(), a.ctrl.Diag.Peek())
		}
		a.reloadActive()
		b = wait()
		want++
	}
	if b.stream.Peek().err != nil || calls.Load() != want || a.ctrl.Diag.Peek().RenderPath != "test-render" || !a.ctrl.HasWarmSlot(string(b.id)) {
		t.Fatal(b.stream.Peek(), calls.Load(), a.ctrl.Diag.Peek())
	}
}

func TestColdSlotDiscardAfterTabChange(t *testing.T) {
	dispatch := make(chan func(), 2)
	a := New(store.DefaultConfig(), "", tabs.NewManager(), func() player.Backend {
		return player.NewPoolBackend(1, func() player.Backend {
			return player.NewHybridBackend(nil, func() (player.Backend, error) { return player.NewMockBackend(), nil })
		})
	})
	defer a.ctrl.Close()
	defer a.endLifetime()
	a.post = func(fn func()) { dispatch <- fn }
	open := func(name string) func() {
		a.open(tabs.VideoSnapshot{ID: name, LocalPath: name}, true)
		select {
		case f := <-dispatch:
			return f
		case <-time.After(3 * time.Second):
			t.Fatal("engine not created")
			return nil
		}
	}
	first := open("first.mp4")
	second := open("second.mp4")
	second()
	first()
	if got := a.ctrl.Source.Peek().PathOrURL; got != "second.mp4" {
		t.Fatal("late slot replaced active source", got)
	}
}

func TestKeepAliveBrowse(t *testing.T) {
	for _, bg := range []bool{false, true} {
		cfg := store.DefaultConfig()
		cfg.Player.BackgroundAudioOnly = bg
		enabled := false
		a := New(cfg, "", tabs.NewManager(), func() player.Backend {
			return player.NewPoolBackend(3, func() player.Backend { return audioSpy{player.NewMockBackend(), &enabled} })
		})
		defer a.ctrl.Close()
		a.open(tabs.VideoSnapshot{ID: "local", LocalPath: "sample", DurationSec: 60}, true)
		id := a.tabs.PlayingID.Peek()
		a.ctrl.Seek(12 * time.Second)
		a.jump(tabs.SectionSettings)
		if enabled != bg || a.audioMode.Peek() || (a.ctrl.Status.Peek() == player.Playing) != bg || a.playIntent[id] != resumeOnReturn {
			t.Fatal(bg, enabled, a.ctrl.Status.Peek())
		}
		a.activate(id)
		if enabled || a.ctrl.Position.Peek() != 12*time.Second || a.ctrl.Status.Peek() != player.Playing {
			t.Fatal("resume", bg)
		}
		a.toggleVideo(id)
		a.jump(tabs.SectionHome)
		a.activate(id)
		if a.playIntent[id] != stayPaused || a.ctrl.Status.Peek() != player.Paused || enabled {
			t.Fatal("explicit pause", bg)
		}
		a.mediaCommand(mygo.MediaPlay, 0)
		if a.playIntent[id] != resumeOnReturn || a.ctrl.Status.Peek() != player.Playing {
			t.Fatal("media play")
		}
	}
}

func TestEndedVideoStaysStoppedOnReturn(t *testing.T) {
	for _, slots := range []int{1, 2} {
		cfg := store.DefaultConfig()
		cfg.Player.KeepAliveTabs = slots
		cfg.Player.BackgroundAudioOnly = false
		pool := player.NewPoolBackend(slots, nil)
		a := New(cfg, "", tabs.NewManager(), func() player.Backend { return pool })
		defer a.ctrl.Close()
		video := tabs.VideoSnapshot{ID: "finished", LocalPath: "sample", DurationSec: 60}
		a.open(video, true)
		id := a.tabs.PlayingID.Peek()
		pool.Engine().Play() // No video widget is mounted in this test.
		a.ctrl.Seek(time.Minute)
		if a.ctrl.Status.Peek() != player.Ended {
			t.Fatal("did not reach EOF", a.ctrl.Status.Peek())
		}
		a.jump(tabs.SectionHome)
		a.activate(id)
		if a.ctrl.Status.Peek() != player.Ended || a.ctrl.Position.Peek() != time.Minute {
			t.Fatal("browse return replayed video")
		}
		a.open(tabs.VideoSnapshot{ID: "other", LocalPath: "other", DurationSec: 60}, true)
		a.activate(id)
		if st := a.ctrl.Status.Peek(); (st != player.Ended && st != player.Paused) || a.ctrl.Position.Peek() != time.Minute {
			t.Fatal("tab return replayed video", slots, st, a.ctrl.Position.Peek())
		}
		a.togglePlaying()
		if a.ctrl.Status.Peek() != player.Playing || a.ctrl.Position.Peek() >= time.Second {
			t.Fatal("manual replay failed", slots, a.ctrl.Status.Peek(), a.ctrl.Position.Peek())
		}
		pool.Engine().Play()
		a.ctrl.Seek(time.Minute)
		a.playQueued(video, true)
		if a.ctrl.Status.Peek() != player.Playing || a.ctrl.Position.Peek() >= time.Second {
			t.Fatal("explicit queue replay failed", slots)
		}
	}
}

func TestSleepAndExplicitNextAcrossTabs(t *testing.T) {
	for _, slots := range []int{1, 2} {
		cfg := store.DefaultConfig()
		cfg.Player.KeepAliveTabs = slots
		pool := player.NewPoolBackend(slots, nil)
		a := New(cfg, "", tabs.NewManager(), func() player.Backend { return pool })
		defer a.ctrl.Close()
		a.open(catalog[0].snapshot(), true)
		first := a.tabs.PlayingID.Peek()
		a.ctrl.Seek(13 * time.Second)
		a.expireSleep()
		a.jump(tabs.SectionHome)
		a.activate(first)
		if a.ctrl.Status.Peek() != player.Paused || a.ctrl.Position.Peek() != 13*time.Second {
			t.Fatal("return undid sleep timer", slots)
		}
		a.open(catalog[1].snapshot(), true)
		second := a.tabs.PlayingID.Peek()
		pool.Engine().Play()
		a.ctrl.Seek(a.ctrl.Duration.Peek())
		a.activate(first)
		if a.ctrl.Status.Peek() != player.Paused {
			t.Fatal("switching videos undid sleep timer", slots)
		}
		a.next(first)
		if a.tabs.PlayingID.Peek() != second || a.ctrl.Status.Peek() != player.Playing || a.ctrl.Position.Peek() >= time.Second {
			t.Fatal("next did not restart finished tab", slots, a.ctrl.Status.Peek())
		}
		pool.Engine().Play()
		a.ctrl.Seek(a.ctrl.Duration.Peek())
		a.activate(first)
		a.activate(second)
		a.seek(9 * time.Second)
		a.userPlay()
		if a.ctrl.Position.Peek() != 9*time.Second {
			t.Fatal("manual seek after EOF was lost", slots, a.ctrl.Position.Peek())
		}
	}
}

func TestKeepAlivePool(t *testing.T) {
	tr := new(keepAliveTransport)
	cfg := store.DefaultConfig()
	cfg.Player.Incognito = true
	pool := player.NewPoolBackend(3, nil)
	a := New(cfg, filepath.Join(t.TempDir(), "config.toml"), tabs.NewManager(), func() player.Backend { return pool })
	defer a.ctrl.Close()
	defer func() { _ = a.cfgSaver.Close(a.cfg.Peek()) }()
	dispatch := make(chan func(), 128)
	client := bili.NewClientWithTransport(tr)
	client.SetCookies(bili.AuthCookies{Buvid3: "3", Buvid4: "4", BNut: "1"})
	a.SetBili(client, func(fn func()) { dispatch <- fn })
	defer a.stopSession()
	ready := func() *playback {
		t.Helper()
		b := a.live.Peek()
		for b.stream.Peek() == nil {
			awaitDispatch(t, dispatch)()
		}
		if err := b.stream.Peek().err; err != nil {
			t.Fatal(err)
		}
		return b
	}
	open := func(bvid string) *playback {
		a.open(tabs.VideoSnapshot{ID: bvid, BVID: bvid, DurationSec: 60}, true)
		return ready()
	}
	first := open("BV1")
	a.ctrl.Seek(19 * time.Second)
	second := open("BV2")
	if a.warmPlaybacks[first.id] != first || first.ctx.Err() != nil {
		t.Fatal("first not retained")
	}
	a.activate(first.id)
	if a.live.Peek() != first || a.ctrl.Position.Peek() != 19*time.Second || a.ctrl.Status.Peek() != player.Playing || tr.details.Load() != 2 || tr.plays.Load() != 2 {
		t.Fatal("warm return", tr.details.Load(), tr.plays.Load(), a.ctrl.Position.Peek(), a.ctrl.Status.Peek())
	}
	a.mediaCommand(mygo.MediaPause, 0)
	a.activate(second.id)
	a.activate(first.id)
	if a.live.Peek() != first || a.ctrl.Status.Peek() != player.Paused || a.playIntent[first.id] != stayPaused {
		t.Fatal("warm pause")
	}
	a.closeTab(second.id)
	if _, ok := a.playIntent[second.id]; ok || second.ctx.Err() == nil || a.ctrl.HasWarmSlot(string(second.id)) || len(a.warmPlaybacks) != 0 {
		t.Fatal("warm close")
	}
	a.reloadActive()
	ready()
	if tr.plays.Load() != 3 || a.ctrl.Status.Peek() != player.Paused {
		t.Fatal("reload", tr.plays.Load())
	}
	third := open("BV3")
	fourth := open("BV4")
	a.activate(first.id)
	fifth := open("BV5")
	if third.ctx.Err() == nil || fourth.ctx.Err() != nil || first.ctx.Err() != nil || pool.SlotCount() != 3 {
		t.Fatal("LRU")
	}
	a.change(func(c *store.Config) { c.Appearance.LiteMode = true })
	if pool.SlotCount() != 1 || len(a.warmPlaybacks) != 0 || len(a.warmOrder) != 0 || first.ctx.Err() == nil || fourth.ctx.Err() == nil || !a.ctrl.HasWarmSlot(string(fifth.id)) {
		t.Fatal("lite eviction")
	}

	// Opening a new cold tab must immediately clear previous video state/size so
	// the outgoing video's frame and progress never linger while loading.
	a.ctrl.Seek(12 * time.Second)
	a.open(tabs.VideoSnapshot{ID: "BV6", BVID: "BV6", Title: "BV6"}, true)
	if a.ctrl.Status.Peek() != player.Idle || a.ctrl.Position.Peek() != 0 || a.ctrl.VideoSize.Peek().Width != 0 {
		t.Fatalf("cold switch retained stale state: status=%v pos=%v size=%+v", a.ctrl.Status.Peek(), a.ctrl.Position.Peek(), a.ctrl.VideoSize.Peek())
	}
}
