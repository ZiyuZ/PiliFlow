package app

import (
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo/ui"
)

type navEntry struct {
	tabID     tabs.TabID
	browseSec tabs.BrowseSection
}
type navHistory struct {
	autoFrom   tabs.TabID
	items      []navEntry
	index      int
	navigating bool
	version    *ui.Signal[int]
}

func (a *App) initHistory() {
	a.nav = navHistory{items: []navEntry{{tabs.BrowseTabID, a.tabs.BrowseSec.Peek()}}, version: ui.NewSignal(0)}
}

func (a *App) recordNav(e navEntry) {
	h := &a.nav
	if h.version == nil || h.navigating || h.items[h.index] == e {
		return
	}
	h.autoFrom = ""
	h.items = append(h.items[:h.index+1], e)
	if len(h.items) > 64 {
		h.items = h.items[1:]
	}
	h.index = len(h.items) - 1
	h.version.Set(h.version.Peek() + 1)
}

// TabByID tracks the tab list, so closing one or many tabs updates both buttons.
func (a *App) navTarget(delta int) int {
	h := &a.nav
	if h.version == nil {
		return -1
	}
	h.version.Get()
	for i := h.index + delta; i >= 0 && i < len(h.items); i += delta {
		e := h.items[i]
		if e == h.items[h.index] {
			continue
		}
		if e.tabID == tabs.BrowseTabID {
			return i
		}
		if _, ok := a.tabs.TabByID(e.tabID); ok {
			return i
		}
	}
	return -1
}

func (a *App) canGoBack() bool { return a.navTarget(-1) >= 0 }

func (a *App) canGoForward() bool { return a.navTarget(1) >= 0 }

func (a *App) goBack() { a.stepNav(-1, false) }

func (a *App) goForward() { a.stepNav(1, false) }

// Only cross the start of a video after an automatic transition. The
// previous tab may have been closed, or the queue reordered since EOF.
func (a *App) canUndoAdvance() bool {
	h := &a.nav
	return h.autoFrom != "" && h.index > 0 && h.items[h.index-1].tabID == h.autoFrom &&
		h.items[h.index].tabID == a.tabs.PlayingID.Peek() && a.tabs.ActiveID.Peek() == a.tabs.PlayingID.Peek() &&
		a.playIntent[h.autoFrom] == finished && !a.audioMode.Peek()
}

func (a *App) undoAdvance() bool {
	if !a.canUndoAdvance() {
		return false
	}
	a.stepNav(-1, true)
	return true
}

func (a *App) stepNav(delta int, play bool) {
	i := a.navTarget(delta)
	if i < 0 {
		return
	}
	h := &a.nav
	h.autoFrom = ""
	h.index, h.navigating = i, true
	defer func() { h.navigating = false; h.version.Set(h.version.Peek() + 1) }()
	e := h.items[i]
	if e.tabID == tabs.BrowseTabID {
		a.jump(e.browseSec)
	} else {
		a.focusTab(e.tabID, play)
	}
}
