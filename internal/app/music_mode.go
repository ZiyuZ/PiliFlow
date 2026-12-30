package app

import (
	"fmt"
	"slices"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var loopModes = []string{"off", "single", "list", "shuffle"}
var loopNames = []string{"顺序播放", "单曲循环", "列表循环", "随机播放"}
var aspectModes = []string{"auto", "cover", "fill", "16:9", "4:3"}
var aspectNames = []string{"自动", "裁切铺满", "拉伸", "16:9", "4:3"}

func (a *App) syncLoop() {
	on := !a.video(a.tabs.PlayingID.Peek()).IsLive && a.cfg.Peek().Player.LoopMode == "single" && a.sleepTimer.Peek() != -1
	if on != a.ctrl.Loop.Peek() {
		a.ctrl.SetLoop(on)
	}
}

func loopIcon(mode string) *ui.SVG {
	switch mode {
	case "single":
		return w.Repeat1
	case "shuffle":
		return w.Shuffle
	case "list":
		return w.Repeat
	default:
		return w.ListVideo
	}
}

func (a *App) loopMenu(m *w.Menu) {
	for i, v := range loopModes {
		m.Radio(loopNames[i], a.cfg.Get().Player.LoopMode == v).OnClick(func() { a.change(func(c *store.Config) { c.Player.LoopMode = v }) })
	}
}

func (a *App) cycleLoop() {
	a.change(func(c *store.Config) {
		c.Player.LoopMode = loopModes[(slices.Index(loopModes, c.Player.LoopMode)+1)%len(loopModes)]
	})
}

func (a *App) modeTab() tabs.TabID {
	if id := a.tabs.PlayingID.Get(); id != "" {
		return id
	}
	// A restored tab can be visible before the user resumes playback.
	return a.tabs.ActiveID.Get()
}

func (a *App) toggleAudio() { a.setAudio(!a.audioMode.Peek()) }

func (a *App) setAudio(on bool) {
	if on {
		a.closePip()
	} else {
		a.chapterLoop.Set(-1)
	}
	a.tabs.SetAudioOnly(a.modeTab(), on)
	a.ctrl.SetAudioOnly(a.backgroundAudio())
}

func (a *App) chapters() []bili.VideoChapter {
	if b := a.live.Get(); b.isVOD() {
		return b.vod.chapters.Get()
	}
	return nil
}

func activeChapter(ch []bili.VideoChapter, pos float64) int {
	for i := len(ch) - 1; i >= 0; i-- {
		if pos >= ch[i].From {
			return i
		}
	}
	return -1
}

func (a *App) stepChapter(delta int) bool {
	ch := a.chapters()
	if !a.audioMode.Peek() || len(ch) < 2 {
		return false
	}
	i := activeChapter(ch, a.ctrl.Position.Peek().Seconds()) + delta
	if i < 0 || i >= len(ch) {
		return false
	}
	a.chapterLoop.Set(-1)
	a.seek(seconds(ch[i].From))
	return true
}

func (a *App) wrapChapter(pos time.Duration) {
	i := a.chapterLoop.Peek()
	if i < 0 {
		return
	}
	ch := a.chapters()
	if i < len(ch) && ch[i].To > ch[i].From+.15 && pos.Seconds() >= ch[i].To-.15 {
		a.seekWithinChapter(seconds(ch[i].From))
	}
}

type loopRange struct {
	from, to time.Duration
	set      bool
}

func (a *App) rangeMenu(m *w.Menu) {
	r := a.loopRange.Get()
	title := "设置起点 A"
	if r.set {
		title += " · " + stamp(r.from)
	}
	m.Item(title).OnClick(func() {
		a.chapterLoop.Set(-1)
		a.loopRange.Set(loopRange{from: a.ctrl.Position.Peek(), set: true})
		a.toast("已设置起点 A，请选择终点 B")
	})
	title = "设置终点 B"
	if r.to > r.from {
		title += " · " + stamp(r.to)
	}
	m.Item(title).Disabled(!r.set).OnClick(func() {
		r.to = a.ctrl.Position.Peek()
		if r.to-r.from < time.Second {
			a.toast("终点 B 至少要比起点 A 晚 1 秒")
			return
		}
		a.loopRange.Set(r)
		a.seek(r.from)
	})
	m.Item("清除区间").Disabled(!r.set).OnClick(func() { a.loopRange.Set(loopRange{}) })
}
func (a *App) watchModes() {
	hidden := ui.Current().WindowHidden()
	ui.Effect(func() {
		factor := 1.0
		if !a.pipOpen.Get() && (hidden.Get() || a.tabs.ActiveID.Get() != a.tabs.PlayingID.Get()) {
			factor = float64(a.cfg.Get().Player.BackgroundVolume) / 100
		}
		a.ctrl.SetVolumeFactor(factor)
	})
	type mediaPart struct {
		id  tabs.TabID
		cid int64
	}
	ui.Watch(func() mediaPart { id := a.tabs.PlayingID.Get(); return mediaPart{id, a.video(id).CID} }, func(_, _ mediaPart) { a.loopRange.Set(loopRange{}) })
	ui.Watch(func() bool {
		return a.cfg.Get().Player.AutoPlayNext == "queue" && a.cfg.Get().Player.LoopMode == "off" && !a.video(a.tabs.PlayingID.Get()).IsLive
	}, func(ok, _ bool) {
		if !ok && a.sleepTimer.Peek() == -2 {
			a.sleepTimer.Set(0)
		}
	})
	ui.Watch(func() bool {
		r := a.loopRange.Get()
		return r.set && r.to > r.from && a.ctrl.Status.Get() == player.Playing && a.ctrl.Position.Get() >= r.to
	}, func(hit, _ bool) {
		if hit {
			a.seek(a.loopRange.Peek().from)
		}
	})

	ctx := ui.Current()
	ui.Watch(func() time.Duration {
		if a.chapterLoop.Get() < 0 {
			return -1
		}
		return a.ctrl.Position.Get()
	}, func(pos, _ time.Duration) {
		if pos >= 0 {
			a.wrapChapter(pos)
		}
	})
	ui.Watch(a.ctrl.Status.Get, func(st, _ player.BackendStatus) {
		if st == player.Ended {
			id := a.tabs.PlayingID.Peek()
			v := a.video(id)
			if id != "" && a.cfg.Peek().Player.AutoRemoveLater && a.canRecordHistory() && a.auth.Peek().IsSignedIn() && a.startedTab == id && !v.IsLive && !v.IsPGC && queueIndex(a.watchLater.Peek(), v.ID) >= 0 {
				if b := a.live.Peek(); b.isVOD() && b.id == id && !b.isPreview() {
					if d := b.vod.detail.Peek(); d != nil && v.PartIndex+1 >= len(d.Pages) {
						a.removeLibraryItem(tabs.SectionWatchLater, v)
					}
				}
			}
			if a.sleepTimer.Peek() == -2 && id != "" && !v.IsLive && a.nextAt(id, 0, true) == (nextVideo{}) {
				a.sleepStop = true
				a.sleepTimer.Set(0)
				mygo.App.Quit()
				return
			}
		}
		if st == player.Ended && a.sleepTimer.Peek() == -1 {
			a.expireSleep()
		} else if st == player.Playing {
			a.sleepStop = false
		}
	})
	var deadline time.Time
	var expected int
	var cancel func()
	ui.Watch(a.sleepTimer.Get, func(n, _ int) {
		if cancel != nil {
			cancel()
			cancel = nil
		}
		if n > 0 {
			// Use elapsed time so stalled frames do not extend the timer.
			if n != expected || deadline.IsZero() {
				deadline = ctx.Now().Add(time.Duration(n) * time.Second)
			}
			cancel = ctx.After(time.Second, func() {
				remaining := deadline.Sub(ctx.Now())
				if remaining <= 0 {
					a.expireSleep()
				} else {
					expected = int((remaining + time.Second - 1) / time.Second)
					a.sleepTimer.Set(expected)
				}
			})
		} else {
			deadline = time.Time{}
			expected = 0
		}
	})
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
}

func (a *App) expireSleep() {
	a.sleepStop = true
	a.sleepTimer.Set(0)
	a.userPause()
	a.syncLoop()
	if a.toast != nil {
		a.toast("定时结束，已暂停播放")
	}
}

func (a *App) sleepMenu(m *w.Menu) {
	for i, n := range []int{0, -1, -2, 900, 1800, 3600} {
		m.Radio([]string{"关闭", "播完当前视频后停止", "连播结束后退出应用", "15 分钟后暂停", "30 分钟后暂停", "60 分钟后暂停"}[i], a.sleepTimer.Get() == n).OnClick(func() {
			if n == -2 && (a.cfg.Peek().Player.AutoPlayNext == "off" || a.cfg.Peek().Player.LoopMode != "off" || a.cfg.Peek().Player.AutoPlayNext == "related" || a.video(a.tabs.PlayingID.Peek()).IsLive) {
				if a.video(a.tabs.PlayingID.Peek()).IsLive {
					a.toast("直播不支持连播结束后退出")
				} else {
					a.toast("请先开启「顺序连播」，并将播放模式设为「顺序播放」")
				}
				return
			}
			if n < 0 {
				a.loopRange.Set(loopRange{})
				a.chapterLoop.Set(-1)
			}
			a.sleepTimer.Set(n)
			a.syncLoop()
		})
	}
}

func (a *App) timerLabel() string {
	n := a.sleepTimer.Get()
	if n == -2 {
		return "连播结束退出"
	}
	if n < 0 {
		return "播完停止"
	}
	if n == 0 {
		return "睡眠定时器"
	}
	return fmt.Sprintf("%02d:%02d 后暂停", n/60, n%60)
}

func (a *App) audioQueue(sec tabs.BrowseSection) {
	var videos []media.Video
	if sec == tabs.SectionWatchLater {
		videos = sortedLater(a.watchLater.Peek(), a.watchOrder.Peek())
	} else if f := a.feeds[sec]; f != nil {
		if d := f.state.Peek(); d != nil {
			for _, item := range d.items {
				videos = append(videos, snapshot(item))
			}
		}
	}
	if len(videos) > 0 {
		a.setQueue(sections[sec].title, videos)
		a.queueAudio = true
		id := a.openVideoTab(videos[0])
		a.tabs.SetAudioOnly(id, true)
		a.playQueueTab(id, false)
	} else {
		a.toast("暂无可播放的视频")
	}
}
