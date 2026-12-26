package app

import (
	"log"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo/ui"
)

// RestoreSessionArg asks the next instance (for example after an in-place
// update relaunch) to restore open tabs even when StartupPage is not "restore".
const RestoreSessionArg = "--restore-session"

func ApplyStartupPage(mgr *tabs.Manager, sessionPath, startupPage string) {
	applyStartupPage(mgr, ReadSession(sessionPath), startupPage)
}

// ReadSession runs before the UI event loop, even if tab restoration is off.
func ReadSession(sessionPath string) store.SessionSnapshot {
	var snap store.SessionSnapshot
	if sessionPath != "" {
		var err error
		snap, err = store.LoadSession(sessionPath)
		if err != nil {
			log.Print(err)
		}
	}
	return snap
}

func applyStartupPage(mgr *tabs.Manager, snap store.SessionSnapshot, startupPage string) {
	switch startupPage {
	case "restore":
		if len(snap.Tabs) > 0 || snap.BrowseSection != "" {
			mgr.RestoreSession(snap)
		}
	case "hot":
		mgr.JumpToBrowse(tabs.SectionHot)
	case "dynamic":
		mgr.JumpToBrowse(tabs.SectionDynamic)
	default:
		mgr.JumpToBrowse(tabs.SectionHome)
	}
}

// AttachSessionPersistence captures immutable snapshots on the UI thread.
// Serialize disk writes so the shutdown snapshot always wins.
func AttachSessionPersistence(mgr *tabs.Manager, sessionPath, startupPage string) func() {
	snap, path, _ := store.LoadForStartup(sessionPath, store.LoadSession)
	return attachSessionPersistence(mgr, path, startupPage, nil, snap, nil)
}

func (a *App) AttachSessionPersistence(sessionPath, startupPage string) func() {
	snap, path, notice := store.LoadForStartup(sessionPath, store.LoadSession)
	a.SetStartupNotices(notice)
	return a.AttachLoadedSession(path, startupPage, snap, nil)
}

// AttachLoadedSession schedules the last disk write on exit. The caller must
// wait for that work after the UI loop ends. A nil worker flushes inline.
func (a *App) AttachLoadedSession(sessionPath, startupPage string, initial store.SessionSnapshot, onExit func(func())) func() {
	return attachSessionPersistence(a.tabs, sessionPath, startupPage, a, initial, onExit)
}

func attachSessionPersistence(mgr *tabs.Manager, sessionPath, startupPage string, a *App, initial store.SessionSnapshot, onExit func(func())) func() {
	if a != nil && a.cfg.Peek().Player.Incognito && startupPage == "restore" {
		startupPage = "home"
	}
	applyStartupPage(mgr, initial, startupPage)
	if a != nil {
		a.initHistory()
	}
	if sessionPath == "" {
		return func() {}
	}
	if a != nil {
		a.dynamicBaseline = initial.DynamicBaseline
		if initial.OpenedVideos != nil {
			a.opened.Set(initial.OpenedVideos)
		}
		if !a.cfg.Peek().Player.Incognito {
			a.dynamicMarks = slices.Clone(initial.DynamicMarks)
			a.searchHistory.Set(initial.SearchHistory)
			a.restoreRecent(initial)
		}
		if startupPage == "restore" {
			if initial.SettingsPage >= 0 && initial.SettingsPage < len(settingsPages) {
				a.settingsPage.Set(initial.SettingsPage)
			}
			for _, t := range initial.Tabs {
				if t.Kind == string(tabs.KindNewTab) && keyword(t.Query) {
					tab := a.searchTab(tabs.TabID(t.ID))
					tab.input.Set(t.Query)
					tab.restoreQuery = t.Query
				}
			}
		}
	}
	snapshot := func() store.SessionSnapshot {
		private := a != nil && a.cfg.Peek().Player.Incognito
		snap := mgr.ExportSessionOptions(private)
		if a == nil {
			snap.OpenedVideos = initial.OpenedVideos
			snap.DynamicBaseline = initial.DynamicBaseline
			snap.DynamicMarks = initial.DynamicMarks
			snap.SearchHistory = initial.SearchHistory
			snap.RecentUID, snap.RecentVideos, snap.HistoryPaused = initial.RecentUID, initial.RecentVideos, initial.HistoryPaused
		} else {
			// Private sessions neither expose nor overwrite earlier opens.
			snap.OpenedVideos = a.opened.Peek()
			snap.DynamicBaseline = a.dynamicBaseline
			if !private {
				snap.DynamicMarks = slices.Clone(a.dynamicMarks)
				snap.SearchHistory = slices.Clone(a.searchHistory.Peek())
				a.captureSession(&snap)
			}
		}
		return snap
	}
	// Scheduling runs on the UI thread. Only writers take writeMu, so a
	// slow disk never blocks scheduling another checkpoint during playback.
	var writeMu sync.Mutex
	var timer *time.Timer
	var generation atomic.Uint64
	var closed bool
	save := func(snap store.SessionSnapshot) {
		if err := store.SaveSession(sessionPath, snap); err != nil {
			log.Print(err)
		}
	}
	schedule := func() {
		if closed {
			return
		}
		snap := snapshot()
		if timer != nil {
			timer.Stop()
		}
		key := generation.Add(1)
		timer = time.AfterFunc(300*time.Millisecond, func() {
			writeMu.Lock()
			defer writeMu.Unlock()
			if key == generation.Load() {
				save(snap)
			}
		})
	}
	prepare := func() func() error {
		if closed {
			return func() error { return nil }
		}
		key := generation.Add(1)
		if timer != nil {
			timer.Stop()
		}
		snap := snapshot()
		return func() error {
			writeMu.Lock()
			defer writeMu.Unlock()
			if generation.Load() != key {
				return nil
			}
			return store.SaveSession(sessionPath, snap)
		}
	}
	if a != nil {
		a.scheduleSessionSave = schedule
		a.prepareSessionWrite = prepare
	}
	private := ui.NewMemo(func() bool { return a != nil && a.cfg.Get().Player.Incognito })
	ui.Effect(func() {
		if a != nil {
			_ = private.Get()
			_ = a.searchHistory.Get()
			_ = a.historyVersion.Get()
			_ = a.opened.Get()
			_ = a.paused.Get()
			_ = a.settingsPage.Get()
			_ = a.ctrl.Status.Get()
			for _, t := range mgr.Tabs.Get() {
				if t.Kind == tabs.KindNewTab {
					_ = a.searchTab(t.ID).state.Get()
				}
			}
		}
		_ = mgr.Tabs.Get()
		_ = mgr.ActiveID.Get()
		_ = mgr.BrowseSec.Get()
		schedule()
	})
	if a != nil {
		// A hot rebuild can terminate the process without running OnClosed.
		ui.Watch(func() int64 { return int64(a.ctrl.Progress.Get() / (15 * time.Second)) }, func(_, _ int64) { schedule() })
	}
	return func() {
		if closed {
			return
		}
		write := prepare()
		closed = true
		run := func() {
			if err := write(); err != nil {
				log.Print(err)
			}
		}
		if onExit != nil {
			onExit(run)
		} else {
			run()
		}
	}
}

func (a *App) captureSession(snap *store.SessionSnapshot) {
	snap.SettingsPage = a.settingsPage.Peek()
	sec := a.tabs.BrowseSec.Peek()
	if a.bili != nil {
		delete(snap.BrowseScroll, string(tabs.SectionDynamic))
	}
	if scroll := a.scroll[sec]; (sec != tabs.SectionDynamic || a.bili == nil) && a.tabs.ActiveID.Peek() == tabs.BrowseTabID && scroll != nil && ui.Untrack(scroll.MaxY) > 0 {
		snap.BrowseScroll[string(sec)] = ui.Untrack(scroll.Y)
	}
	for i := range snap.Tabs {
		t := &snap.Tabs[i]
		if tab := a.searches[tabs.TabID(t.ID)]; tab != nil {
			if d := tab.state.Peek(); d != nil && keyword(d.query) {
				t.Query = d.query
			} else {
				t.Query = tab.restoreQuery
			}
		}
		if t.Video == nil || t.Video.IsLive || t.ID != string(a.tabs.PlayingID.Peek()) {
			continue
		}
		switch a.ctrl.Status.Peek() {
		case player.Playing, player.Paused, player.Ended, player.Buffering:
			t.Video.PositionSec = a.ctrl.Position.Peek().Seconds()
			v := a.video(tabs.TabID(t.ID))
			v.PositionSec = t.Video.PositionSec
			if d := a.ctrl.Duration.Peek(); d > 0 {
				v.DurationSec = d.Seconds()
			}
			a.updateHistory(v)
		}
	}
	a.captureRecent(snap)
}
