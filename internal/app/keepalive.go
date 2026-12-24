package app

import (
	"slices"

	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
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
	a.dropWarm(id)
	delete(a.userPaused, id)
}

func (a *App) clearWarm() {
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
		a.dropWarm(a.warmOrder[0])
	}
}

func (a *App) parkPlayback() {
	id := a.tabs.PlayingID.Peek()
	if id == "" {
		return
	}
	a.ctrl.Pause()
	b := a.live.Peek()
	// The engine's EOF state is lost if this slot is later evicted.
	if !b.isLive() && a.ctrl.Status.Peek() == player.Ended {
		a.userPaused[id] = true
	}
	a.live.Set(nil)
	// Local files have no online session but can keep their loaded slot.
	if (b == nil || healthyVOD(b)) && a.ctrl.HasWarmSlot(string(id)) {
		a.warmPlaybacks[id] = b
		a.warmOrder = append(a.warmOrder, id)
		return
	}
	if b != nil {
		b.cancel()
	}
	a.ctrl.DropSlot(string(id))
}

func (a *App) activatePlayback(id tabs.TabID, v tabs.VideoSnapshot) bool {
	b, ok := a.warmPlaybacks[id]
	if ok && (v.IsLive || (b != nil && !healthyVOD(b))) {
		a.dropWarm(id)
		ok = false
	}
	if ok {
		a.takeWarm(id)
	}
	a.trimWarm(effectiveKeepAlive(a.cfg.Peek()) - 1)
	if a.ctrl.ActivateSlot(string(id)) && ok {
		a.live.Set(b)
		a.ctrl.SetAudioOnly(a.audioMode.Peek())
		a.syncLoop()
		a.restorePlay(id)
		return true
	}
	if ok && b != nil {
		b.cancel()
	}
	return false
}

func (a *App) loadMedia(id tabs.TabID, src player.MediaSource) error {
	if a.userPaused[id] {
		return a.ctrl.LoadPaused(src)
	}
	return a.ctrl.Load(src)
}

func (a *App) restorePlay(id tabs.TabID) {
	if a.userPaused[id] || a.ctrl.Status.Peek() == player.Ended {
		a.ctrl.Pause()
		return
	}
	a.ctrl.Play()
}

func (a *App) userPlay() {
	if id := a.tabs.PlayingID.Peek(); id != "" {
		a.userPaused[id] = false
	}
	a.ctrl.Play()
}

func (a *App) togglePlaying() {
	id := a.tabs.PlayingID.Peek()
	if id == "" {
		return
	}
	switch a.ctrl.Status.Peek() {
	case player.Paused, player.Ended:
		a.userPlay()
	case player.Loading, player.Buffering:
		a.userPaused[id] = !a.userPaused[id]
		a.restorePlay(id)
	case player.Playing:
		a.userPaused[id] = true
		a.ctrl.Pause()
	default:
		a.ctrl.TogglePlay()
	}
}
