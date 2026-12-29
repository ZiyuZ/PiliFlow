package app

import (
	"fmt"
	"maps"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const upNextWidth = 310

const tabCloseDelay = 3 * time.Second

type tabCloseTimer struct {
	deadline time.Time
	cancel   func()
}

func (a *App) cancelTabClose(id tabs.TabID) {
	pending := a.pendingTabClose.Peek()
	if timer, ok := pending[id]; ok {
		timer.cancel()
		next := maps.Clone(pending)
		delete(next, id)
		a.pendingTabClose.Set(next)
	}
}

func (a *App) delayTabClose(ctx *ui.Context, id tabs.TabID) {
	a.cancelTabClose(id)
	next := maps.Clone(a.pendingTabClose.Peek())
	deadline := ctx.Now().Add(tabCloseDelay)
	cancel := ctx.After(tabCloseDelay, func() {
		if a.pendingTabClose.Peek()[id].deadline != deadline {
			return
		}
		a.cancelTabClose(id)
		p := a.cfg.Peek().Player
		if p.PreviousTabOnAdvance == "delay" && p.AutoPlayNext != "off" && id != a.tabs.ActiveID.Peek() && id != a.tabs.PlayingID.Peek() {
			a.closeTab(id)
		}
	})
	next[id] = tabCloseTimer{deadline, cancel}
	a.pendingTabClose.Set(next)
}

// Only the end-of-video countdown owns automatic closing. A manual Next
// command shares playNext but can leave a partially watched video behind.
func (a *App) autoAdvance(ctx *ui.Context, id tabs.TabID, n nextVideo) {
	p := a.cfg.Peek().Player
	// In these modes the open tabs themselves can be the repeating playlist.
	tabLoop := (p.LoopMode == "list" || p.LoopMode == "shuffle") && len(a.queue.Peek()) == 0 && len(a.defaultEpisodes(id)) == 0
	a.playNext(id, n)
	if next := a.tabs.PlayingID.Peek(); next == "" || next == id || next != a.tabs.ActiveID.Peek() {
		return
	}
	a.nav.autoFrom = id
	if old, ok := a.tabs.TabByID(id); !ok || old.Pinned || tabLoop || p.AutoPlayNext == "off" {
		return
	}
	switch p.PreviousTabOnAdvance {
	case "close":
		a.closeTab(id)
	case "delay":
		// This timer outlives the outgoing player view. Returning to the tab
		// cancels it even if the user switches away again before it fires.
		a.delayTabClose(ctx, id)
	}
}

func (a *App) upNext(id tabs.TabID, p theme.Palette, skip *ui.Signal[int]) {
	ctx := ui.Current()
	seconds := ui.NewSignal(3)
	var preload <-chan *nextLoad
	cancel := func() { skip.Set(-1) }
	// Mounting an already ended tab must not restart a cancelled countdown.
	canAdvance := func() bool {
		p := a.cfg.Get().Player
		if b := a.live.Get(); b.isVOD() && b.id == id && b.vod.preview {
			return false
		}
		return !a.sleepStop && a.sleepTimer.Get() != -1 && p.LoopMode != "single" && (id == a.continuousTab || p.AutoPlayNext != "off")
	}
	previous := a.ctrl.Status.Peek()
	ui.Watch(a.ctrl.Status.Get, func(status, _ player.BackendStatus) {
		if status == player.Ended && previous != player.Ended && a.playIntent[id] == resumeOnReturn {
			if canAdvance() && a.nextAt(id, 0, true) != (nextVideo{}) {
				skip.Set(0)
			} else if a.full.Peek() && a.cfg.Peek().Player.ExitFullscreen && a.cfg.Peek().Player.LoopMode != "single" && a.tabs.ActiveID.Peek() == id {
				a.fullscreen()
			}
		} else {
			cancel()
		}
		previous = status
	})
	candidate := ui.NewMemo(func() nextVideo {
		if skip.Get() < 0 || a.tabs.ActiveID.Get() != id || a.ctrl.Status.Get() != player.Ended || !canAdvance() {
			return nextVideo{}
		}
		return a.nextAt(id, skip.Get(), true)
	})
	play := func() {
		if n := candidate.Peek(); n != (nextVideo{}) {
			select {
			case result := <-preload:
				if result.candidate == n {
					a.nextLoad = result
				}
				defer func() {
					a.nextLoad = nil
					if result.media != nil {
						a.finish(result.media.Close)
					}
				}()
			default:
			}
			cancel()
			a.autoAdvance(ctx, id, n)
		}
	}
	var stopTimer func()
	stopCountdown := func() {
		if stopTimer != nil {
			stopTimer()
			stopTimer = nil
		}
	}
	ui.OnCleanup(stopCountdown)
	ui.Watch(candidate.Get, func(n, _ nextVideo) {
		stopCountdown()
		preload = nil
		if n == (nextVideo{}) {
			cancel()
			return
		}
		if n.leftCount > 0 {
			seconds.Set(5)
		} else {
			seconds.Set(3)
		}
		preload = a.preloadNext(id, n)
		var tick func()
		tick = func() {
			if candidate.Peek() != n {
				return
			}
			if seconds.Peek() == 1 {
				play()
				return
			}
			seconds.Set(seconds.Peek() - 1)
			stopTimer = ctx.After(time.Second, tick)
		}
		stopTimer = ctx.After(time.Second, tick)
	})
	ui.DynamicOn(candidate.Get, func(n nextVideo) {
		if n == (nextVideo{}) {
			return
		}
		ui.Column().Label("即将播放").OnPointer(blockStage).Style(s.Width(s.Fill), s.Padding(16), s.Gap(8), s.Radius(theme.RadiusMD), s.Background(p.OverlaySurface), s.BorderWidth(1), s.BorderColor(p.OverlayBorder), theme.OverlayShadow, theme.PopupMotion()).MaterialFunc(theme.ControlMaterial).Children(func() {
			ui.Text(func() string {
				if n.leftCount > 0 {
					return fmt.Sprintf("前面还有 %d 个视频未播 · %d 秒后继续", n.leftCount, seconds.Get())
				}
				return fmt.Sprintf("%d 秒后播放", seconds.Get())
			}).Style(theme.Caption, theme.Tabular, s.TextColor(p.Accent))
			ui.Text(n.video.Title).Style(theme.CardTitle, s.MaxLines(1), s.TextColor(p.Text))
			ui.Text(n.video.Author+" · "+durationLabel(n.video)).Style(theme.Caption, theme.Tabular, s.MaxLines(1), s.TextColor(p.TextSecondary))
			ui.Row().Style(s.Gap(8), s.PaddingTop(4)).Children(func() {
				compact := s.Of(theme.Body, s.FontWeight(500), s.Padding(6, 12), s.Radius(theme.RadiusSM), s.BorderWidth(0), s.Cursor(s.CursorPointer))
				secondary := s.Of(compact, s.Background(p.Hairline), s.TextColor(p.Text), s.Hover(s.Background(p.OverlayHover)))
				ui.PrimaryButton("立即播放").OnClick(play).Style(compact, s.Background(p.Accent), s.TextColor(p.OnAccent), s.Hover(s.Background(p.AccentHover)))
				ui.Button("跳过").OnClick(func() { skip.Set(skip.Peek() + 1) }).Style(secondary)
				ui.Spacer()
				ui.Button("取消").OnClick(cancel).Style(secondary)
			})
		})
	})
}
