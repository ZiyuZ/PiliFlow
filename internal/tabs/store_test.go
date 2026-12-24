package tabs

import (
	"bytes"
	"fmt"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"os"
	"path/filepath"
	"testing"
)

func TestBackgroundBatchAndSession(t *testing.T) {
	m := NewManager()
	m.JumpToBrowse(SectionDynamic)
	m.BrowseScroll[SectionDynamic] = 123
	for i := range 40 {
		v := VideoSnapshot{ID: fmt.Sprint(i), BVID: "BV1", CID: int64(i + 1), Title: "视频", CoverKey: "https://cdn/cover", LocalPath: "https://cdn/stream"}
		id := m.OpenVideo(v, false)
		tab, ok := m.TabByID(id)
		if !ok || tab.Video == nil || tab.Video.ID != v.ID || m.ActiveID.Get() != BrowseTabID || m.PlayingID.Get() != "" {
			t.Fatalf("background open %d: %+v", i, tab)
		}
	}
	first := m.Tabs.Get()[1].ID
	if m.OpenVideo(VideoSnapshot{ID: "0"}, false) != first || m.ActiveID.Get() != BrowseTabID || m.OpenVideo(VideoSnapshot{BVID: "BV1", CID: 1}, true) != first || len(m.Tabs.Get()) != 41 {
		t.Fatal("duplicate tab or focus lost")
	}
	m.SetPlaying(first)
	path := filepath.Join(t.TempDir(), "session.json")
	if err := store.SaveSession(path, m.ExportSession()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte("https://cdn")) {
		t.Fatalf("unsafe session or read failure: %v", err)
	}
	s, err := store.LoadSession(path)
	if err != nil {
		t.Fatal(err)
	}
	m.RestoreSession(s)
	if m.ActiveID.Get() != first || len(m.Tabs.Get()) != 41 || m.PlayingID.Get() != "" || m.BrowseSec.Get() != SectionDynamic || m.BrowseScroll[SectionDynamic] != 123 {
		t.Fatal("session restore lost state or resumed playback")
	}
}

func TestCloseMoveAndReopen(t *testing.T) {
	m := NewManager()
	a := m.OpenVideo(VideoSnapshot{ID: "a"}, true)
	b := m.OpenVideo(VideoSnapshot{ID: "b"}, false)
	c := m.OpenVideo(VideoSnapshot{ID: "c"}, false)
	if m.Close(BrowseTabID) || m.Move(0, 1) || m.Move(1, 0) || !m.Move(3, 1) {
		t.Fatal("broken pinned boundary or move")
	}
	before := m.Tabs.Get()
	m.UpdateVideo(a, func(v *VideoSnapshot) { v.PositionSec = 42; v.DrawerOpen = true; v.DrawerTab = DrawerTabRelated })
	if before[2].Video.PositionSec != 0 || !m.Close(a) || m.ActiveID.Get() != b || m.ClosedCount.Get() != 1 {
		t.Fatal("snapshot mutated or wrong right neighbor")
	}
	id, ok := m.ReopenClosed()
	tab, _ := m.ActiveTab()
	if !ok || id != a || tab.ID != a || m.Tabs.Get()[2].ID != a || tab.Video.PositionSec != 42 || !tab.Video.DrawerOpen || tab.Video.DrawerTab != DrawerTabRelated || m.ClosedCount.Get() != 0 {
		t.Fatal("reopen lost snapshot or order")
	}
	m.Activate(b)
	m.Close(b)
	if m.ActiveID.Get() != a || m.Tabs.Get()[1].ID != c {
		t.Fatal("wrong left fallback")
	}
}

func TestPlaybackAndRailNavigation(t *testing.T) {
	m := NewManager()
	a := m.OpenVideo(VideoSnapshot{ID: "a"}, true)
	m.SetPlaying(a)
	b := m.OpenVideo(VideoSnapshot{ID: "b"}, true)
	if m.PlayingID.Get() != a || m.ActiveID.Get() != b {
		t.Fatal("focus stole playback")
	}
	m.JumpToBrowse(SectionFavorites)
	tab, _ := m.ActiveTab()
	if tab.ID != BrowseTabID || tab.Section != SectionFavorites || m.BrowseSec.Get() != SectionFavorites || m.PlayingID.Get() != a {
		t.Fatal("rail jump lost section or playback")
	}
	if !m.Close(a) || m.PlayingID.Get() != "" || m.ActiveID.Get() != BrowseTabID {
		t.Fatal("closing background player left stale binding or moved focus")
	}
}
