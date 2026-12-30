package tabs

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/store"
)

func TestBackgroundBatchAndSession(t *testing.T) {
	m := NewManager()
	m.JumpToBrowse(SectionDynamic)
	m.BrowseScroll[SectionDynamic] = 123
	for i := range 2 {
		v := media.Video{Identity: media.Identity{ID: fmt.Sprint(i), BVID: "BV1", CID: int64(i + 1), LocalPath: "https://cdn/stream"}, Metadata: media.Metadata{Title: "视频", CoverURL: "https://cdn/cover"}}
		id := m.OpenVideo(v, false)
		tab, ok := m.TabByID(id)
		if !ok || tab.Video == nil || tab.Video.ID != v.ID || m.ActiveID.Get() != BrowseTabID || m.PlayingID.Get() != "" {
			t.Fatalf("background open %d: %+v", i, tab)
		}
	}
	first := m.Tabs.Get()[1].ID
	if m.OpenVideo(media.Video{Identity: media.Identity{ID: "0"}}, false) != first || m.ActiveID.Get() != BrowseTabID || m.OpenVideo(media.Video{Identity: media.Identity{BVID: "BV1", CID: 1}}, true) != first || len(m.Tabs.Get()) != 3 {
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
	s.Tabs[0].Video.LocalPath = "https://cdn/stream"
	m.RestoreSession(s)
	if m.Tabs.Peek()[1].Video.LocalPath != "" {
		t.Fatal("restored URL as a local file")
	}
	if m.ActiveID.Get() != first || len(m.Tabs.Get()) != 3 || m.PlayingID.Get() != "" || m.BrowseSec.Get() != SectionDynamic || m.BrowseScroll[SectionDynamic] != 123 {
		t.Fatal("session restore lost state or resumed playback")
	}
}

func TestExportSessionOptionsIncognito(t *testing.T) {
	m := NewManager()
	m.JumpToBrowse(SectionHistory)
	m.BrowseScroll[SectionHistory] = 99
	m.OpenVideo(media.Video{Identity: media.Identity{ID: "bv1"}, Metadata: media.Metadata{Title: "Secret Video"}}, true)
	m.OpenUser(UserSnapshot{MID: 7, Name: "Private User", Face: "https://cdn/face.jpg"})
	m.OpenNewTab()

	safe := m.ExportSessionOptions(true)
	if safe.ActiveID != string(BrowseTabID) {
		t.Fatalf("incognito ActiveID = %q, want %q", safe.ActiveID, BrowseTabID)
	}
	if len(safe.Tabs) != 0 {
		t.Fatalf("incognito exported tabs: %+v", safe.Tabs)
	}
	if len(safe.BrowseScroll) != 0 || safe.BrowseSection != string(SectionHistory) {
		t.Fatalf("incognito browse state = %q %+v", safe.BrowseSection, safe.BrowseScroll)
	}
}

func TestLiveTabDedupeAndSession(t *testing.T) {
	m := NewManager()
	room := media.Video{Identity: media.Identity{IsLive: true, RoomID: 12345}, Metadata: media.Metadata{Title: "直播间"}}
	id := m.OpenVideo(room, true)
	if m.OpenVideo(media.Video{Identity: media.Identity{IsLive: true, RoomID: 54321}}, false) == id {
		t.Fatal("different live rooms shared a tab")
	}
	restored := NewManager()
	restored.RestoreSession(m.ExportSession())
	if restored.OpenVideo(room, false) != id {
		t.Fatal("restored live room opened a duplicate tab")
	}
}
