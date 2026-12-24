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

func TestInsertRightPolicy(t *testing.T) {
	m := NewManager()
	a := m.OpenVideo(VideoSnapshot{ID: "a"}, true)
	b := m.OpenVideo(VideoSnapshot{ID: "b"}, false)
	m.SetPolicies("right", "right")
	c := m.OpenVideo(VideoSnapshot{ID: "c"}, false)
	ids := func() []TabID {
		var out []TabID
		for _, tab := range m.Tabs.Get() {
			out = append(out, tab.ID)
		}
		return out
	}
	got := ids()
	want := []TabID{BrowseTabID, a, c, b}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("insert right order = %v, want %v", got, want)
	}
	m.Activate(b)
	n := m.OpenNewTab()
	u := m.OpenUser(UserSnapshot{MID: 7, Name: "Alice"}, false)
	got = ids()
	want = []TabID{BrowseTabID, a, c, b, n, u}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("right of active order = %v, want %v", got, want)
	}
	m.SetPolicies("invalid", "invalid")
	m.Activate(a)
	end := m.OpenNewTab()
	got = ids()
	if got[len(got)-1] != end {
		t.Fatalf("invalid policy did not fall back to append: %v", got)
	}
}

func TestCloseFocusPolicies(t *testing.T) {
	open := func() (*Manager, TabID, TabID, TabID) {
		m := NewManager()
		a := m.OpenVideo(VideoSnapshot{ID: "a"}, false)
		b := m.OpenVideo(VideoSnapshot{ID: "b"}, false)
		c := m.OpenVideo(VideoSnapshot{ID: "c"}, false)
		return m, a, b, c
	}

	m, a, b, c := open()
	m.SetPolicies("end", "right")
	m.Activate(b)
	if !m.Close(b) || m.ActiveID.Get() != c {
		t.Fatalf("right close focus = %v, want %v", m.ActiveID.Get(), c)
	}
	if !m.Close(c) || m.ActiveID.Get() != a {
		t.Fatalf("right close clamped to last = %v, want %v", m.ActiveID.Get(), a)
	}

	m, a, b, c = open()
	m.SetPolicies("end", "left")
	m.Activate(b)
	if !m.Close(b) || m.ActiveID.Get() != a {
		t.Fatalf("left close focus = %v, want %v", m.ActiveID.Get(), a)
	}
	m.Activate(c)
	if !m.Close(c) || m.ActiveID.Get() != a {
		t.Fatalf("left close at end = %v, want %v", m.ActiveID.Get(), a)
	}

	m, a, b, c = open()
	m.SetPolicies("end", "recent")
	m.Activate(a)
	m.Activate(b)
	m.Activate(c)
	if !m.Close(c) || m.ActiveID.Get() != b {
		t.Fatalf("recent close focus = %v, want %v", m.ActiveID.Get(), b)
	}
	m.Activate(c)
	if !m.Close(b) || m.ActiveID.Get() != a {
		t.Fatalf("recent close focus after prune = %v, want %v", m.ActiveID.Get(), a)
	}
}

func TestOpenUserDedupeUpdateAndSession(t *testing.T) {
	m := NewManager()
	u := UserSnapshot{MID: 42, Name: "Alice", Face: "https://cdn/face.jpg", Sign: "hello", Sort: "1"}
	id := m.OpenUser(u, false)
	tab, ok := m.TabByID(id)
	if !ok || tab.Kind != KindUser || tab.Title != "Alice" || tab.User == nil || *tab.User != u || m.ActiveID.Get() != BrowseTabID {
		t.Fatalf("open user: %+v", tab)
	}
	if again := m.OpenUser(UserSnapshot{MID: 42, Name: "Alice Renamed"}, false); again != id || len(m.Tabs.Get()) != 2 {
		t.Fatalf("duplicate user tab: id=%v count=%d", again, len(m.Tabs.Get()))
	}
	m.UpdateUser(id, func(user *UserSnapshot) { user.Name = "Alice B"; user.Sign = "updated" })
	tab, _ = m.TabByID(id)
	if tab.Title != "Alice B" || tab.User.Name != "Alice B" || tab.User.Sign != "updated" {
		t.Fatalf("updated user: %+v %+v", tab, tab.User)
	}
	different := m.OpenUser(UserSnapshot{MID: 0, Name: "No MID"}, false)
	if different == id || len(m.Tabs.Get()) != 3 {
		t.Fatalf("zero-MID users must not dedupe: %v", different)
	}
	video := m.OpenVideo(VideoSnapshot{ID: "v", BVID: "BV1", CID: 9, Author: "Alice", AuthorMID: 42}, true)

	path := filepath.Join(t.TempDir(), "session.json")
	if err := store.SaveSession(path, m.ExportSession()); err != nil {
		t.Fatal(err)
	}
	s, err := store.LoadSession(path)
	if err != nil {
		t.Fatal(err)
	}
	restored := NewManager()
	restored.RestoreSession(s)
	rt, ok := restored.TabByID(id)
	if !ok || rt.User == nil || *rt.User != *tab.User {
		t.Fatalf("restored user: %+v %+v", rt, rt.User)
	}
	rv, ok := restored.TabByID(video)
	if !ok || rv.Video == nil || rv.Video.AuthorMID != 42 {
		t.Fatalf("restored video author mid: %+v", rv.Video)
	}
	if m := restored.OpenUser(UserSnapshot{MID: 99, Name: "New"}, false); m == id {
		t.Fatal("restored next counter collided with user tab")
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
