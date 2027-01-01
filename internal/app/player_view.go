package app

import (
	"fmt"
	"math"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) video(id tabs.TabID) media.Video {
	if t, ok := a.tabs.TabByID(id); ok && t.Video != nil {
		return *t.Video
	}
	return media.Video{}
}

func (a *App) stageVideoReady(id tabs.TabID) bool {
	if a.tabs.PlayingID.Get() != id || a.pipOpen.Get() || a.audioMode.Get() {
		return false
	}
	if b := a.live.Get(); b != nil {
		if b.id != id {
			return false
		}
		if st := b.stream.Get(); st == nil || st.err != nil {
			return false
		}
	}
	st := a.ctrl.Status.Get()
	return st != player.Idle && st != player.Loading && st != player.Error && a.ctrl.VideoSize.Get().Width > 0
}

func (a *App) next(id tabs.TabID) {
	if id == a.continuousTab && a.stepContinuous(1) {
		return
	}
	if a.stepChapter(1) {
		return
	}
	if n := a.nextAt(id, 0, false); n != (nextVideo{}) {
		a.playNext(id, n)
		return
	}
	if v, ok := a.relatedNext(id, 0, false); ok {
		a.playTab(a.openVideoTab(v), false)
	}
}

func (a *App) playerView(id tabs.TabID, appDark, reading bool) {
	if m := a.mpvSetup; m != nil {
		ui.DynamicOn(m.missing.Get, func(missing bool) {
			if !missing {
				a.readyPlayerView(id, appDark, reading)
				return
			}
			p := ui.Untrack(func() theme.Palette { return theme.Resolve(appDark) })
			ui.Column().Style(s.Size(s.Fill), s.Justify(s.Center), s.Background(p.Surface)).Children(func() {
				w.StateCard(p, w.Play, "需要播放引擎（libmpv）", "安装后即可播放当前视频。", "下载播放引擎", func() { m.open.Set(true) })
			})
		})
		return
	}
	a.readyPlayerView(id, appDark, reading)
}

const ambientOpacity = .38

func (a *App) ambientEnabled() bool {
	cfg := a.cfg.Get().Appearance
	return cfg.AmbientLight && !cfg.LiteMode
}

// Blur a fifth-size view of the same decoded frame before scaling it up.
// The foreground player stays mounted when the ambient layer is hidden.
func ambientLight(video *ui.VideoPlayer) {
	ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Insets(0), s.Align(s.Center), s.Justify(s.Center), s.Overflow(s.Clip), theme.ContentFade()).Children(func() {
		ui.Box().Style(s.Width(s.Percent(20)), s.Height(s.Percent(20)), s.Scale(5.6), s.Opacity(ambientOpacity)).Children(func() {
			ui.Video(video).Fit(ui.Cover).IgnoreInput(true).Style(s.Size(s.Fill), s.Blur(12))
		})
	})
}

// Draw a blurred, quarter-size cover under the foreground player. Use the
// same image size as the feed so a click normally reuses an existing image.
func coverBackdrop(p theme.Palette, cover func() string) {
	ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Insets(0), theme.FadeMotion(),
		s.Align(s.Center), s.Justify(s.Center), s.Overflow(s.Clip),
		ui.GradientFill(ui.LinearGradient{From: s.Hex("#202334").Mix(p.Accent, .12), To: s.Hex("#101118"), Angle: 160})).Children(func() {
		ui.DynamicOn(cover, func(url string) {
			if url == "" {
				return
			}
			ui.Show(func() bool { return !theme.LiteMode.Get() }, func() {
				ui.Box().Style(s.Size(s.Percent(25)), s.Scale(4.8), s.Opacity(.4), theme.ContentFade()).Children(func() {
					w.RemoteImage(url, 640).Style(s.Blur(18))
				})
			})
		})
		ui.Box().Style(s.Position(s.Absolute), s.Insets(0), ui.GradientFill(ui.LinearGradient{
			From: s.RGBA(8, 10, 18, .05), To: s.RGBA(8, 10, 18, .72), Angle: 180,
		}))
	})
}

func (a *App) loadingBackdrop(id tabs.TabID, p theme.Palette) {
	ctx := ui.Current()
	ui.Show(func() bool {
		if theme.LiteMode.Get() || a.tabs.PlayingID.Get() != id || a.stageVideoReady(id) || a.ctrl.Status.Get() == player.Error {
			return false
		}
		b := a.live.Get()
		if !b.isVOD() || b.id != id {
			return false
		}
		st := b.stream.Get()
		return st == nil || st.err == nil
	}, func() {
		// Fast starts never mount an image or flash a second background.
		show := ui.NewSignal(false)
		ui.OnCleanup(ctx.After(110*time.Millisecond, func() { show.Set(true) }))
		cover := ui.NewMemo(func() string { return a.video(id).CoverURL })
		ui.Show(func() bool { return show.Get() && cover.Get() != "" }, func() { coverBackdrop(p, cover.Get) })
	})
}

func (a *App) readyPlayerView(id tabs.TabID, appDark, reading bool) {
	c := a.ctrl
	p := ui.Untrack(theme.ResolveCinema)
	ctx := ui.Current()
	recent, hover := ui.NewSignal(true), ui.NewSignal(false)
	anchor := a.pointer
	cursorOnly := ui.NewSignal(false)
	var cancel func()
	scheduleHide := func() {
		if cancel != nil {
			cancel()
		}
		cancel = nil
		if sec := a.cfg.Peek().Player.ControlsHideSec; sec > 0 {
			cancel = ctx.After(time.Duration(sec*float64(time.Second)), func() {
				anchor = a.pointer
				cursorOnly.Set(false)
				recent.Set(false)
			})
		}
	}
	wake := func() { recent.Set(true); scheduleHide() }
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	ui.Watch(func() float64 { return a.cfg.Get().Player.ControlsHideSec }, func(_, _ float64) { wake() })
	ui.Watch(a.audioMode.Get, func(_, _ bool) { wake() })
	ui.Watch(c.Status.Get, func(status, _ player.BackendStatus) {
		if status == player.Playing {
			wake()
		}
	})
	counting := ui.NewSignal(false)
	cancelAdvance := func() bool {
		if !counting.Peek() {
			return false
		}
		counting.Set(false)
		return true
	}
	cancelOnPress := func(e ui.PointerEvent) {
		if e.Kind == ui.PointerPress && e.Button == 0 {
			cancelAdvance()
		}
	}
	// Only explicit opens belong to the tab snapshot. D pins a hover preview.
	preview := ui.NewSignal(false)
	atEdge := ui.NewSignal(false)
	ui.Effect(func() {
		if atEdge.Get() && !a.tabs.Drawer(id).Open && !preview.Get() && a.cfg.Get().Player.DrawerHoverReveal {
			ui.OnCleanup(ctx.After(200*time.Millisecond, func() { preview.Set(true) }))
		}
	})
	open := func() bool { return a.tabs.Drawer(id).Open || preview.Get() }
	dismiss := func() {
		atEdge.Set(false)
		preview.Set(false)
		if a.tabs.Drawer(id).Open {
			a.tabs.SetDrawer(id, false, "")
		}
	}
	toggle := func() {
		cancelAdvance()
		atEdge.Set(false)
		preview.Set(false)
		a.tabs.SetDrawer(id, !a.tabs.Drawer(id).Open, "")
	}
	bind := func(action string, fn func()) {
		if !reading || action == "play_pause" || action == "drawer" {
			a.bindShortcut(action, func() { wake(); fn() })
		}
	}
	bind("toggle_rate", a.toggleOriginalRate)
	bind("audio_mode", a.toggleAudio)
	bind("pip", a.togglePip)
	bind("screenshot", a.screenshot)
	bind("danmaku", a.toggleBullets)
	bind("play_pause", func() { a.toggleVideo(id) })
	bind("seek_back", func() { a.seekStep(-1) })
	bind("seek_forward", func() { a.seekStep(1) })
	step := func(back bool) {
		if !a.stageVideoReady(id) || c.Source.Peek().Kind == player.KindLive {
			return
		}
		a.userPause()
		if err := c.StepFrame(back); err != nil {
			a.toast("当前视频无法逐帧播放")
			return
		}
		a.afterSeek()
	}
	bind("frame_back", func() { step(true) })
	bind("frame_forward", func() { step(false) })
	bind("vol_up", func() {
		if !a.stepContinuous(-1) {
			a.volumeStep(1)
		}
	})
	bind("vol_down", func() {
		if !a.stepContinuous(1) {
			a.volumeStep(-1)
		}
	})
	bind("fullscreen", a.fullscreen)
	bind("drawer", toggle)
	bind("mute", c.ToggleMute)
	bind("bookmark", func() { a.addBookmark(id, "") })
	ui.Shortcut(0, ui.KeyEscape, func() {
		wake()
		if open() {
			dismiss()
		} else if a.full.Peek() {
			a.fullscreen()
		}
	})
	// One timeline and one overview dialog serve both menus and playback modes.
	var timeline *timelineView
	var pictureMenu func(*w.Menu)
	if !reading {
		timeline = a.bindTimeline(id, ui.Untrack(func() bool { return a.video(id).IsLive }))
		pictureMenu = a.pictureMenu(id, p, timeline)
	}
	stage := ui.Themed(ui.Untrack(p.Theme)).Label("播放区域").Style(s.Size(s.Fill), s.Overflow(s.Clip),
		s.Background(p.CinemaBg))
	w.ContextMenu(stage, a.stageMenu(id, toggle, pictureMenu))
	stage.OnScroll(func(e ui.ScrollEvent) bool {
		if e.DX != 0 || e.DY != 0 {
			cancelAdvance()
		}
		return false
	})
	size := stage.Size()
	scale := ctx.Scale()
	ui.Effect(func() {
		if reading || a.pipOpen.Get() {
			return
		}
		sz := size.Get()
		sc := scale.Get() * ctx.Zoom()
		if sz.Width > 1 && sz.Height > 1 {
			wPx := int(math.Ceil(float64(sz.Width * sc)))
			hPx := int(math.Ceil(float64(sz.Height * sc)))
			if a.cfg.Get().Player.AspectMode == "cover" {
				if d := c.VideoSize.Get(); d.Width > 0 && d.Height > 0 {
					ratio := float64(d.Width) / float64(d.Height)
					wPx = max(wPx, int(math.Ceil(float64(hPx)*ratio)))
					hPx = max(hPx, int(math.Ceil(float64(wPx)/ratio)))
				}
			}
			c.SetRenderViewport(wPx, hPx)
		}
	})
	dragWidth := ui.NewSignal(float32(0))
	drawerWidth := ui.NewMemo(func() float32 {
		w := dragWidth.Get()
		if w == 0 {
			w = float32(a.cfg.Get().Appearance.DrawerWidth)
		}
		if w == 0 {
			w = theme.Current.Get().DrawerWidth
		}
		return min(max(320, min(720, w)), max(0, size.Get().Width-2*drawerMargin))
	})
	layout := func() (s.Transform, bool) {
		if reading || preview.Get() && !a.tabs.Drawer(id).Open {
			return s.Transform{Scale: 1}, true
		}
		cfg := a.cfg.Get().Player
		ratio := c.Source.Get().AspectRatio
		if d := c.VideoSize.Get(); d.Width > 0 && d.Height > 0 {
			ratio = float32(d.Width) / float32(d.Height)
		}
		return drawerLayout(size.Get(), ratio, drawerWidth.Get(), cfg.DrawerMode, cfg.AdaptiveFallback)
	}
	drawerSpace := ui.NewMemo(func() float32 {
		if !open() {
			return 0
		}
		_, overlay := layout()
		return drawerInset(overlay, drawerWidth.Get())
	})
	layoutBar := ui.NewMemo(func() controlLayout {
		return controlsLayout(size.Get().Width, drawerSpace.Get(), a.cfg.Get().Player.ControlLayout == "docked")
	})
	hidden := func() bool {
		return !reading && !layoutBar.Get().stacked && !a.audioMode.Get() && c.Status.Get() == player.Playing && !recent.Get() && !hover.Get() && !w.MenuOpen(ctx) && !ctx.PopoverMenuOpen()
	}
	controlsSize := ui.NewSignal(ui.Size{})
	leftSize, rightSize := ui.NewSignal(ui.Size{}), ui.NewSignal(ui.Size{})
	footer := ui.NewMemo(func() playerFooter {
		bar := controlsSize.Get()
		if a.audioMode.Get() || hidden() {
			bar = ui.Size{}
		}
		return layoutFooter(size.Get().Width, drawerSpace.Get(), layoutBar.Get(), bar, leftSize.Get(), rightSize.Get())
	})
	onMove := func(x, y float32) {
		bounds := stage.Bounds()
		a.pointer = ui.Point{X: bounds.X + x, Y: bounds.Y + y}
		// Measure net travel, so slow movements count but jitter doesn't
		// wake the controls or continually postpone their auto-hide timer.
		const wakeDistance = 8
		dx, dy := a.pointer.X-anchor.X, a.pointer.Y-anchor.Y
		if dx*dx+dy*dy >= wakeDistance*wakeDistance {
			anchor = a.pointer
			wake()
		} else if !recent.Peek() && (dx != 0 || dy != 0) {
			cursorOnly.Set(true)
			scheduleHide()
		}
		if !a.cfg.Peek().Player.DrawerHoverReveal || a.tabs.Drawer(id).Open || bounds.W <= 0 {
			atEdge.Set(false)
			return
		}
		atEdge.Set(x >= bounds.W-drawerMargin)
		if preview.Peek() && x < bounds.W-drawerSpace.Get() && !w.MenuOpen(ctx) && !ctx.PopoverMenuOpen() {
			preview.Set(false)
		}
	}
	stage.OnPointerMove(onMove).OnHover(func(in bool) {
		if !in {
			atEdge.Set(false)
			if !w.MenuOpen(ctx) && !ctx.PopoverMenuOpen() {
				preview.Set(false)
			}
		}
	})
	ui.Watch(func() bool { return a.cfg.Get().Player.DrawerHoverReveal }, func(enabled, _ bool) {
		if !enabled {
			atEdge.Set(false)
			preview.Set(false)
		}
	})
	drawerTrigger := func() {
		trigger := ui.Box().IgnoreInput(func() bool { return open() || hidden() }).AccessHidden(open)
		trigger.Style(s.Position(s.Absolute), s.Right(18), s.Top(s.Percent(50)), s.Y(-20),
			s.When(func() bool { return open() || hidden() && !trigger.FocusWithin() }, s.Opacity(0), s.X(10)), chromeMotion()).Children(func() {
			w.IconButton(w.PanelRight, "切换右侧抽屉", toggle, s.Size(40), s.Radius(theme.RadiusPill), s.Background(p.OverlaySurface), s.BorderWidth(1), s.BorderColor(p.OverlayBorder), theme.OverlayShadow, s.Hover(s.Background(p.DrawerSurface), s.TextColor(p.Accent))).MaterialFunc(theme.ControlMaterial).OnHover(hover.Set).OnPointer(cancelOnPress)
		})
	}
	resumeCover := func() {
		ended := reading && a.playIntent[id] == finished
		play := func() {
			if a.tabs.PlayingID.Peek() != id {
				a.playTab(id, false)
			}
		}
		coverBackdrop(p, func() string { return a.video(id).CoverURL })
		area := ui.Column().Style(s.Position(s.Absolute), s.Insets(0), s.Right(drawerSpace.Get), s.Align(s.Center), s.Justify(s.Center), s.Padding(16))
		if reading && !ended && a.cfg.Peek().Player.ClickTogglePlay {
			area.OnClick(play).Style(s.Cursor(s.CursorPointer))
		}
		area.Children(func() {
			ui.Column().Style(theme.FadeMotion(), s.MaxWidth(func() float32 { return max(100, min(420, size.Get().Width-drawerSpace.Get()-32)) }), s.Padding(22, 28), s.Gap(12), s.Align(s.Center), s.Background(p.OverlaySurface), s.Radius(theme.RadiusLG), s.BorderWidth(1), s.BorderColor(p.OverlayBorder), theme.OverlayShadow).MaterialFunc(theme.ControlMaterial).Children(func() {
				v := ui.Untrack(func() media.Video { return a.video(id) })
				label := "播放"
				if ended {
					label = "重播"
					ui.Text("播放结束").Style(theme.Caption, s.TextColor(p.TextSecondary))
				} else if !reading || v.PositionSec >= 1 {
					label = "继续播放"
					ui.Text("继续观看").Style(theme.Caption, s.TextColor(p.TextSecondary))
				}
				ui.Text(func() string { return a.video(id).Title }).Style(theme.HUDTitle, s.MaxWidth(s.Percent(100)), s.MaxLines(2)).TooltipTruncated()
				if ended && v.DurationSec > 0 {
					a.finishedSeek(id, p, v.DurationSec)
				} else if !ended && v.PositionSec >= 1 {
					ui.Text("上次看到 "+stamp(seconds(v.PositionSec))).Style(theme.Body, theme.Tabular, s.TextColor(p.TextSecondary))
				}
				ui.PrimaryButton(label).OnClick(play)
			})
		})
	}
	stage.Children(func() {
		if reading {
			resumeCover()
			drawerTrigger()
			a.drawer(drawerWidth.Get, dragWidth, id, open, dismiss, appDark, func() bool { return true }, func() float32 { return 0 })
			return
		}
		showWait := a.streamWait(id)
		ui.DynamicOn(func() int {
			if a.pipOpen.Get() {
				return 1
			}
			if a.audioMode.Get() {
				return 2
			}
			return 0
		}, func(mode int) {
			if mode == 1 {
				ui.Column().Style(s.Size(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(16)).Children(func() {
					ui.Text("正在画中画窗口播放").Style(theme.HUDTitle)
					ui.Button("回到主窗口").OnClick(a.restorePip)
				})
				return
			}
			if mode == 2 {
				a.musicStage(id, p, timeline, size.Get, drawerSpace.Get, toggle, cancelOnPress)
				return
			}
			a.loadingBackdrop(id, p)
			ui.DynamicOn(func() string { return a.cfg.Get().Player.AspectMode }, func(mode string) {
				fit := ui.Contain
				if mode == "cover" {
					fit = ui.Cover
				} else if mode != "auto" {
					fit = ui.FillBox
				}
				ui.Box().Style(s.Size(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ratio := float32(0)
					switch mode {
					case "16:9":
						ratio = 16.0 / 9
					case "4:3":
						ratio = 4.0 / 3
					}
					ui.Show(func() bool {
						if !a.ambientEnabled() || mode == "cover" || !a.stageVideoReady(id) {
							return false
						}
						sz, r := size.Get(), ratio
						if r == 0 {
							v := c.VideoSize.Get()
							r = float32(v.Width) / float32(max(1, v.Height))
						}
						if open() {
							if _, overlay := layout(); !overlay {
								return true
							}
						}
						return math.Abs(float64(sz.Width-sz.Height*r)) > 2
					}, func() { ambientLight(c.VideoPlayer()) })
					video := ui.Video(c.VideoPlayer()).Fit(fit)
					video.Style(s.Size(s.Fill), s.Enter(s.Opacity(0)), s.Pose(func() s.Transform {
						pose := s.Transform{Scale: 1}
						if open() {
							pose, _ = layout()
						}
						r := ratio
						if r <= 0 {
							d := c.VideoSize.Get()
							r = float32(d.Width) / float32(max(1, d.Height))
						}
						return a.picture.Get().apply(pose, size.Get(), r)
					}), s.When(func() bool { return !a.stageVideoReady(id) }, s.Opacity(0)), ui.Animate(ui.Untrack(theme.TransitionDrawer)))
					if ratio > 0 {
						video.Style(s.Width(func() float32 { v := size.Get(); return min(v.Width, v.Height*ratio) }), s.Height(func() float32 { v := size.Get(); return min(v.Height, v.Width/ratio) }))
					}
				})
			})
			hoverDM := &bulletHover{selected: ui.NewSignal((*bulletHit)(nil))}
			a.danmaku(id, drawerSpace.Get, hoverDM)
			a.subtitleOverlay(id, func() subtitleFrame {
				frame := subtitleFrame{size: size.Get(), right: drawerSpace.Get()}
				if open() {
					pose, _ := layout()
					frame.centerX = pose.X
				}
				return frame
			}, footer.Get)
			// MyGo dispatches moves only to the innermost listener. Share the
			// gesture surface with bullet hover so neither can mask the other.
			surface := ui.Box().Label("视频画面").OnPointerMove(onMove).Style(s.Position(s.Absolute), s.Insets(0), s.Right(drawerSpace.Get),
				s.When(func() bool { return hidden() && !cursorOnly.Get() }, s.Cursor(s.CursorNone)))
			a.stageGestures(p, surface, hoverDM, wake, cancelAdvance, showWait, func() (func(), bool) {
				if _, overlay := layout(); open() && overlay {
					return dismiss, true
				}
				if a.tabs.PlayingID.Peek() != id || (!a.video(id).IsLive && a.cfg.Peek().Player.ClickTogglePlay) {
					return func() { a.toggleVideo(id) }, false
				}
				return nil, false
			})
		})
		a.streamStatus(id, p, drawerSpace.Get, showWait)
		ui.Show(func() bool { return a.tabs.ActiveID.Get() == id && a.tabs.PlayingID.Get() != id && a.live.Get() == nil }, resumeCover)
		ui.Show(func() bool { return !a.audioMode.Get() && a.sleepTimer.Get() != 0 }, func() {
			ui.Text(a.timerLabel).MaterialFunc(theme.ControlMaterial).Style(theme.FadeMotion(), s.Position(s.Absolute), s.Right(func() float32 { return drawerSpace.Get() + stageEdge }), s.Top(16), s.Background(p.OverlaySurface), s.Padding(6, 10), s.Radius(8), theme.Caption)
		})
		ui.Show(func() bool { return a.live.Get() == nil && c.ErrText.Get() != "" }, func() {
			ui.Text(func() string { return "无法播放视频 · " + c.ErrText.Get() }).Style(s.Position(s.Absolute), s.Top(80), s.Left(24), s.TextColor(p.Text))
		})
		ui.Show(a.diag.Get, func() {
			a.diagnosticsPanel(p, theme.ControlMaterial, func() { a.diag.Set(false) })
		})
		ui.Show(func() bool { return !a.audioMode.Get() }, func() {
			drawerTrigger()
			ui.Row().Style(s.Position(s.Absolute), s.Bottom(func() float32 { return layoutBar.Get().bottom }), s.Left(0), s.Right(0),
				s.Justify(s.Center), s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)),
				s.Pose(func() s.Transform {
					return s.Transform{X: layoutBar.Get().x, Scale: 1}
				}),
				ui.Animate(ui.Untrack(theme.TransitionVideoBar))).Children(func() {
				bar := ui.Column().Label("播放控制栏").IgnoreInput(hidden).OnPointer(blockStage).Style(s.Width(s.Fill),
					s.MaxWidth(func() float32 { return layoutBar.Get().width }),
					s.Padding(8, 14, 10), s.When(func() bool { return layoutBar.Get().width < 510 }, s.Padding(8, 8, 10)),
					s.When(func() bool { return layoutBar.Get().rows().inline }, s.Padding(6, 14)),
					s.Radius(theme.RadiusLG),
					s.Background(p.OverlaySurface),
					s.BorderWidth(1), s.BorderColor(p.OverlayBorder), theme.OverlayShadow,
					s.When(func() bool { return layoutBar.Get().docked }, s.Radius(0), s.BorderWidth(1, 0, 0, 0)),
					s.When(hidden,
						s.Opacity(0), s.Y(12)), chromeMotion())
				bar.MaterialFunc(theme.ControlMaterial).OnHover(hover.Set)
				measurePanel(bar, controlsSize)
				ui.Watch(bar.FocusWithin, func(focused, _ bool) {
					if focused {
						wake()
					}
				})
				bar.Children(func() { a.controls(id, p, hidden, layoutBar.Get, timeline, pictureMenu) })
			})
		})
		a.watchAirdrops(id)
		a.drawer(drawerWidth.Get, dragWidth, id, open, dismiss, appDark, func() bool { _, overlay := layout(); return overlay }, func() float32 {
			if !a.audioMode.Get() && layoutBar.Get().stacked {
				return layoutBar.Get().bottom + controlsSize.Get().Height + panelGap
			}
			return 0
		})
		if !ui.Untrack(func() bool { return a.video(id).IsLive }) {
			left := ui.Column().OnHover(hover.Set).Style(s.Position(s.Absolute), s.Left(stageEdge),
				s.Bottom(func() float32 { return footer.Get().left.Y }), s.Align(s.Start),
				ui.Animate(ui.Untrack(theme.TransitionDrawer)))
			measurePanel(left, leftSize)
			left.Children(func() {
				a.resumePrompt(id, p)
				a.airdropPrompt(id, p)
			})
			// Reserve the footprint before the countdown mounts. Animating this
			// empty container would slide the whole card in from off screen.
			right := ui.Column().Style(s.Position(s.Absolute), s.Width(upNextWidth),
				s.Right(func() float32 {
					box := footer.Get().right
					return size.Get().Width - box.X - box.W
				}), s.Bottom(func() float32 { return footer.Get().right.Y }))
			measurePanel(right, rightSize)
			right.Children(func() { a.upNext(id, p, counting) })
		} else {
			ui.Show(func() bool { return !open() && !hidden() && !a.audioMode.Get() }, func() {
				ui.Text(func() string {
					v := a.video(id)
					if v.Author == "" {
						return v.Title
					}
					return v.Author + "  ·  " + v.Title
				}).MaterialFunc(theme.ControlMaterial).Style(theme.FadeMotion(), s.Position(s.Absolute), s.Top(16), s.Left(20), s.MaxWidth(func() float32 { return max(1, min(500, size.Get().Width-40)) }), s.MaxLines(1), theme.Body, s.TextColor(p.Text), s.Background(p.OverlaySurface), s.Radius(8), s.Padding(6, 10))
			})
		}
	})
}

func (a *App) shortcutHint(title, action string) string {
	return title + " (" + a.binding(action) + ")"
}

func (a *App) controls(id tabs.TabID, p theme.Palette, hidden func() bool, layout func() controlLayout, timeline *timelineView, pictureMenu func(*w.Menu)) {
	live := timeline == nil
	visible := a.controlVisible
	seek := func() { a.playbackSeek(id, p, hidden, timeline) }
	ui.DynamicOn(func() controlRows { return layout().rows() }, func(mode controlRows) {
		if !mode.inline {
			seek()
		}
		compact, small := mode.compact, mode.small
		gap, button, volumeWidth := float32(5), float32(34), float32(52)
		if compact {
			gap, button = 4, 30
		}
		if small {
			gap, button, volumeWidth = 3, 28, 34
		}
		// Mouse-operated controls leave Space to the player. Tab still focuses them.
		ui.Row().KeepFocus().Style(s.Width(s.Fill), s.Gap(gap), s.Align(s.Center)).Children(func() {
			ui.DynamicOn(func() playControl { return a.playControl(id) }, func(control playControl) {
				w.IconButton(control.icon, control.label, func() { a.pressPlayButton(id) }, theme.HintMotion(), s.Size(button)).Tooltip(func() string {
					if a.playbackEnded(id) {
						return "重播"
					}
					return a.shortcutHint(control.label, "play_pause")
				})
			})
			if !live {
				if visible("下一个") {
					w.IconButton(w.SkipForward, "下一个", func() { a.next(id) }, s.Size(button))
				}
			}
			a.volumeControls(p, hidden, button, volumeWidth)
			if mode.inline {
				ui.Column().Style(s.Width(0), s.MinWidth(0), s.Grow(1), s.Padding(0, 8)).Children(seek)
			} else {
				ui.Spacer()
			}
			toolStyle := s.Of(theme.TapMotion(), s.Size(28), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Radius(theme.RadiusSM), s.Hover(s.Background(p.OverlayHover)))
			if compact {
				hasTools := visible("仅音频") || visible("画中画") || visible("截图") || visible("画面变换") || visible("播放诊断") || !live && visible("循环模式")
				hasDanmaku := func() bool {
					if !small || !(visible("弹幕开关") || visible("发送弹幕")) {
						return false
					}
					b := a.live.Get()
					return b != nil && b.id == id
				}
				ui.Show(func() bool { return hasTools || hasDanmaku() }, func() {
					w.MenuButton(ui.ButtonBase().Label("更多播放操作").Tooltip("更多播放操作"), func(m *w.Menu) {
						if hasDanmaku() {
							if visible("弹幕开关") {
								m.Checked("显示弹幕", a.cfg.Get().Player.DanmakuEnabled).OnClick(a.toggleBullets)
							}
							if visible("发送弹幕") {
								m.Item("发送弹幕").OnClick(func() { a.openDanmakuDrawer(id) })
							}
							if hasTools {
								m.Separator()
							}
						}
						if !live && visible("循环模式") {
							m.Submenu("播放模式", a.loopMenu)
						}
						if visible("仅音频") {
							m.Checked("仅音频", a.audioMode.Get()).OnClick(a.toggleAudio)
						}
						if visible("画中画") {
							m.Checked("画中画", a.pipOpen.Get()).OnClick(a.togglePip)
						}
						if visible("截图") {
							m.Item("截图").OnClick(a.screenshot)
						}
						if visible("画面变换") {
							m.Submenu("画面变换", pictureMenu)
						}
						if visible("播放诊断") {
							m.Checked("播放信息", a.diag.Get()).OnClick(func() { a.diag.Set(!a.diag.Peek()) })
						}
					}).Style(toolStyle).Children(func() { ui.Icon(w.Settings).Style(s.Size(18)) })
				})
			} else {
				if !live && visible("循环模式") {
					ui.DynamicOn(func() string { return a.cfg.Get().Player.LoopMode }, func(mode string) {
						icon := loopIcon(mode)
						w.IconButton(icon, loopLabel(mode), a.cycleLoop, s.Size(26), s.When(func() bool { return mode != "off" }, s.TextColor(p.Accent)))
					})
				}
				if visible("仅音频") {
					w.IconButton(w.Headphones, "仅音频", a.toggleAudio, s.Size(28), s.When(a.audioMode.Get, s.TextColor(p.Accent))).Tooltip(func() string { return a.shortcutHint("仅音频", "audio_mode") })
				}
				if visible("画中画") {
					w.IconButton(w.PictureInPicture2, "画中画", a.togglePip, s.Size(28)).Tooltip(func() string { return a.shortcutHint("画中画", "pip") })
				}
				if visible("截图") {
					w.IconButton(w.Camera, "截图", a.screenshot, s.Size(28)).Tooltip(func() string { return a.shortcutHint("截图", "screenshot") })
				}
				if visible("画面变换") {
					w.MenuButton(ui.ButtonBase().Label("画面变换").Tooltip("缩放、旋转与画面速览"), pictureMenu).Style(toolStyle).Children(func() { ui.Icon(w.PictureTools).Style(s.Size(17)) })
				}

			}
			a.streamControls(id, p, small)
			if !live && visible("倍速") {
				a.speedButton(p)
			}
			if !compact && visible("播放诊断") {
				w.IconButton(w.Info, "播放信息", func() { a.diag.Set(!a.diag.Peek()) }, s.Size(28), s.When(a.diag.Get, s.TextColor(p.Accent)))
			}
			a.fullscreenButton(button)
		})
	})
}

type playControl struct {
	icon  *ui.SVG
	label string
}

func (a *App) playControl(id tabs.TabID) playControl {
	if a.playbackEnded(id) {
		return playControl{w.RotateCcw, "重播"}
	}
	if a.ctrl.Status.Get() == player.Playing && a.tabs.PlayingID.Get() == id {
		return playControl{w.Pause, "暂停"}
	}
	return playControl{w.Play, "播放"}
}

// Scrub a saved duration without touching the clock of a background video.
func (a *App) finishedSeek(id tabs.TabID, p theme.Palette, duration float64) {
	value := ui.NewSignal(1.0)
	ui.Row().Style(s.Width(312), s.MaxWidth(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
		bar := track(value, p, nil, func() bool { return false }).Label("选择重播位置").Style(s.Width(0), s.Grow(1))
		bar.OnPointer(func(e ui.PointerEvent) {
			if e.Kind == ui.PointerCancel {
				value.Set(1)
				return
			}
			if e.Kind == ui.PointerRelease && e.Button == 0 && value.Peek() < 1 {
				a.seekTab(id, seconds(value.Peek()*duration))
			}
		})
		ui.Text(func() string { return stamp(seconds(value.Get()*duration)) + " / " + stamp(seconds(duration)) }).Style(theme.Caption, theme.Tabular, s.NoShrink(true))
	})
}

func (a *App) pressPlayButton(id tabs.TabID) {
	if a.readingTab(id) {
		a.playTab(id, false)
		return
	}
	if a.playbackEnded(id) {
		a.seek(0)
		a.userPlay()
		return
	}
	a.toggleVideo(id)
}

func (a *App) toggleVideo(id tabs.TabID) {
	if a.readingTab(id) && a.playIntent[id] == finished {
		return
	}
	if a.tabs.PlayingID.Peek() != id {
		a.playTab(id, false)
		return
	}
	a.togglePlaying()
}

func (a *App) playbackSeek(id tabs.TabID, p theme.Palette, hidden func() bool, timeline *timelineView) {
	c := a.ctrl
	if timeline == nil {
		a.liveBar(id, p)
	} else {
		bar := seekTrack{
			ctrl: c, timeline: timeline, chapters: a.chapters, timelineDrops: a.timelineDrops,
			snapEnabled: func() bool { return a.cfg.Get().Player.ChapterSnap },
			preview: func() bool {
				b := a.live.Get()
				return b.isVOD() && b.id == id && b.stream.Get() != nil && b.isPreview()
			},
			marks: func() []store.Bookmark { return a.bookmarks.Get()[a.bookmarkKey(id)] },
			seek: func(t time.Duration) {
				if a.tabs.PlayingID.Peek() == id {
					resume := a.playbackEnded(id) && t < c.Duration.Peek()
					a.seek(t)
					if resume {
						a.userPlay()
					}
				}
			},
			undoAdvance: func() { a.undoAdvance() }, canUndoAdvance: a.canUndoAdvance, interval: a.loopRange,
		}
		bar.render(p, hidden)
	}
}

func (a *App) volumeControls(p theme.Palette, hidden func() bool, button, volumeWidth float32) {
	c := a.ctrl
	ui.DynamicOn(c.Muted.Get, func(muted bool) {
		if muted {
			w.IconButton(w.VolumeX, "取消静音", c.ToggleMute, theme.HintMotion(), s.Size(button)).Tooltip(func() string { return a.shortcutHint("取消静音", "mute") })
		} else {
			w.IconButton(w.Volume2, "静音", c.ToggleMute, theme.HintMotion(), s.Size(button)).Tooltip(func() string { return a.shortcutHint("静音", "mute") })
		}
	})
	volume := ui.NewSignal(c.Volume.Peek())
	track(volume, p, nil, hidden).Label("音量").Style(s.Width(volumeWidth)).OnChange(func() { c.SetVolume(volume.Peek()) })
	ui.Watch(c.Volume.Get, func(v, _ float64) { volume.Set(v) })
}

func (a *App) speedButton(p theme.Palette) {
	c := a.ctrl
	w.MenuButton(ui.ButtonBase().Label("播放倍速").Tooltip("选择播放倍速"), a.speedMenu, s.MinWidth(96)).Style(s.Padding(8, 6),
		s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer),
		theme.TapMotion(), s.Hover(s.Background(p.OverlayHover))).Children(func() {
		ui.Text(func() string { return fmt.Sprintf("%g×", c.Rate.Get()) }).Style(theme.Body, s.FontWeight(600))
	})
}

func (a *App) fullscreenButton(button float32) {
	ui.DynamicOn(a.full.Get, func(full bool) {
		if full {
			w.IconButton(w.Minimize2, "退出全屏", a.fullscreen, theme.HintMotion(), s.Size(button)).Tooltip(func() string { return a.shortcutHint("退出全屏", "fullscreen") })
		} else {
			w.IconButton(w.Maximize2, "全屏", a.fullscreen, theme.HintMotion(), s.Size(button)).Tooltip(func() string { return a.shortcutHint("全屏", "fullscreen") })
		}
	})
}
