package tabs

import (
	"strconv"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/store"
)

// ExportSession exports the full session snapshot. Call ExportSessionOptions
// with incognito set to omit private browsing state.
func (m *Manager) ExportSession() store.SessionSnapshot {
	return m.ExportSessionOptions(false)
}

// ExportSessionOptions exports the session snapshot. In incognito mode all
// video, user and search tabs are omitted and the active tab is
// reset to browse, so no titles, BVIDs, local paths, or playback positions are
// persisted.
func (m *Manager) ExportSessionOptions(incognito bool) store.SessionSnapshot {
	if incognito {
		return store.SessionSnapshot{
			ActiveID:      string(BrowseTabID),
			BrowseSection: string(m.BrowseSec.Peek()),
			BrowseScroll:  make(map[string]float32),
		}
	}
	s := store.SessionSnapshot{ActiveID: string(m.ActiveID.Peek()), BrowseSection: string(m.BrowseSec.Peek()), BrowseScroll: make(map[string]float32)}
	for sec, y := range m.BrowseScroll {
		s.BrowseScroll[string(sec)] = y
	}
	for _, t := range m.Tabs.Peek() {
		if t.Kind == KindBrowse {
			continue
		}
		item := store.SessionTab{ID: string(t.ID), Kind: string(t.Kind), Title: t.Title}
		if v := t.Video; v != nil {
			item.AudioOnly = t.AudioOnly
			item.Video = &store.SessionVideo{SeasonID: v.SeasonID, EpisodeID: v.EpisodeID, ID: v.ID, BVID: v.BVID, CID: v.CID, Author: v.Author, AuthorMID: v.AuthorMID, PositionSec: v.PositionSec, PartIndex: v.PartIndex, DrawerOpen: v.DrawerOpen, DrawerTab: string(v.DrawerTab), IsLive: v.IsLive, RoomID: v.RoomID}
			if !strings.Contains(v.LocalPath, "://") {
				item.Video.LocalPath = v.LocalPath
			}
		}
		if u := t.User; u != nil {
			item.User = &store.SessionUser{MID: u.MID, Name: u.Name, Face: u.Face, Sign: u.Sign, Sort: u.Sort}
		}
		s.Tabs = append(s.Tabs, item)
	}
	return s
}

// RestoreSession rebuilds the fixed tab and never resumes playback implicitly.
func (m *Manager) RestoreSession(s store.SessionSnapshot) {
	sec := BrowseSection(s.BrowseSection)
	switch sec {
	case SectionMessages, SectionHot, SectionWatchLater, SectionDynamic, SectionFavorites, SectionHistory, SectionSettings, SectionDevPreview, SectionLive:
	default:
		sec = SectionHome
	}
	list := []Tab{browse()}
	for _, item := range s.Tabs {
		id := TabID(item.ID)
		if id == "" || indexOf(list, id) >= 0 {
			continue
		}
		t := Tab{ID: id, Kind: TabKind(item.Kind), Title: item.Title}
		switch t.Kind {
		case KindVideo:
			t.AudioOnly = item.AudioOnly
			v := item.Video
			if v == nil {
				continue
			}
			t.Video = &VideoSnapshot{IsPGC: v.EpisodeID > 0 || v.SeasonID > 0, SeasonID: v.SeasonID, EpisodeID: v.EpisodeID, ID: v.ID, BVID: v.BVID, CID: v.CID, Title: item.Title, Author: v.Author, AuthorMID: v.AuthorMID, LocalPath: v.LocalPath, PositionSec: v.PositionSec, PartIndex: v.PartIndex, DrawerOpen: v.DrawerOpen, DrawerTab: DrawerTab(v.DrawerTab), IsLive: v.IsLive, RoomID: v.RoomID}
			if strings.Contains(t.Video.LocalPath, "://") {
				t.Video.LocalPath = ""
			}
			if matchingVideo(list, *t.Video) != "" {
				continue
			}
		case KindUser:
			if item.User == nil || item.User.MID <= 0 || matchingUser(list, item.User.MID) != "" {
				continue
			}
			t.User = &UserSnapshot{MID: item.User.MID, Name: item.User.Name, Face: item.User.Face, Sign: item.User.Sign, Sort: item.User.Sort}
			if t.Title == "" {
				t.Title = t.User.Name
			}
		case KindNewTab:
		default:
			continue
		}
		prefix := ""
		switch t.Kind {
		case KindVideo:
			prefix = "video-"
		case KindNewTab:
			prefix = "new-"
		case KindUser:
			prefix = "user-"
		}
		if prefix != "" {
			if suffix, ok := strings.CutPrefix(item.ID, prefix); ok {
				if n, err := strconv.ParseUint(suffix, 10, 64); err == nil {
					m.next = max(m.next, n)
				}
			}
		}
		list = append(list, t)
	}
	active := TabID(s.ActiveID)
	if indexOf(list, active) < 0 {
		active = BrowseTabID
	}
	m.BrowseScroll = make(map[BrowseSection]float32)
	for k, y := range s.BrowseScroll {
		m.BrowseScroll[BrowseSection(k)] = y
	}
	m.closed = nil
	m.recent = []TabID{active}
	m.ClearPlaying()
	m.ClosedCount.Set(0)
	m.Tabs.Set(list)
	m.BrowseSec.Set(sec)
	m.ActiveID.Set(active)
}
