package app

import (
	"log"
	"sync"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo/ui"
)

// RestoreSessionArg asks the next instance (for example after an in-place
// update relaunch) to restore open tabs even when StartupPage is not "restore".
const RestoreSessionArg = "--restore-session"

func ApplyStartupPage(mgr *tabs.Manager, sessionPath, startupPage string) {
	applyStartupPage(mgr, sessionPath, startupPage)
}

// Read the baseline even when startup does not restore the previous tabs.
func applyStartupPage(mgr *tabs.Manager, sessionPath, startupPage string) store.SessionSnapshot {
	var snap store.SessionSnapshot
	if sessionPath != "" {
		var err error
		snap, err = store.LoadSession(sessionPath)
		if err != nil {
			log.Print(err)
		}
	}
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
	return snap
}

// AttachSessionPersistence captures immutable snapshots on the UI thread.
// Serialize disk writes so the shutdown snapshot always wins.
func AttachSessionPersistence(mgr *tabs.Manager, sessionPath, startupPage string) func() {
	return attachSessionPersistence(mgr, sessionPath, startupPage, nil)
}

func (a *App) AttachSessionPersistence(sessionPath, startupPage string) func() {
	return attachSessionPersistence(a.tabs, sessionPath, startupPage, a)
}

func attachSessionPersistence(mgr *tabs.Manager, sessionPath, startupPage string, a *App) func() {
	initial := applyStartupPage(mgr, sessionPath, startupPage)
	if a != nil {
		a.initHistory()
	}
	if sessionPath == "" {
		return func() {}
	}
	if a != nil {
		a.dynamicBaseline = initial.DynamicBaseline
		a.searchHistory.Set(initial.SearchHistory)
	}
	snapshot := func() store.SessionSnapshot {
		private := a != nil && a.cfg.Peek().Player.Incognito
		snap := mgr.ExportSessionOptions(private)
		snap.DynamicBaseline = initial.DynamicBaseline
		snap.SearchHistory = initial.SearchHistory
		if a != nil {
			snap.DynamicBaseline = a.dynamicBaseline
			if private {
				snap.SearchHistory = nil
			} else {
				snap.SearchHistory = a.searchHistory.Peek()
			}
		}
		return snap
	}
	var mu sync.Mutex
	var timer *time.Timer
	var generation uint64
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
		mu.Lock()
		defer mu.Unlock()
		if timer != nil {
			timer.Stop()
		}
		generation++
		key := generation
		timer = time.AfterFunc(300*time.Millisecond, func() {
			mu.Lock()
			defer mu.Unlock()
			if key == generation {
				save(snap)
			}
		})
	}
	saveNow := func() {
		snap := snapshot()
		mu.Lock()
		defer mu.Unlock()
		if closed {
			return
		}
		generation++
		if timer != nil {
			timer.Stop()
		}
		save(snap)
	}
	if a != nil {
		a.scheduleSessionSave = schedule
		a.flushSessionNow = saveNow
	}
	ui.Effect(func() {
		if a != nil {
			_ = a.cfg.Get().Player.Incognito
			_ = a.searchHistory.Get()
		}
		_ = mgr.Tabs.Get()
		_ = mgr.ActiveID.Get()
		_ = mgr.BrowseSec.Get()
		schedule()
	})
	return func() {
		mu.Lock()
		defer mu.Unlock()
		if closed {
			return
		}
		closed = true
		generation++
		if timer != nil {
			timer.Stop()
		}
		save(snapshot())
	}
}
