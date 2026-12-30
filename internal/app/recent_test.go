package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo/ui"
)

func TestRecentProgressAfterRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	cfg := store.DefaultConfig()
	a := New(cfg, "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	flush := a.AttachSessionPersistence(path, "home")
	defer flush()
	v := media.Video{Identity: media.Identity{ID: "BV1", BVID: "BV1", CID: 21, PartIndex: 2}, Metadata: media.Metadata{Title: "半途", DurationSec: 120, CoverURL: "https://i0.hdslb.com/a.jpg?token=temporary"}}
	a.open(v, true)
	a.userPause()
	ui.Flush()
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
	v := media.Video{Identity: media.Identity{ID: "BV1", BVID: "BV1"}, Metadata: media.Metadata{DurationSec: 120}}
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

func TestRecentFinalWriteUsesClosedSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	var write func()
	finish := a.AttachLoadedSession(path, "home", store.SessionSnapshot{}, func(job func()) { write = job })
	a.recordVideo(media.Video{Identity: media.Identity{ID: "file", LocalPath: "private.mp4"}, Metadata: media.Metadata{DurationSec: 90}, Progress: media.Progress{PositionSec: 60}})
	a.recordVideo(media.Video{Identity: media.Identity{ID: "room", BVID: "BVlive", IsLive: true}, Metadata: media.Metadata{DurationSec: 90}, Progress: media.Progress{PositionSec: 60}})
	a.open(media.Video{Identity: media.Identity{ID: "BV1", BVID: "BV1"}, Metadata: media.Metadata{DurationSec: 90}}, true)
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
