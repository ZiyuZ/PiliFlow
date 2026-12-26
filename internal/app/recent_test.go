package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo/ui"
)

func TestRecentProgressCheckpointAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	cfg := store.DefaultConfig()
	a := New(cfg, "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	flush := a.AttachSessionPersistence(path, "home")
	defer flush()
	v := tabs.VideoSnapshot{ID: "BV1", BVID: "BV1", CID: 21, PartIndex: 2, Title: "半途", DurationSec: 120, CoverURL: "https://i0.hdslb.com/a.jpg?token=temporary"}
	a.open(v, true)
	a.userPause()
	ui.Flush()
	a.seek(60 * time.Second)
	ui.Flush()
	deadline := time.Now().Add(3 * time.Second)
	for {
		s, err := store.LoadSession(path)
		if err == nil && len(s.RecentVideos) == 1 && s.RecentVideos[0].PositionSec == 60 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("missing live checkpoint: %+v, %v", s, err)
		}
		time.Sleep(25 * time.Millisecond)
	}
	a.seek(61 * time.Second)
	a.closeTab(a.tabs.PlayingID.Peek())
	flush()

	b := New(cfg, "", tabs.NewManager(), nil)
	defer b.ctrl.Close()
	defer b.AttachSessionPersistence(path, "home")()
	recent := b.recentSearchVideos()
	if len(b.tabs.Tabs.Peek()) != 1 || len(recent) != 1 {
		t.Fatalf("closed video missing from recent history: %+v", recent)
	}
	got := recent[0]
	if got.PositionSec != 61 || got.DurationSec != 120 || got.Title != v.Title || got.CID != 21 || got.PartIndex != 2 || got.CoverURL != "https://i0.hdslb.com/a.jpg" {
		t.Fatal(got)
	}
	b.newTab()
	view := ui.NewTester(b.View, 1100, 820)
	defer view.Close()
	view.Advance(time.Second)
	if r, ok := view.Find("观看进度"); !ok || r.H != 4 || r.W < 100 {
		t.Fatal("missing cover progress", r, view.Texts())
	}
}

func TestRecentProgressPrivacyAndRemoval(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	cfg := store.DefaultConfig()
	a := New(cfg, "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	flush := a.AttachSessionPersistence(path, "home")
	defer flush()
	a.selectHistoryOwner("22")
	a.auth.Set(AuthSnapshot{Status: AuthSignedIn, Account: accountInfo{UID: "22"}})
	v := tabs.VideoSnapshot{ID: "BV1", BVID: "BV1", DurationSec: 120}
	a.open(v, true)
	a.userPause()
	a.seek(60 * time.Second)
	a.remember()
	a.paused.Set(true)
	a.seek(80 * time.Second)
	flush()

	b := New(cfg, "", tabs.NewManager(), nil)
	defer b.ctrl.Close()
	save := b.AttachSessionPersistence(path, "home")
	defer save()
	if len(b.recentSearchVideos()) != 0 {
		t.Fatal("guest saw account history")
	}
	b.auth.Set(a.auth.Peek())
	b.selectHistoryOwner("22")
	if list := b.recentSearchVideos(); !b.paused.Peek() || len(list) != 1 || list[0].PositionSec != 60 {
		t.Fatal("paused history changed", list)
	}
	b.selectHistoryOwner("23")
	if len(b.history) > 0 || b.paused.Peek() {
		t.Fatal("history shared between accounts")
	}
	b.auth.Set(AuthSnapshot{Status: AuthSignedIn, Account: accountInfo{UID: "23"}})
	b.open(v, true)
	b.seek(15 * time.Second)
	b.replaceHistory(nil)
	save()
	if s, err := store.LoadSession(path); err != nil || len(s.RecentVideos) != 0 {
		t.Fatal("deleted video resurrected", s, err)
	}
}

func TestHistoryCoverProgress(t *testing.T) {
	for _, tc := range [][3]float64{{45, 90, .5}, {-1, 90, 1}, {120, 90, 1}, {5, 0, 0}, {-2, 90, 0}, {0, 90, 0}} {
		if got := watchedFraction(tc[0], tc[1]); got != float32(tc[2]) {
			t.Fatal(tc, got)
		}
	}
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	v := tabs.VideoSnapshot{ID: "BV1", BVID: "BV1", CID: 2, ViewedAt: 22, PositionSec: 30, DurationSec: 60}
	a.recordVideo(v)
	bar := a.historyBar(v, .25, 21)
	if bar() != .5 || a.historyBar(v, .25, 23)() != .25 {
		t.Fatal("newer position did not win")
	}
	v.CID++
	if a.historyBar(v, .25, 21)() != .25 {
		t.Fatal("progress leaked to a different part")
	}
	v.CID--
	v.PositionSec = 45
	id := a.tabs.OpenVideo(v, true)
	a.tabs.SetPlaying(id)
	a.updateHistory(v)
	if bar() != .5 {
		t.Fatal("unplayed tab changed the progress on the cover")
	}
	a.startedTab = id
	a.updateHistory(v)
	if bar() != .75 {
		t.Fatal("stale progress on mounted cover")
	}
}

func TestListCoverProgress(t *testing.T) {
	a, _, _ := batchPlayback(t)
	item := bili.VideoItem{BVID: "BV2", DurationSec: 120}
	bar := func(item bili.VideoItem) func() float32 {
		v, c := snapshot(item), liveCard(item)
		action := a.bindCard(&c, v)
		if action.video.PositionSec != 0 {
			t.Fatal("list progress must not change playback")
		}
		return c.Progress
	}
	get := bar(item)
	if get() != 0 {
		t.Fatal("unexpected progress")
	}
	f := a.feeds[tabs.SectionHistory]
	d := &feedData{items: []bili.VideoItem{{BVID: "BV2", CID: 8, DurationSec: 90, ProgressSec: 30, ViewedAt: 21}}}
	d.indexHistory()
	f.state.Set(d)
	if get() != float32(1.0/3) {
		t.Fatal("missing loaded history", get())
	}
	a.recordVideo(tabs.VideoSnapshot{ID: "BV2", CID: 8, DurationSec: 90, PositionSec: 45, ViewedAt: 22})
	if get() != .5 {
		t.Fatal("missing local progress on a submission without CID", get())
	}
	item.CID = 9
	if bar(item)() != 0 {
		t.Fatal("progress leaked to a different part")
	}
	item.CID, item.PlaybackPercent = 0, 37.5
	direct := bar(item)
	item.PlaybackPercent, item.ProgressSec = 0, -1
	if direct() != .375 || bar(item)() != 1 {
		t.Fatal("list position or completion lost")
	}
	a.replaceHistory(nil)
	f.reset()
	if get() != 0 {
		t.Fatal("cleared progress remained visible")
	}
	cfg := a.cfg.Peek()
	cfg.Player.Incognito = true
	a.cfg.Set(cfg)
	if direct() != 0 {
		t.Fatal("progress visible in incognito mode")
	}
}

func TestHistoryFeedCover(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	d := &feedData{items: []bili.VideoItem{{BVID: "BV1", Title: "云端记录", DurationSec: 90, ProgressSec: 45}}}
	view := ui.NewTester(func() {
		ui.Dynamic(func() {
			a.liveGrid(theme.Resolve(false), feedScope(tabs.SectionHistory), tabs.SectionHistory, d, func() float32 { return 920 }, nil)
		})
	}, 920, 600)
	defer view.Close()
	view.Advance(time.Second)
	if r, ok := view.Find("观看进度"); !ok || r.H != 4 || r.W < 100 {
		t.Fatal("missing history bar", r, view.Texts())
	}
	if len(view.Untracked())+len(view.OwnedWrites())+len(view.StaticEffects()) != 0 {
		t.Fatal(view.Untracked(), view.OwnedWrites(), view.StaticEffects())
	}
}

func TestRecentFinalWriteUsesClosedSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	var write func()
	finish := a.AttachLoadedSession(path, "home", store.SessionSnapshot{}, func(job func()) { write = job })
	a.recordVideo(tabs.VideoSnapshot{ID: "file", LocalPath: "private.mp4", DurationSec: 90, PositionSec: 60})
	a.recordVideo(tabs.VideoSnapshot{ID: "room", BVID: "BVlive", IsLive: true, DurationSec: 90, PositionSec: 60})
	a.open(tabs.VideoSnapshot{ID: "BV1", BVID: "BV1", DurationSec: 90}, true)
	a.ctrl.Seek(a.ctrl.Duration.Peek())
	finish()
	if write == nil {
		t.Fatal("missing final write")
	}
	a.history[0].PositionSec = 3
	write()
	s, err := store.LoadSession(path)
	if err != nil || len(s.RecentVideos) != 1 || s.RecentVideos[0].PositionSec != 90 {
		t.Fatal(s, err)
	}
}
