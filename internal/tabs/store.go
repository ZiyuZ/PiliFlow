package tabs

import (
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
)

// Manager is confined to the UI thread. Treat published tabs and videos as read-only.
type Manager struct {
	Tabs                *ui.Signal[[]Tab]
	ActiveID, PlayingID *ui.Signal[TabID]
	BrowseSec           *ui.Signal[BrowseSection]
	// BrowseScroll is tracked for session restore tests; it is explicit
	// manager state because only export/restore reads it.
	BrowseScroll map[BrowseSection]float32
	ClosedCount  *ui.Signal[int]
	closed       []closedTab
	recent       []TabID
	insertPos    string
	closeFocus   string
	next         uint64
}
type closedTab struct {
	tab   Tab
	index int
}

const maxClosed = 30

func browse(sec BrowseSection) Tab {
	return Tab{ID: BrowseTabID, Kind: KindBrowse, Title: "浏览", Pinned: true, Section: sec, CreatedAt: time.Now()}
}
func NewManager() *Manager {
	return &Manager{
		Tabs:         ui.NewSignalFunc([]Tab{browse(SectionHome)}, nil),
		ActiveID:     ui.NewSignal(BrowseTabID),
		PlayingID:    ui.NewSignal(TabID("")),
		BrowseSec:    ui.NewSignal(SectionHome),
		BrowseScroll: make(map[BrowseSection]float32),
		ClosedCount:  ui.NewSignal(0),
		insertPos:    "end",
		closeFocus:   "right",
	}
}

// SetPolicies configures where new tabs open ("end" or "right" of active)
// and which tab receives focus when the active tab closes ("right", "left"
// or "recent"). Invalid values fall back to the defaults.
func (m *Manager) SetPolicies(insertPos, closeFocus string) {
	if insertPos != "right" {
		insertPos = "end"
	}
	if closeFocus != "left" && closeFocus != "recent" {
		closeFocus = "right"
	}
	m.insertPos, m.closeFocus = insertPos, closeFocus
}

func (m *Manager) insertTab(list []Tab, tab Tab) []Tab {
	if m.insertPos != "right" {
		return append(slices.Clip(list), tab)
	}
	pos := 1
	if i := indexOf(list, m.ActiveID.Peek()); i >= 0 {
		pos = i + 1
	}
	pos = min(max(pos, 1), len(list))
	return slices.Insert(slices.Clone(list), pos, tab)
}

func (m *Manager) pruneRecent(list []Tab) {
	m.recent = slices.DeleteFunc(m.recent, func(id TabID) bool { return indexOf(list, id) < 0 })
}

func (m *Manager) touchRecent(id TabID) {
	if id == "" {
		return
	}
	list := m.Tabs.Peek()
	if indexOf(list, id) < 0 {
		return
	}
	m.pruneRecent(list)
	m.recent = slices.DeleteFunc(m.recent, func(other TabID) bool { return other == id })
	m.recent = append(m.recent, id)
	const maxRecent = 64
	if len(m.recent) > maxRecent {
		m.recent = slices.Delete(m.recent, 0, len(m.recent)-maxRecent)
	}
}
func indexOf(list []Tab, id TabID) int {
	return slices.IndexFunc(list, func(t Tab) bool { return t.ID == id })
}
func (m *Manager) TabByID(id TabID) (Tab, bool) {
	list := m.Tabs.Get()
	if i := indexOf(list, id); i >= 0 {
		return list[i], true
	}
	return Tab{}, false
}
func (m *Manager) ActiveTab() (Tab, bool) { return m.TabByID(m.ActiveID.Get()) }
func (m *Manager) Activate(id TabID) {
	if indexOf(m.Tabs.Peek(), id) >= 0 {
		m.ActiveID.Set(id)
		m.touchRecent(id)
	}
}
func (m *Manager) JumpToBrowse(sec BrowseSection) {
	if sec != m.BrowseSec.Peek() {
		list := slices.Clone(m.Tabs.Peek())
		list[0].Section = sec
		m.Tabs.Set(list)
		m.BrowseSec.Set(sec)
	}
	m.ActiveID.Set(BrowseTabID)
	m.touchRecent(BrowseTabID)
}

func matchingVideo(list []Tab, v VideoSnapshot) TabID {
	for _, t := range list {
		other := t.Video
		if other == nil {
			continue
		}
		if v.IsPGC || other.IsPGC {
			if v.IsPGC && other.IsPGC && (v.EpisodeID > 0 && v.EpisodeID == other.EpisodeID || v.EpisodeID == 0 && v.SeasonID > 0 && v.SeasonID == other.SeasonID) {
				return t.ID
			}
			continue
		}
		if v.IsLive && v.RoomID > 0 {
			if other.IsLive && other.RoomID == v.RoomID {
				return t.ID
			}
			continue
		}
		if (v.ID != "" && v.ID == other.ID) || (v.BVID != "" && v.BVID == other.BVID && v.CID == other.CID) {
			return t.ID
		}
	}
	return ""
}
func (m *Manager) OpenVideo(v VideoSnapshot, activate bool) TabID {
	list := m.Tabs.Peek()
	id := matchingVideo(list, v)
	// A season link should resume the last visited episode, even after
	// the user has reordered the tab strip.
	if id != "" && v.IsPGC && v.EpisodeID == 0 {
		for i := len(m.recent) - 1; i >= 0; i-- {
			if j := indexOf(list, m.recent[i]); j >= 0 && matchingVideo(list[j:j+1], v) != "" {
				id = m.recent[i]
				break
			}
		}
	}
	if id == "" {
		for {
			m.next++
			id = TabID("video-" + strconv.FormatUint(m.next, 10))
			if indexOf(list, id) < 0 {
				break
			}
		}
		if v.DrawerTab == "" {
			v.DrawerTab = DrawerTabOverview
		}
		m.Tabs.Set(m.insertTab(list, Tab{ID: id, Kind: KindVideo, Title: v.Title, Video: &v, CreatedAt: time.Now()}))
	}
	if activate {
		m.ActiveID.Set(id)
		m.touchRecent(id)
	}
	return id
}

// OpenUser opens or focuses a user tab. A non-zero MID deduplicates tabs
// regardless of display-name changes.
func (m *Manager) OpenUser(u UserSnapshot, activate bool) TabID {
	list := m.Tabs.Peek()
	id := TabID("")
	if u.MID > 0 {
		for _, t := range list {
			if t.User != nil && t.User.MID == u.MID {
				id = t.ID
				break
			}
		}
	}
	if id == "" {
		for {
			m.next++
			id = TabID("user-" + strconv.FormatUint(m.next, 10))
			if indexOf(list, id) < 0 {
				break
			}
		}
		user := u
		m.Tabs.Set(m.insertTab(list, Tab{ID: id, Kind: KindUser, Title: u.Name, User: &user, CreatedAt: time.Now()}))
	}
	if activate {
		m.ActiveID.Set(id)
		m.touchRecent(id)
	}
	return id
}

func (m *Manager) Close(id TabID) bool {
	list := m.Tabs.Peek()
	i := indexOf(list, id)
	if i <= 0 || list[i].Pinned {
		return false
	}
	m.pushClosed(list[i], i)
	list = slices.Delete(slices.Clone(list), i, i+1)
	if m.PlayingID.Peek() == id {
		m.ClearPlaying()
	}
	m.Tabs.Set(list)
	m.pruneRecent(list)
	if m.ActiveID.Peek() == id {
		next := m.closeFocusTarget(list, i)
		m.ActiveID.Set(next)
		m.touchRecent(next)
	}
	m.ClosedCount.Set(len(m.closed))
	return true
}

func (m *Manager) closeFocusTarget(list []Tab, i int) TabID {
	switch m.closeFocus {
	case "left":
		return list[max(0, i-1)].ID
	case "recent":
		for j := len(m.recent) - 1; j >= 0; j-- {
			if indexOf(list, m.recent[j]) >= 0 {
				return m.recent[j]
			}
		}
	}
	return list[min(i, len(list)-1)].ID
}

func (m *Manager) UpdateUser(id TabID, fn func(*UserSnapshot)) {
	list := m.Tabs.Peek()
	i := indexOf(list, id)
	if i < 0 || list[i].User == nil {
		return
	}
	u := *list[i].User
	fn(&u)
	list = slices.Clone(list)
	list[i].User = &u
	list[i].Title = u.Name
	m.Tabs.Set(list)
}

func (m *Manager) pushClosed(t Tab, index int) {
	if len(m.closed) == maxClosed {
		m.closed = slices.Delete(m.closed, 0, 1)
	}
	m.closed = append(m.closed, closedTab{t, index})
}

func (m *Manager) CloseOthers(keep TabID) int { return m.closeGroup(keep, false) }
func (m *Manager) CloseRight(from TabID) int  { return m.closeGroup(from, true) }

func (m *Manager) closeGroup(anchor TabID, rightOnly bool) int {
	list := m.Tabs.Peek()
	at := indexOf(list, anchor)
	if at < 0 {
		return 0
	}
	first := 1
	if rightOnly {
		first = at + 1
	}
	// Reopen from left to right so each original insertion index is valid.
	for i := len(list) - 1; i >= first; i-- {
		if i != at && !list[i].Pinned {
			m.pushClosed(list[i], i)
		}
	}
	kept := slices.DeleteFunc(slices.Clone(list[first:]), func(t Tab) bool {
		return t.ID != anchor && !t.Pinned
	})
	closed := len(list) - first - len(kept)
	if closed == 0 {
		return 0
	}
	kept = append(slices.Clip(list[:first]), kept...)
	if m.PlayingID.Peek() != "" && indexOf(kept, m.PlayingID.Peek()) < 0 {
		m.ClearPlaying()
	}
	m.Tabs.Set(kept)
	m.pruneRecent(kept)
	if indexOf(kept, m.ActiveID.Peek()) < 0 {
		m.ActiveID.Set(anchor)
		m.touchRecent(anchor)
	}
	m.ClosedCount.Set(len(m.closed))
	return closed
}

func (m *Manager) ReopenClosed() (TabID, bool) {
	n := len(m.closed)
	if n == 0 {
		return "", false
	}
	c := m.closed[n-1]
	m.closed = slices.Delete(m.closed, n-1, n)
	m.ClosedCount.Set(n - 1)
	list := m.Tabs.Peek()
	if c.tab.Video != nil {
		if id := matchingVideo(list, *c.tab.Video); id != "" {
			m.ActiveID.Set(id)
			m.touchRecent(id)
			return id, true
		}
	}
	m.Tabs.Set(slices.Insert(slices.Clone(list), min(c.index, len(list)), c.tab))
	m.ActiveID.Set(c.tab.ID)
	m.touchRecent(c.tab.ID)
	return c.tab.ID, true
}
func (m *Manager) Move(fromIdx, toIdx int) bool {
	list := m.Tabs.Peek()
	if fromIdx <= 0 || toIdx <= 0 || fromIdx >= len(list) || toIdx >= len(list) || fromIdx == toIdx {
		return false
	}
	moved := list[fromIdx]
	list = slices.Delete(slices.Clone(list), fromIdx, fromIdx+1)
	m.Tabs.Set(slices.Insert(list, toIdx, moved))
	return true
}
func (m *Manager) SetPlaying(id TabID) {
	list := m.Tabs.Peek()
	if i := indexOf(list, id); i >= 0 && list[i].Kind == KindVideo {
		m.PlayingID.Set(id)
	}
}
func (m *Manager) ClearPlaying() { m.PlayingID.Set("") }
func (m *Manager) UpdateVideo(id TabID, fn func(*VideoSnapshot)) {
	list := m.Tabs.Peek()
	i := indexOf(list, id)
	if i < 0 || list[i].Video == nil {
		return
	}
	v := *list[i].Video
	fn(&v)
	list = slices.Clone(list)
	list[i].Video = &v
	list[i].Title = v.Title
	m.Tabs.Set(list)
}

func (m *Manager) OpenNewTab() TabID {
	list := m.Tabs.Peek()
	for {
		m.next++
		id := TabID("new-" + strconv.FormatUint(m.next, 10))
		if indexOf(list, id) >= 0 {
			continue
		}
		m.Tabs.Set(m.insertTab(list, Tab{ID: id, Kind: KindNewTab, Title: "新标签页", CreatedAt: time.Now()}))
		m.Activate(id)
		return id
	}
}
