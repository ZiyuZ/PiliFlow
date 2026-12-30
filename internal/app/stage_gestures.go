package app

import (
	"fmt"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"math"
	"time"
)

// Make the padding between overlay controls a pointer target too.
func blockStage(ui.PointerEvent) {}

type gesture int

const (
	idle gesture = iota
	pressed
	boost
	seeking
	volumeDrag
	panPicture
	ignored
)

func (a *App) stageGestures(p theme.Palette, hoverDM *bulletHover, wake func(), cancelAdvance func() bool, right func() float32, showWait func() bool, singleClick func() (action func(), immediate bool)) {
	ctx, c := ui.Current(), a.ctrl
	hud := ui.NewSignal("")
	fast := ui.NewSignal(false)
	var mode gesture
	var hold, hide, pending, action func()
	var x, y, width, lastX, lastY, rate, volume float64
	var start, target time.Duration
	stop := func(timer *func()) {
		if *timer != nil {
			(*timer)()
			*timer = nil
		}
	}
	show := func(text string, brief bool) {
		stop(&hide)
		hud.Set(text)
		if brief {
			hide = ctx.After(900*time.Millisecond, func() { hud.Set(""); hide = nil })
		}
	}
	setVolume := func(v float64, brief bool) {
		c.SetVolume(min(1, max(0, v)))
		show(fmt.Sprintf("音量 %.0f%%", 100*c.Volume.Peek()), brief)
	}
	reset := func() {
		stop(&hold)
		if mode == boost {
			c.SetRate(rate)
			fast.Set(false)
		}
		mode = idle
	}
	ui.OnCleanup(func() { stop(&pending); stop(&hide); reset() })
	// MyGo dismisses a menu before dispatching the same press to the surface.
	// Keep the gesture blocked through that dispatch, without a click timeout.
	var menuActive bool
	menuOpen := func() bool { return w.MenuOpen(ctx) || ctx.PopoverMenuOpen() }
	ui.Watch(menuOpen, func(open, wasOpen bool) {
		if open {
			menuActive = true
			stop(&pending)
		} else if wasOpen {
			ctx.Post(func() { menuActive = menuOpen() })
		}
	})
	surface := ui.Box().Label("视频画面").Style(s.Position(s.Absolute), s.Insets(0), s.Right(right))
	a.bulletActions(p, surface, hoverDM, func() bool { return !menuActive && mode == idle })
	surface.OnScroll(func(e ui.ScrollEvent) bool {
		if mode == idle && e.DY != 0 && a.continuousActive() {
			if time.Now().After(a.wheelUntil) {
				a.stepContinuous(int(math.Copysign(1, float64(e.DY))))
			}
			a.wheelUntil = time.Now().Add(350 * time.Millisecond)
			return true
		}
		if mode != idle || !a.cfg.Peek().Player.WheelVolume || e.DY == 0 {
			return false
		}
		wake()
		a.volumeStep(-math.Copysign(1, float64(e.DY)))
		show(fmt.Sprintf("音量 %.0f%%", 100*c.Volume.Peek()), true)
		return true
	})
	var dismissed bool
	click := func(px, py float64) {
		cfg := a.cfg.Peek().Player
		if pending != nil {
			stop(&pending)
			if cfg.DoubleClickZones && math.Hypot(px-lastX, py-lastY) <= 12 {
				if dismissed {
					return
				}
				switch {
				case c.Source.Peek().Kind == player.KindLive:
					a.fullscreen()
				case px < width/3:
					a.seekStep(-1)
					show(fmt.Sprintf("−%d 秒", cfg.SeekStepSec), true)
				case px > 2*width/3:
					a.seekStep(1)
					show(fmt.Sprintf("+%d 秒", cfg.SeekStepSec), true)
				default:
					a.fullscreen()
				}
				return
			}
			if action != nil {
				action()
			}
		}
		// Capture the intended action before waiting for a possible double click.
		action, dismissed = singleClick()
		if dismissed {
			// Close an overlay immediately. Consume the second click of a double-click.
			action()
			action = nil
		}
		if cfg.DoubleClickZones {
			lastX, lastY = px, py
			pending = ctx.After(280*time.Millisecond, func() {
				pending = nil
				if action != nil {
					action()
				}
			})
		} else if action != nil {
			action()
		}
	}
	var initial pictureView
	move := func(px, py float64) {
		dx, dy := px-x, py-y
		if mode == pressed && math.Hypot(dx, dy) >= 8 {
			stop(&hold)
			mode = ignored
			if initial.zoom > 1 {
				mode = panPicture
			} else if a.cfg.Peek().Player.DragGestures {
				if math.Abs(dx) >= math.Abs(dy) {
					if c.Source.Peek().Kind != player.KindLive {
						mode = seeking
					}
				} else if x >= width*2/3 {
					mode = volumeDrag
				}
			}
		}
		switch mode {
		case seeking:
			d := c.Duration.Peek()
			target = min(d, start+time.Duration(dx/width*float64(min(90*time.Second, d))))
			if target < 0 && a.canUndoAdvance() {
				show("松开返回上一个视频", false)
				return
			}
			target = max(0, target)
			show(fmt.Sprintf("%s / %s  (%+.0fs)", stamp(target), stamp(d), (target-start).Seconds()), false)
		case panPicture:
			v := initial
			bounds := surface.Bounds()
			xlim, ylim := bounds.W*(v.zoom-1)/2, bounds.H*(v.zoom-1)/2
			v.x = min(xlim, max(-xlim, v.x+float32(dx)))
			v.y = min(ylim, max(-ylim, v.y+float32(dy)))
			a.picture.Set(v)
		case volumeDrag:
			setVolume(volume-dy/260, false)
		}
	}
	surface.OnPointer(func(e ui.PointerEvent) {
		if e.Button != 0 && e.Kind != ui.PointerCancel {
			return
		}
		px, py := float64(e.X), float64(e.Y)
		switch e.Kind {
		case ui.PointerPress:
			hoverDM.selected.Set(nil)
			wake()
			reset()
			if menuActive {
				return
			}
			// Consume this press before the double-click delay can turn it into a replay.
			if cancelAdvance() {
				stop(&pending)
				return
			}
			x, y, width = px, py, max(1, float64(surface.Bounds().W))
			start, volume = c.Position.Peek(), c.Volume.Peek()
			initial = a.picture.Peek()
			mode = pressed
			hold = ctx.After(350*time.Millisecond, func() {
				if mode != pressed || c.Source.Peek().Kind == player.KindLive {
					return
				}
				mode = boost
				rate = c.Rate.Peek()
				c.SetRate(a.cfg.Peek().Player.LongPressRate)
				fast.Set(true)
				show(rateLabel(c.Rate.Peek())+" 倍速播放中", false)
			})
		case ui.PointerMove:
			move(px, py)
		case ui.PointerRelease:
			move(px, py)
			prior := mode
			reset()
			if prior == pressed {
				click(px, py)
			} else if prior != idle {
				if prior == seeking {
					if target < 0 && a.undoAdvance() {
						return
					}
					a.seek(target)
				}
				show("", false)
			}
		case ui.PointerCancel:
			reset()
			show("", false)
		}
	})
	surface.Children(func() {
		ui.Show(func() bool { return hud.Get() != "" && (fast.Get() || !showWait()) }, func() {
			ui.Row().IgnoreInput(true).Style(s.Position(s.Absolute), s.Insets(0), s.Justify(s.Center), s.Align(s.Center),
				s.When(fast.Get, s.Top(28), s.Align(s.Start))).Children(func() {
				// Offset the mixed digit and CJK baseline by one DIP for optical centering.
				ui.Row().MaterialFunc(theme.ControlMaterial).Style(s.Align(s.Center), s.Justify(s.Center), s.Padding(9, 18, 11, 18),
					s.Background(p.OverlaySurface), s.Radius(theme.RadiusPill), s.BorderWidth(1), s.BorderColor(p.OverlayBorder),
					s.Enter(s.Opacity(0)), ui.Animate(ui.Untrack(theme.TransitionOverlay))).Children(func() {
					ui.Text(hud.Get).Style(theme.HUDTitle, theme.Tabular, s.TextColor(p.Text), s.TextAlign(s.Center), s.SingleLine(true))
				})
			})
		})
	})
}

func (a *App) seekStep(direction int) {
	if a.ctrl.Source.Peek().Kind == player.KindLive {
		return
	}
	delta := time.Duration(direction*a.cfg.Peek().Player.SeekStepSec) * time.Second
	if direction < 0 && a.ctrl.Position.Peek()+delta < 0 && a.undoAdvance() {
		return
	}
	a.chapterLoop.Set(-1)
	a.ctrl.SeekRelative(delta)
	a.afterSeek()
}
func (a *App) seek(pos time.Duration) { a.chapterLoop.Set(-1); a.seekWithinChapter(pos) }
func (a *App) seekWithinChapter(pos time.Duration) {
	if a.ctrl.Source.Peek().Kind == player.KindLive {
		return
	}
	a.ctrl.Seek(pos)
	a.afterSeek()
}

func (a *App) afterSeek() {
	// A delayed cloud progress response must not override a local seek or
	// a queue restart, including one made before the stream finishes loading.
	if b := a.live.Peek(); b.isVOD() {
		b.vod.skipCloudResume = true
		b.vod.resumePromptSec.Set(0)
		if t := b.vod.timeline.Peek(); t != nil {
			t.undoSkip.Set(nil)
		}
	}
	if id := a.tabs.PlayingID.Peek(); a.playIntent[id] == finished {
		a.playIntent[id] = stayPaused
	}
	if a.syncSeek != nil {
		a.syncSeek()
	}
}
func (a *App) volumeStep(direction float64) {
	a.ctrl.SetVolume(a.ctrl.Volume.Peek() + direction*float64(a.cfg.Peek().Player.VolumeStepPct)/100)
}
