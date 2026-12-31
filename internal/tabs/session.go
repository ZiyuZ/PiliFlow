package tabs

import (
	"strconv"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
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
	return m.CaptureSession(incognito).Snapshot()
}

// SessionDraft holds the manager's copy-on-write tab list. Converting it to
// storage records only happens for a save that survives the debounce.
type SessionDraft struct {
	store.SessionSnapshot
	list               []Tab
	Queries            map[TabID]string
	Playing            TabID
	Position, Duration float64
}

func (m *Manager) CaptureSession(incognito bool) SessionDraft {
	if incognito {
		return SessionDraft{SessionSnapshot: store.SessionSnapshot{
			ActiveID:      string(BrowseTabID),
			BrowseSection: string(m.BrowseSec.Peek()),
			BrowseScroll:  make(map[string]float32),
		}}
	}
	s := store.SessionSnapshot{ActiveID: string(m.ActiveID.Peek()), BrowseSection: string(m.BrowseSec.Peek()), BrowseScroll: make(map[string]float32)}
	for sec, y := range m.BrowseScroll {
		s.BrowseScroll[string(sec)] = y
	}
	return SessionDraft{SessionSnapshot: s, list: m.Tabs.Peek()}
}

func (d SessionDraft) Snapshot() store.SessionSnapshot {
	s := d.SessionSnapshot
	if len(d.list) > 1 {
		s.Tabs = make([]store.SessionTab, 0, len(d.list)-1)
	}
	for _, t := range d.list {
		if t.Kind == KindBrowse {
			continue
		}
		item := store.SessionTab{Query: d.Queries[t.ID], ID: string(t.ID), Kind: string(t.Kind), Title: t.Title}
		if v := t.Video; v != nil {
			item.AudioOnly = t.AudioOnly
			saved := store.NewSavedVideo(*v)
			saved.CoverURL = bili.AllowedMediaURL(saved.CoverURL)
			if t.ID == d.Playing {
				saved.PositionSec, saved.DurationSec = d.Position, d.Duration
			}
			saved.Title = "" // Already stored by SessionTab.
			item.Video = &store.SessionVideo{SavedVideo: saved, DrawerOpen: t.Drawer.Open, DrawerTab: string(t.Drawer.Page), IsLive: v.IsLive}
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
			t.Drawer = DrawerState{Open: v.DrawerOpen, Page: DrawerTab(v.DrawerTab)}
			video := v.Video()
			video.Title = item.Title
			video.IsLive = v.IsLive || video.IsLive
			video.CoverURL = bili.AllowedMediaURL(video.CoverURL)
			t.Video = &video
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
