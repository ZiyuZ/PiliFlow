package app

import (
	"slices"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
)

// A temporary background pause leaves the tab's intent unchanged. EOF must
// survive slot eviction and differs from a pause when the user presses play.
type playIntent uint8

const (
	resumeOnReturn playIntent = iota
	stayPaused
	finished
)

func effectiveKeepAlive(cfg store.Config) int {
	if cfg.Appearance.LiteMode {
		return 1
	}
	return min(5, max(1, cfg.Player.KeepAliveTabs))
}

// PoolBackend.Load selects a slot by source ID. Standalone backends retain the media ID.
func (a *App) sourceID(id tabs.TabID, media string) string {
	if a.pooled {
		return string(id)
	}
	return media
}

func healthyVOD(b *playback) bool {
	return b.isVOD() && b.ctx.Err() == nil && b.stream.Peek() != nil && b.stream.Peek().err == nil
}

func (a *App) takeWarm(id tabs.TabID) *playback {
	if timer := a.warmTimers[id]; timer != nil {
		timer.Stop()
		delete(a.warmTimers, id)
	}
	b := a.warmPlaybacks[id]
	delete(a.warmPlaybacks, id)
	if i := slices.Index(a.warmOrder, id); i >= 0 {
		a.warmOrder = slices.Delete(a.warmOrder, i, i+1)
	}
	return b
}

func (a *App) dropWarm(id tabs.TabID) {
	if b := a.takeWarm(id); b != nil {
		b.cancel()
	}
	a.ctrl.DropSlot(string(id))
}

func (a *App) forgetTab(id tabs.TabID) {
	a.releaseVideoTab(id)
	a.cancelTabClose(id)
	if a.nav.autoFrom == id {
		a.nav.autoFrom = ""
	}
	if a.continuousTab == id {
		a.continuousTab = ""
		a.continuousVideos = nil
	}
	delete(a.linkJump, id)
	delete(a.pendingComment, id)
	if a.coldID == id {
		a.coldID = ""
	}
	a.dropWarm(id)
	delete(a.playIntent, id)
	delete(a.tabOrigin, id)
	a.dropUser(id)
	if f := a.searches[id]; f != nil {
		f.reset()
		delete(a.searches, id)
	}
}

func (a *App) clearWarm() {
	for id, d := range a.tabData {
		d.cancel()
		delete(a.tabData, id)
	}
	a.resources = newVideoResources()
	a.media.reset()
	for id := range a.warmPlaybacks {
		a.dropWarm(id)
	}
}

func (a *App) resizePool(n int) {
	// Reserve one slot for the current tab, including a pending load or live room.
	if a.tabs.PlayingID.Peek() != "" {
		a.trimWarm(n - 1)
	} else {
		a.trimWarm(n)
	}
	a.ctrl.SetMaxSlots(n)
}

func (a *App) trimWarm(limit int) {
	for len(a.warmOrder) > limit {
		a.evictWarm(a.warmOrder[0])
	}
}

// The pool budget bounds the number of engines, but each idle one can
// still hold a decoder, demuxer cache and a device for the whole session.
const warmIdleTimeout = 3 * time.Minute
const recentIdleTimeout = 10 * time.Minute

func (a *App) expireWarmAfterIdle(id tabs.TabID, delay time.Duration) {
	ctx, post := a.lifetime, a.post
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		if ctx.Err() != nil {
			return
		}
		post(func() {
			// A tab may already have been reused and parked again.
			if ctx.Err() == nil && a.warmTimers[id] == timer && id != a.tabs.PlayingID.Peek() {
				if delay == warmIdleTimeout && len(a.warmOrder) > 0 && a.warmOrder[len(a.warmOrder)-1] == id {
					a.expireWarmAfterIdle(id, recentIdleTimeout-warmIdleTimeout)
					return
				}
				a.evictWarm(id)
			}
		})
	})
	a.warmTimers[id] = timer
}

func (a *App) parkPlayback() {
	a.coldID = ""
	id := a.tabs.PlayingID.Peek()
	if id == "" {
		return
	}
	a.ctrl.Pause()
	b := a.live.Peek()
	a.rememberEnd(id)
	a.live.Set(nil)
	// Local files have no online session but can keep their loaded slot.
	if (b == nil || healthyVOD(b)) && a.ctrl.HasWarmSlot(string(id)) {
		a.warmPlaybacks[id] = b
		a.warmOrder = append(a.warmOrder, id)
		if effectiveKeepAlive(a.cfg.Peek()) > 1 {
			a.expireWarmAfterIdle(id, warmIdleTimeout)
		}
		return
	}
	if b != nil {
		a.savePlayback(b)
		b.cancel()
	}
	a.ctrl.DropSlot(string(id))
}

func (a *App) activatePlayback(id tabs.TabID, v media.Video) bool {
	b, ok := a.warmPlaybacks[id]
	if ok && (v.IsLive || (b != nil && !healthyVOD(b))) {
		a.dropWarm(id)
		ok = false
	}
	if ok {
		a.takeWarm(id)
	}
	// Reserve first: a full pool can recycle its LRU engine instead of closing
	// it just before another instance is needed.
	warm := a.ctrl.ActivateSlot(string(id), a.audioMode.Peek())
	a.trimWarm(effectiveKeepAlive(a.cfg.Peek()) - 1)
	if warm && ok {
		a.live.Set(b)
		a.syncLoop()
		a.restorePlay(id)
		return true
	}
	if ok && b != nil {
		a.savePlayback(b)
		b.cancel()
	}
	return false
}

func (a *App) rememberEnd(id tabs.TabID) {
	if id == a.tabs.PlayingID.Peek() && a.ctrl.Status.Peek() == player.Ended && !a.live.Peek().isLive() {
		a.playIntent[id] = finished
	}
}

func (a *App) prepareColdSlot(id tabs.TabID) bool {
	create, install := a.ctrl.ColdSlot()
	if create == nil {
		return false
	}
	a.coldID = id
	a.coldGeneration++
	gen, ctx, post := a.coldGeneration, a.lifetime, a.post
	v := a.video(id)
	var ready chan struct{}
	if a.bili != nil && !v.IsLive && v.IsOnlineVideo() {
		ready = make(chan struct{})
		a.beginVOD(id, v, ready)
	}
	a.finish(func() {
		backend, err := create()
		// If the event loop exits before the callback runs, the worker
		// still owns the native backend and must release it.
		release := func() {
			if backend != nil && err == nil {
				_ = backend.Close()
			}
		}
		if ctx.Err() != nil {
			release()
			return
		}
		accepted := make(chan bool, 1)
		post(func() {
			if ctx.Err() != nil || gen != a.coldGeneration || a.coldID != id || a.tabs.PlayingID.Peek() != id {
				accepted <- false
				return
			}
			a.coldID = ""
			ok := install(backend, err)
			accepted <- ok
			if !ok {
				return
			}
			if ready != nil {
				close(ready)
			} else {
				a.startMedia(id, a.video(id))
			}
		})
		select {
		case ok := <-accepted:
			if !ok {
				release()
			}
		case <-ctx.Done():
			// Cancellation and installation are serialized on the UI thread.
			select {
			case ok := <-accepted:
				if ok {
					return
				}
			default:
			}
			release()
		}
	})
	return true
}

func (a *App) loadMedia(id tabs.TabID, src player.MediaSource) error {
	a.ctrl.SetAudioOnly(a.backgroundAudio())
	if a.playIntent[id] != resumeOnReturn || (a.tabs.ActiveID.Peek() != id && !a.allowBackgroundPlayback()) {
		return a.ctrl.LoadPaused(src)
	}
	err := a.ctrl.Load(src)
	if err == nil {
		a.playbackStarted()
	}
	return err
}

func (a *App) restorePlay(id tabs.TabID) {
	if a.playIntent[id] != resumeOnReturn {
		a.ctrl.Pause()
		return
	}
	a.ctrl.Resume()
	a.playbackStarted()
	a.rememberEnd(id)
}

func (a *App) userPause() {
	if id := a.tabs.PlayingID.Peek(); id != "" && a.playIntent[id] != finished {
		a.playIntent[id] = stayPaused
	}
	a.ctrl.Pause()
}

// A finished tab can show its end state without owning a player.
func (a *App) playbackEnded(id tabs.TabID) bool {
	if id != "" && a.readingTab(id) {
		return a.playIntent[id] == finished
	}
	return id != "" && id == a.tabs.PlayingID.Get() && (a.ctrl.Status.Get() == player.Ended || a.playIntent[id] == finished) && a.ctrl.Source.Get().Kind != player.KindLive
}

// Generic play commands must never turn an ended video into a replay.
func (a *App) userPlay() {
	id := a.tabs.PlayingID.Peek()
	if id == "" || a.playbackEnded(id) {
		return
	}
	a.playIntent[id] = resumeOnReturn
	a.ctrl.Resume()
}

func (a *App) togglePlaying() {
	id := a.tabs.PlayingID.Peek()
	if id == "" || a.playbackEnded(id) {
		return
	}
	switch a.ctrl.Status.Peek() {
	case player.Paused:
		a.userPlay()
	case player.Loading, player.Buffering:
		if a.playIntent[id] == resumeOnReturn {
			a.userPause()
		} else {
			a.userPlay()
		}
	case player.Playing:
		a.userPause()
	default:
		a.ctrl.TogglePlay()
	}
}
