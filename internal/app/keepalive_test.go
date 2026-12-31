package app

import (
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo"
)

type keepAliveTransport struct {
	resumeTransport
}

func (tr *keepAliveTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Path == "/x/web-interface/view" {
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
		return player.NewNativePool(func(player.RenderOptions) (player.Backend, error) {
			if calls.Add(1) == 1 && failFirst {
				return nil, errors.New("test engine unavailable")
			}
			return coldTestBackend{player.NewMockBackend()}, nil
		})
	})
	defer a.ctrl.Close()
	defer a.endLifetime()
	dispatch := make(chan func(), 128)
	client := bili.NewClientWithTransport(new(keepAliveTransport))
	client.SetCookies(bili.AuthCookies{Buvid3: "3", Buvid4: "4", BNut: "1"})
	a.SetBili(client, func(fn func()) { dispatch <- fn })
	defer a.stopSession()
	a.open(media.Video{Identity: media.Identity{ID: "BV1", BVID: "BV1"}}, true)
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
		return player.NewNativePool(func(player.RenderOptions) (player.Backend, error) {
			return player.NewMockBackend(), nil
		})
	})
	defer a.ctrl.Close()
	defer a.endLifetime()
	a.post = func(fn func()) { dispatch <- fn }
	open := func(name string) func() {
		a.open(media.Video{Identity: media.Identity{ID: name, LocalPath: name}}, true)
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
		a.open(media.Video{Identity: media.Identity{ID: "local", LocalPath: "sample"}, Metadata: media.Metadata{DurationSec: 60}}, true)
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
		video := media.Video{Identity: media.Identity{ID: "finished", LocalPath: "sample"}, Metadata: media.Metadata{DurationSec: 60}}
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
		a.open(media.Video{Identity: media.Identity{ID: "other", LocalPath: "other"}, Metadata: media.Metadata{DurationSec: 60}}, true)
		a.activate(id)
		if slots == 1 {
			if !a.readingTab(id) || a.ctrl.HasWarmSlot(string(id)) || !a.playbackEnded(id) {
				t.Fatal("evicted video loaded before replay")
			}
		} else if st := a.ctrl.Status.Peek(); (st != player.Ended && st != player.Paused) || a.ctrl.Position.Peek() != time.Minute {
			t.Fatal("tab return replayed video", slots, st, a.ctrl.Position.Peek())
		}
		a.pressPlayButton(id)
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
