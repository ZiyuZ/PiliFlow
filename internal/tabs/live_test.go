package tabs

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/ZiyuZ/PiliFlow/internal/store"
)

func TestLiveTabDedupeAndSession(t *testing.T) {
	m := NewManager()
	a := m.OpenVideo(VideoSnapshot{IsLive: true, RoomID: 12345, Title: "直播间A"}, true)
	if again := m.OpenVideo(VideoSnapshot{IsLive: true, RoomID: 12345, Title: "改名"}, true); again != a {
		t.Fatalf("live room did not dedupe: got %v, want %v", again, a)
	}
	b := m.OpenVideo(VideoSnapshot{IsLive: true, RoomID: 54321, Title: "直播间B"}, false)
	if b == a || len(m.Tabs.Get()) != 3 {
		t.Fatalf("different live rooms collided: %v %d", b, len(m.Tabs.Get()))
	}
	normal := m.OpenVideo(VideoSnapshot{ID: "v1", BVID: "BV1", CID: 1, Title: "普通视频"}, false)
	if normal == a || normal == b {
		t.Fatalf("normal video matched live tab: %v", normal)
	}
	zeroA := m.OpenVideo(VideoSnapshot{IsLive: true, RoomID: 0, Title: "零房间"}, false)
	zeroB := m.OpenVideo(VideoSnapshot{IsLive: true, RoomID: 0, Title: "零房间"}, false)
	if zeroA == zeroB || zeroA == a || zeroB == a {
		t.Fatal("zero RoomID live tabs must not dedupe")
	}

	m.JumpToBrowse(SectionLive)
	m.BrowseScroll[SectionLive] = 77
	path := filepath.Join(t.TempDir(), "session.json")
	if err := store.SaveSession(path, m.ExportSession()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte(`"room_id":12345`)) || !bytes.Contains(data, []byte(`"is_live":true`)) {
		t.Fatalf("session missing live fields: %s", data)
	}
	s, err := store.LoadSession(path)
	if err != nil {
		t.Fatal(err)
	}
	restored := NewManager()
	restored.RestoreSession(s)
	if restored.BrowseSec.Get() != SectionLive || restored.BrowseScroll[SectionLive] != 77 {
		t.Fatalf("restored browse state = %v %v", restored.BrowseSec.Get(), restored.BrowseScroll[SectionLive])
	}
	tab, ok := restored.TabByID(a)
	if !ok || tab.Video == nil || !tab.Video.IsLive || tab.Video.RoomID != 12345 || tab.Video.Title != "直播间A" {
		t.Fatalf("restored live tab = %+v", tab)
	}
	if again := restored.OpenVideo(VideoSnapshot{IsLive: true, RoomID: 12345}, false); again != a {
		t.Fatalf("restored live tab did not dedupe: got %v, want %v", again, a)
	}
}
