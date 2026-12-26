package tabs

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/ZiyuZ/PiliFlow/internal/store"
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
	s.Tabs[0].Video.LocalPath = "https://cdn/stream"
	m.RestoreSession(s)
	if m.Tabs.Peek()[1].Video.LocalPath != "" {
		t.Fatal("restored URL as a local file")
	}
	if m.ActiveID.Get() != first || len(m.Tabs.Get()) != 41 || m.PlayingID.Get() != "" || m.BrowseSec.Get() != SectionDynamic || m.BrowseScroll[SectionDynamic] != 123 {
		t.Fatal("session restore lost state or resumed playback")
	}
}

func TestExportSessionOptionsIncognito(t *testing.T) {
	m := NewManager()
	m.JumpToBrowse(SectionHistory)
	m.BrowseScroll[SectionHistory] = 99
	video := m.OpenVideo(VideoSnapshot{
		ID: "bv1", BVID: "BV1secret", CID: 42, Title: "Secret Video",
		Author: "Alice", AuthorMID: 7, LocalPath: `C:\private\video.mp4`,
		PositionSec: 123.5, DrawerOpen: true, DrawerTab: DrawerTabComments,
	}, true)
	m.UpdateVideo(video, func(v *VideoSnapshot) { v.PositionSec = 123.5 })
	m.OpenUser(UserSnapshot{MID: 7, Name: "Private User", Face: "https://cdn/face.jpg"}, false)
	list := slices.Clone(m.Tabs.Peek())
	list = append(list,
		Tab{ID: "search-1", Kind: KindSearch, Title: "private query"},
		Tab{ID: "collection-1", Kind: KindCollection, Title: "private collection"},
	)
	m.Tabs.Set(list)
	if m.ActiveID.Peek() == BrowseTabID {
		m.Activate(video)
	}

	safe := m.ExportSessionOptions(true)
	if safe.ActiveID != string(BrowseTabID) {
		t.Fatalf("incognito ActiveID = %q, want %q", safe.ActiveID, BrowseTabID)
	}
	if len(safe.Tabs) != 0 {
		t.Fatalf("incognito exported tabs: %+v", safe.Tabs)
	}
	for _, tab := range safe.Tabs {
		switch TabKind(tab.Kind) {
		case KindVideo, KindUser, KindSearch, KindCollection:
			t.Fatalf("incognito leaked %s tab: %+v", tab.Kind, tab)
		}
	}
	if len(safe.BrowseScroll) != 0 || safe.BrowseSection != string(SectionHistory) {
		t.Fatalf("incognito browse state = %q %+v", safe.BrowseSection, safe.BrowseScroll)
	}

	full := m.ExportSessionOptions(false)
	if full.ActiveID != string(video) || len(full.Tabs) != 4 {
		t.Fatalf("full export changed: active=%q tabs=%+v", full.ActiveID, full.Tabs)
	}
	var gotVideo *store.SessionTab
	var gotUser *store.SessionTab
	for i := range full.Tabs {
		switch TabKind(full.Tabs[i].Kind) {
		case KindVideo:
			gotVideo = &full.Tabs[i]
		case KindUser:
			gotUser = &full.Tabs[i]
		}
	}
	if gotVideo == nil || gotVideo.Video == nil || gotVideo.Title != "Secret Video" ||
		gotVideo.Video.BVID != "BV1secret" || gotVideo.Video.LocalPath != `C:\private\video.mp4` ||
		gotVideo.Video.PositionSec != 123.5 {
		t.Fatalf("full export lost video state: %+v", gotVideo)
	}
	if gotUser == nil || gotUser.User == nil || gotUser.User.Name != "Private User" {
		t.Fatalf("full export lost user state: %+v", gotUser)
	}
	if full.BrowseScroll[string(SectionHistory)] != 99 {
		t.Fatalf("full export lost browse scroll: %+v", full.BrowseScroll)
	}
	if !reflect.DeepEqual(full, m.ExportSession()) {
		t.Fatal("ExportSession must match ExportSessionOptions(false)")
	}
}
