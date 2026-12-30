package app

import "github.com/ZiyuZ/PiliFlow/internal/tabs"

// A snapshot keeps the sequence stable across refreshes and account feed updates.
func (a *App) startContinuous() {
	f := a.feeds[tabs.SectionHome].state.Peek()
	if f == nil || len(f.items) == 0 {
		a.toast("推荐加载完成后即可连续观看")
		return
	}
	videos := a.visibleHomeVideos(len(f.items))
	if len(videos) == 0 {
		a.toast("没有可以播放的推荐视频")
		return
	}
	a.continuousVideos = videos
	v := videos[0]
	v.DrawerTab = tabs.DrawerTabQueue
	if a.continuousTab == "" {
		a.continuousTab = a.tabs.OpenSequence(v)
		a.focusTab(a.continuousTab, true)
		return
	}
	a.replaceContinuous(v)
}

func (a *App) continuousActive() bool {
	return a.continuousTab != "" && a.tabs.ActiveID.Peek() == a.continuousTab && a.tabs.PlayingID.Peek() == a.continuousTab
}

func (a *App) stepContinuous(delta int) bool {
	if !a.continuousActive() {
		return false
	}
	i := queueIndex(a.continuousVideos, a.video(a.continuousTab).ID) + delta
	if i >= 0 && i < len(a.continuousVideos) {
		a.replaceContinuous(a.continuousVideos[i])
	} else if i < 0 {
		a.toast("已经是第一条")
	} else {
		a.toast("已经是最后一条")
	}
	return true
}

func (a *App) replaceContinuous(v tabs.VideoSnapshot) {
	id := a.continuousTab
	prev := a.video(id)
	v.DrawerTab, v.DrawerOpen = prev.DrawerTab, prev.DrawerOpen
	if a.tabs.PlayingID.Peek() == id {
		a.rememberPosition()
		a.endPlayback()
		a.ctrl.DropSlot(string(id))
		a.tabs.ClearPlaying()
	} else {
		a.dropWarm(id)
	}
	if id == a.coldID {
		a.coldID = ""
	}
	delete(a.savedVOD, id)
	a.media.forget(id)
	delete(a.pendingComment, id)
	delete(a.linkJump, id)
	a.tabs.UpdateVideo(id, func(out *tabs.VideoSnapshot) { *out = v })
	a.playIntent[id] = resumeOnReturn
	a.focusTab(id, true)
}
