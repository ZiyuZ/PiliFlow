package tabs

import (
	"slices"
	"strconv"

	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/egoist/mygo/ui"
)

// Manager is confined to the UI thread. Treat published tabs and videos as read-only.
type Manager struct {
	Tabs                *ui.Signal[[]Tab]
	ActiveID, PlayingID *ui.Signal[TabID]
	BrowseSec           *ui.Signal[BrowseSection]
	// Offsets outlive the mounted browse view.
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

func browse() Tab {
	return Tab{ID: BrowseTabID, Kind: KindBrowse, Title: "浏览", Pinned: true}
}
func NewManager() *Manager {
	return &Manager{
		Tabs:         ui.NewSignalFunc([]Tab{browse()}, nil),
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
	m.BrowseSec.Set(sec)
	m.ActiveID.Set(BrowseTabID)
	m.touchRecent(BrowseTabID)
}

func matchingVideo(list []Tab, v media.Video) TabID {
	for _, t := range list {
		other := t.Video
		if t.Sequence || other == nil {
			continue
		}
		if v.Matches(other.Identity) {
			return t.ID
		}
	}
	return ""
}
func (m *Manager) addTab(tab Tab, prefix string) TabID {
	list := m.Tabs.Peek()
	for {
		m.next++
		tab.ID = TabID(prefix + strconv.FormatUint(m.next, 10))
		if indexOf(list, tab.ID) < 0 {
			m.Tabs.Set(m.insertTab(list, tab))
			return tab.ID
		}
	}
}

// OpenSequence keeps the temporary playlist independent of matching user tabs.
func (m *Manager) OpenSequence(v media.Video) TabID {
	return m.addTab(Tab{Sequence: true, Drawer: DrawerState{Page: DrawerTabQueue}, Kind: KindVideo, Title: v.Title, Video: &v}, "video-")
}

func (m *Manager) HasVideo(v media.Video) bool {
	return matchingVideo(m.Tabs.Get(), v) != ""
}

func (m *Manager) OpenVideo(v media.Video, activate bool) TabID {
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
		page := DrawerTabOverview
		if v.IsLive {
			page = DrawerTabDanmaku
		}
		id = m.addTab(Tab{Kind: KindVideo, Title: v.Title, Video: &v, Drawer: DrawerState{Page: page}}, "video-")
	}
	if activate {
		m.ActiveID.Set(id)
		m.touchRecent(id)
	}
	return id
}

func matchingUser(list []Tab, mid int64) TabID {
	for _, t := range list {
		if t.User != nil && t.User.MID == mid {
			return t.ID
		}
	}
	return ""
}

func (m *Manager) OpenUser(u UserSnapshot) TabID {
	if id := matchingUser(m.Tabs.Peek(), u.MID); id != "" {
		return id
	}
	return m.addTab(Tab{Kind: KindUser, Title: u.Name, User: &u}, "user-")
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
	if u == *list[i].User {
		return
	}
	list = slices.Clone(list)
	list[i].User = &u
	list[i].Title = u.Name
	m.Tabs.Set(list)
}

func (m *Manager) pushClosed(t Tab, index int) {
	t.Sequence = false
	if len(m.closed) == maxClosed {
		m.closed = slices.Delete(m.closed, 0, 1)
	}
	m.closed = append(m.closed, closedTab{t, index})
}

func (m *Manager) CloseOthers(keep TabID) []TabID {
	return m.CloseMatching(keep, func(int, Tab) bool { return true })
}
func (m *Manager) CloseRight(from TabID) []TabID {
	list := m.Tabs.Peek()
	at := indexOf(list, from)
	return m.CloseMatching(from, func(i int, _ Tab) bool { return i > at })
}

func (m *Manager) CloseMatching(anchor TabID, match func(int, Tab) bool) []TabID {
	list := m.Tabs.Peek()
	at := indexOf(list, anchor)
	if at < 0 {
		return nil
	}
	remove := make(map[TabID]bool)
	// Reopen from left to right so each original insertion index is valid.
	var closed []TabID
	for i := len(list) - 1; i >= 1; i-- {
		if i != at && !list[i].Pinned && match(i, list[i]) {
			remove[list[i].ID] = true
			m.pushClosed(list[i], i)
			closed = append(closed, list[i].ID)
		}
	}
	if len(closed) == 0 {
		return nil
	}
	kept := slices.DeleteFunc(slices.Clone(list), func(t Tab) bool { return remove[t.ID] })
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
	var existing TabID
	if c.tab.Video != nil {
		existing = matchingVideo(list, *c.tab.Video)
	} else if c.tab.User != nil {
		existing = matchingUser(list, c.tab.User.MID)
	}
	if existing != "" {
		return existing, true
	}
	m.Tabs.Set(slices.Insert(slices.Clone(list), min(c.index, len(list)), c.tab))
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

func (m *Manager) Drawer(id TabID) DrawerState {
	t, _ := m.TabByID(id)
	return t.Drawer
}

func (m *Manager) SetDrawer(id TabID, open bool, page DrawerTab) {
	list := m.Tabs.Peek()
	i := indexOf(list, id)
	if i < 0 || list[i].Video == nil {
		return
	}
	if page == "" {
		page = list[i].Drawer.Page
	}
	d := DrawerState{Open: open, Page: page}
	if list[i].Drawer == d {
		return
	}
	list = slices.Clone(list)
	list[i].Drawer = d
	m.Tabs.Set(list)
}

func (m *Manager) SetAudioOnly(id TabID, on bool) {
	list := m.Tabs.Peek()
	i := indexOf(list, id)
	if i < 0 || list[i].Video == nil || list[i].AudioOnly == on {
		return
	}
	list = slices.Clone(list)
	list[i].AudioOnly = on
	m.Tabs.Set(list)
}

func (m *Manager) UpdateVideo(id TabID, fn func(*media.Video)) {
	list := m.Tabs.Peek()
	i := indexOf(list, id)
	if i < 0 || list[i].Video == nil {
		return
	}
	v := *list[i].Video
	fn(&v)
	if v == *list[i].Video {
		return
	}
	list = slices.Clone(list)
	list[i].Video = &v
	list[i].Title = v.Title
	m.Tabs.Set(list)
}

func (m *Manager) OpenNewTab() TabID {
	return m.addTab(Tab{Kind: KindNewTab, Title: "新标签页"}, "new-")
}
