package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo/ui"
)

func (a *App) AttachSessionPersistence(path, startupPage string) func() {
	snap, path, notice := store.LoadForStartup(path, store.LoadSession)
	a.SetStartupNotices(notice)
	return a.AttachLoadedSession(path, startupPage, snap, nil)
}

func attachManager(t *testing.T, mgr *tabs.Manager, path string) func() {
	a := New(store.DefaultConfig(), "", mgr, nil)
	t.Cleanup(func() { a.ctrl.Close() })
	return a.AttachSessionPersistence(path, "restore")
}

func TestAttachRestoresAndPersistsSession(t *testing.T) {
	dir := t.TempDir()
	sessionPath := filepath.Join(dir, "session.json")

	m := tabs.NewManager()
	m.JumpToBrowse(tabs.SectionFavorites)
	m.BrowseScroll[tabs.SectionFavorites] = 77
	id := m.OpenVideo(tabs.VideoSnapshot{
		ID: "v1", BVID: "BV1TEST", CID: 10, Title: "测试视频", Author: "UP",
		PositionSec: 12.5, DrawerOpen: true, DrawerTab: tabs.DrawerTabEpisodes,
	}, true)

	cleanup := attachManager(t, m, sessionPath)
	if m.ActiveID.Get() != id || m.BrowseSec.Get() != tabs.SectionFavorites || len(m.Tabs.Get()) != 2 {
		t.Fatal("missing session file must leave the live manager untouched")
	}
	cleanup()

	stored, err := store.LoadSession(sessionPath)
	if err != nil {
		t.Fatal(err)
	}
	if stored.ActiveID != string(id) || stored.BrowseSection != string(tabs.SectionFavorites) ||
		len(stored.Tabs) != 1 || stored.Tabs[0].Video == nil ||
		stored.Tabs[0].Video.PositionSec != 12.5 || !stored.Tabs[0].Video.DrawerOpen ||
		stored.Tabs[0].Video.DrawerTab != string(tabs.DrawerTabEpisodes) || stored.BrowseScroll["favorites"] != 77 {
		t.Fatalf("persisted snapshot lost state: %+v", stored)
	}

	// A fresh manager in a new process restores the session without resuming playback.
	restored := tabs.NewManager()
	cleanupRestored := attachManager(t, restored, sessionPath)
	defer cleanupRestored()

	if restored.ActiveID.Get() != id || restored.BrowseSec.Get() != tabs.SectionFavorites ||
		restored.BrowseScroll[tabs.SectionFavorites] != 77 || restored.PlayingID.Get() != "" {
		t.Fatal("restored manager lost active tab, section, scroll or auto-played")
	}
	tab, ok := restored.TabByID(id)
	if !ok || tab.Video == nil || tab.Video.PositionSec != 12.5 || !tab.Video.DrawerOpen ||
		tab.Video.DrawerTab != tabs.DrawerTabEpisodes || tab.Video.Title != "测试视频" {
		t.Fatalf("restored tab lost video state: %+v", tab)
	}
}

func TestSessionDebounceAndCleanupFlush(t *testing.T) {
	dir := t.TempDir()
	sessionPath := filepath.Join(dir, "session.json")

	m := tabs.NewManager()
	cleanup := attachManager(t, m, sessionPath)
	defer cleanup()

	id := m.OpenVideo(tabs.VideoSnapshot{ID: "v1", Title: "Debounce"}, true)
	m.UpdateVideo(id, func(v *tabs.VideoSnapshot) {
		v.PositionSec = 33
		v.DrawerOpen = true
		v.DrawerTab = tabs.DrawerTabRelated
	})
	ui.Flush()

	if _, err := os.Stat(sessionPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("debounced save wrote immediately: %v", err)
	}

	time.Sleep(300*time.Millisecond + 150*time.Millisecond)
	snap, err := store.LoadSession(sessionPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Tabs) != 1 || snap.Tabs[0].Video == nil || snap.Tabs[0].Video.PositionSec != 33 ||
		!snap.Tabs[0].Video.DrawerOpen || snap.Tabs[0].Video.DrawerTab != string(tabs.DrawerTabRelated) {
		t.Fatalf("debounced snapshot missing latest state: %+v", snap)
	}

	// A change still inside the debounce window must be flushed by cleanup.
	m.UpdateVideo(id, func(v *tabs.VideoSnapshot) { v.PositionSec = 99 })
	ui.Flush()
	cleanup()

	final, err := store.LoadSession(sessionPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(final.Tabs) != 1 || final.Tabs[0].Video == nil || final.Tabs[0].Video.PositionSec != 99 {
		t.Fatalf("cleanup did not flush pending snapshot: %+v", final)
	}
}

func TestAttachIgnoresCorruptSession(t *testing.T) {
	dir := t.TempDir()
	sessionPath := filepath.Join(dir, "session.json")
	if err := os.WriteFile(sessionPath, []byte("{not-json"), 0600); err != nil {
		t.Fatal(err)
	}
	m := tabs.NewManager()
	id := m.OpenVideo(tabs.VideoSnapshot{ID: "keep", Title: "Keep"}, true)
	cleanup := attachManager(t, m, sessionPath)
	defer cleanup()

	if m.ActiveID.Get() != id || len(m.Tabs.Get()) != 2 {
		t.Fatal("corrupt session file overwrote live state")
	}
	if data, err := os.ReadFile(sessionPath + ".bak"); err != nil || string(data) != "{not-json" {
		t.Fatal("missing session backup", err)
	}
}
