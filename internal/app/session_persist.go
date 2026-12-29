package app

import (
	"log"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/dev"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo/ui"
)

// RestoreSessionArg asks the next instance (for example after an in-place
// update relaunch) to restore open tabs even when StartupPage is not "restore".
const RestoreSessionArg = "--restore-session"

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

// AttachLoadedSession receives the snapshot loaded before the event loop.
// Capture only immutable values on the UI thread, including at shutdown.
func (a *App) AttachLoadedSession(sessionPath, startupPage string, initial store.SessionSnapshot, onExit func(func())) func() {
	if a.cfg.Peek().Player.Incognito && startupPage == "restore" {
		startupPage = "home"
	}
	mgr := a.tabs
	if initial.BrowseSection == string(tabs.SectionDevPreview) && !dev.Enabled() {
		initial.BrowseSection = string(tabs.SectionHome)
	}
	a.workingRoutes = routePreference{video: max(0, initial.VideoRoute), audio: max(0, initial.AudioRoute)}
	applyStartupPage(mgr, initial, startupPage)
	a.initHistory()
	if sessionPath == "" {
		return func() {}
	}
	a.otherHistories = initial.OtherHistories
	a.bookmarkVideos = initial.BookmarkVideos
	a.restoreHistory(initial.SessionHistory)
	if initial.Viewing != nil {
		a.viewing.Set(initial.Viewing)
	}
	if initial.Bookmarks != nil {
		a.bookmarks.Set(initial.Bookmarks)
	}
	if initial.OpenedVideos != nil {
		a.opened.Set(initial.OpenedVideos)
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

	snapshot := func() store.SessionSnapshot {
		private := a.cfg.Peek().Player.Incognito
		snap := mgr.ExportSessionOptions(private)
		snap.VideoRoute, snap.AudioRoute = a.workingRoutes.video, a.workingRoutes.audio
		snap.OpenedVideos = a.opened.Peek()
		snap.Bookmarks = a.bookmarks.Peek()
		snap.Viewing = a.viewing.Peek()
		snap.BookmarkVideos = a.bookmarkVideos
		if !private {
			a.captureSession(&snap)
		}
		snap.SessionHistory = a.saveHistory()
		snap.OtherHistories = a.otherHistories
		return snap
	}
	saver := store.NewSaver(sessionPath, store.SaveSession, func(err error) { log.Print(err) })
	closed := false
	schedule := func() {
		if !closed {
			saver.Schedule(snapshot())
		}
	}
	a.scheduleSessionSave = schedule
	a.prepareSessionWrite = func() func() error { return saver.PrepareFlush(snapshot()) }
	private := ui.NewMemo(func() bool { return a.cfg.Get().Player.Incognito })
	// Capturing a session also publishes the latest playback position.
	// Keep that write in the watch callback, outside dependency tracking.
	checkpoint := ui.NewMemo(func() int64 { return int64(a.ctrl.Progress.Get() / (15 * time.Second)) })
	ui.WatchFunc(func() int64 {
		_ = private.Get()
		_ = a.searchHistory.Get()
		_ = a.historyVersion.Get()
		_ = a.opened.Get()
		_ = a.bookmarks.Get()
		_ = a.queue.Get()
		_ = a.paused.Get()
		_ = a.settingsPage.Get()
		_ = a.ctrl.Status.Get()
		for _, t := range mgr.Tabs.Get() {
			if t.Kind == tabs.KindNewTab {
				_ = a.searchTab(t.ID).state.Get()
			}
		}
		_ = mgr.ActiveID.Get()
		_ = mgr.BrowseSec.Get()
		return checkpoint.Get()
	}, func(_, _ int64) { schedule() }, nil)
	return func() {
		if closed {
			return
		}
		closed = true
		last := snapshot()
		run := func() {
			if err := saver.Close(last); err != nil {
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
		if t.Video == nil || t.Video.IsLive || t.ID != string(a.tabs.PlayingID.Peek()) || a.live.Peek().isPreview() {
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
}
