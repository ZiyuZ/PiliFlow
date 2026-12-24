package app

import (
	"log"
	"sync"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo/ui"
)

func ApplyStartupPage(mgr *tabs.Manager, sessionPath, startupPage string) {
	switch startupPage {
	case "restore":
		if sessionPath == "" {
			return
		}
		snap, err := store.LoadSession(sessionPath)
		if err != nil {
			log.Print(err)
			return
		}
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
	ApplyStartupPage(mgr, sessionPath, startupPage)
	if sessionPath == "" {
		return func() {}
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
	ui.Effect(func() {
		_ = mgr.Tabs.Get()
		_ = mgr.ActiveID.Get()
		_ = mgr.BrowseSec.Get()
		if closed {
			return
		}
		snap := mgr.ExportSession()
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
		save(mgr.ExportSession())
	}
}
