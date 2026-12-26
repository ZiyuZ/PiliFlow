package app

import (
	"fmt"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) upNext(id tabs.TabID, p theme.Palette, open func() bool) {
	ctx := ui.Current()
	skip := ui.NewSignal(-1)
	seconds := ui.NewSignal(3)
	cancel := func() { skip.Set(-1) }
	// Mounting an already ended tab must not restart a cancelled countdown.
	canAdvance := func() bool {
		p := a.cfg.Get().Player
		if b := a.live.Get(); b.isVOD() && b.id == id && b.vod.preview {
			return false
		}
		return !a.sleepStop && a.sleepTimer.Get() != -1 && p.LoopMode != "single" && p.AutoPlayNext != "off"
	}
	previous := a.ctrl.Status.Peek()
	ui.Watch(a.ctrl.Status.Get, func(status, _ player.BackendStatus) {
		if status == player.Ended && previous != player.Ended && a.playIntent[id] == resumeOnReturn && canAdvance() {
			if _, _, ok := a.resolveNextVideo(id); ok {
				skip.Set(0)
			}
		} else {
			cancel()
		}
		previous = status
	})
	candidate := func() nextVideo {
		if skip.Get() < 0 || a.tabs.ActiveID.Get() != id || a.ctrl.Status.Get() != player.Ended || !canAdvance() {
			return nextVideo{}
		}
		return a.nextAt(id, skip.Get())
	}
	play := func() {
		if n := candidate(); n != (nextVideo{}) {
			cancel()
			a.playNext(id, n)
			if a.tabs.PlayingID.Peek() != id && a.tabs.PlayingID.Peek() == a.tabs.ActiveID.Peek() {
				a.nav.autoFrom = id
			}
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
	ui.Watch(candidate, func(n, _ nextVideo) {
		stopCountdown()
		if n == (nextVideo{}) {
			cancel()
			return
		}
		seconds.Set(3)
		var tick func()
		tick = func() {
			if candidate() != n {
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
	ui.DynamicOn(candidate, func(n nextVideo) {
		if n == (nextVideo{}) {
			return
		}
		ui.Column().Label("即将播放").OnPointer(blockStage).Style(s.Position(s.Absolute), s.Right(20), s.When(open, s.X(-float32(drawerWidth()+12))), s.Bottom(a.aboveControls(id, 108)), s.Width(310), s.Padding(16), s.Gap(8), s.Radius(theme.RadiusMD), s.Background(p.OverlaySurface), s.BorderWidth(1), s.BorderColor(p.OverlayBorder), theme.OverlayShadow, s.Enter(s.Opacity(0), s.Y(6)), ui.Animate(ui.Untrack(theme.TransitionDrawer))).MaterialFunc(func() ui.Material { return a.overlayMaterial(false, false) }).Children(func() {
			ui.Text(func() string { return fmt.Sprintf("即将播放 · %ds", seconds.Get()) }).Style(theme.Caption, theme.Tabular, s.TextColor(p.Accent))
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
