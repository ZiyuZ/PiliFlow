//go:build !release

package dev

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo/ui"
)

func TestAttachRestoresAndPersistsSession(t *testing.T) {
	dir := t.TempDir()
	sessionPath := filepath.Join(dir, "dev-session.json")
	tokensPath := filepath.Join(dir, "missing-tokens.toml")

	m := tabs.NewManager()
	m.JumpToBrowse(tabs.SectionFavorites)
	m.BrowseScroll[tabs.SectionFavorites] = 77
	id := m.OpenVideo(tabs.VideoSnapshot{
		ID: "v1", BVID: "BV1TEST", CID: 10, Title: "测试视频", Author: "UP",
		PositionSec: 12.5, DrawerOpen: true, DrawerTab: tabs.DrawerTabEpisodes,
	}, true)

	cleanup := Attach(m, Options{SessionPath: sessionPath, TokensPath: tokensPath})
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
	cleanupRestored := Attach(restored, Options{SessionPath: sessionPath, TokensPath: tokensPath})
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
	sessionPath := filepath.Join(dir, "dev-session.json")
	tokensPath := filepath.Join(dir, "missing-tokens.toml")

	m := tabs.NewManager()
	cleanup := Attach(m, Options{SessionPath: sessionPath, TokensPath: tokensPath})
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

	time.Sleep(saveDebounce + 150*time.Millisecond)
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
	sessionPath := filepath.Join(dir, "dev-session.json")
	if err := os.WriteFile(sessionPath, []byte("{not-json"), 0600); err != nil {
		t.Fatal(err)
	}
	m := tabs.NewManager()
	id := m.OpenVideo(tabs.VideoSnapshot{ID: "keep", Title: "Keep"}, true)
	cleanup := Attach(m, Options{SessionPath: sessionPath, TokensPath: filepath.Join(dir, "missing.toml")})
	defer cleanup()

	if m.ActiveID.Get() != id || len(m.Tabs.Get()) != 2 {
		t.Fatal("corrupt session file overwrote live state")
	}
}

func TestTokenHotReloadDispatchesToUI(t *testing.T) {
	old := theme.Current.Peek()
	defer theme.Current.Set(old)

	dir := t.TempDir()
	tokensPath := filepath.Join(dir, "dev-tokens.toml")
	if err := os.WriteFile(tokensPath, []byte("accent = '#304ffe'\ncorner_scale = 1.25\n"), 0600); err != nil {
		t.Fatal(err)
	}
	queue := make(chan func(), 16)
	m := tabs.NewManager()
	cleanup := Attach(m, Options{
		SessionPath: filepath.Join(dir, "session.json"),
		TokensPath:  tokensPath,
		Dispatch:    func(fn func()) { queue <- fn },
	})
	defer cleanup()

	waitToken := func(accent string) theme.Tokens {
		t.Helper()
		deadline := time.After(3 * time.Second)
		for {
			select {
			case fn := <-queue:
				fn()
				if got := theme.Current.Peek(); got.Accent == accent {
					return got
				}
			case <-deadline:
				t.Fatalf("hot reload did not deliver accent %s; current %+v", accent, theme.Current.Peek())
			}
		}
	}

	first := waitToken("#304ffe")
	if first.CornerScale != 1.25 {
		t.Fatalf("first snapshot lost corner_scale: %+v", first)
	}

	if err := os.WriteFile(tokensPath, []byte("accent = '#ff8800'\ncorner_scale = 1.5\n"), 0600); err != nil {
		t.Fatal(err)
	}
	second := waitToken("#ff8800")
	if second.CornerScale != 1.5 {
		t.Fatalf("edited snapshot lost corner_scale: %+v", second)
	}
}
