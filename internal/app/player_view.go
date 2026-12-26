package app

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Resolve geometry and glass treatment together, including adaptive fallback.
// When the right pillarbox alone already clears the drawer, keep the video
// centered in place instead of shifting it unnecessarily; otherwise nudge only
// as far left as needed before squeezing.
func drawerLayout(size ui.Size, ratio float32, mode, fallback string) (s.Transform, bool) {
	width, height := size.Width, size.Height
	if width <= drawerWidth() || height <= 0 || ratio <= 0 || mode == "overlay" {
		return s.Transform{Scale: 1}, true
	}
	fitted := min(width, height*ratio)
	rightMargin := (width - fitted) / 2
	if rightMargin >= drawerWidth() {
		return s.Transform{Scale: 1}, false
	}
	if width-fitted >= drawerWidth() {
		return s.Transform{X: -(drawerWidth() - rightMargin), Scale: 1}, false
	}
	if mode == "adaptive" && fallback == "overlay" {
		return s.Transform{Scale: 1}, true
	}
	return s.Transform{
		X:     -drawerWidth() / 2,
		Scale: min(1, (width-drawerWidth())/fitted),
	}, false
}

// Glide the bottom control bar on the same GPU Pose spring as the drawer so it
// never teleports or gets clipped by the drawer at narrower window widths.
// When the right margin already clears the drawer, keep the bar centered.
func controlsPose(stageW float32, open, overlay bool) s.Transform {
	if !open || stageW <= 0 {
		return s.Transform{Scale: 1}
	}
	drawerSpan := float32(drawerWidth())
	if overlay {
		drawerSpan += 12
	}
	barW := min(max(float32(1), stageW-28), 740)
	availW := max(float32(260), stageW-drawerSpan-28)
	if availW >= barW {
		rightMargin := (stageW - barW) / 2
		need := drawerSpan + 14
		if rightMargin >= need {
			return s.Transform{Scale: 1}
		}
		return s.Transform{X: -(need - rightMargin), Scale: 1}
	}
	return s.Transform{
		X:     -drawerSpan / 2,
		Scale: min(float32(1), availW/barW),
	}
}

func (a *App) video(id tabs.TabID) tabs.VideoSnapshot {
	if t, ok := a.tabs.TabByID(id); ok && t.Video != nil {
		return *t.Video
	}
	return tabs.VideoSnapshot{}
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
	if a.stepChapter(1) {
		return
	}
	if v, tab, ok := a.resolveNextVideo(id); ok {
		a.playNext(id, nextVideo{v, tab})
		return
	}
	if v, ok := a.relatedNext(id, 0); ok {
		a.open(v, true)
	}
}

func (a *App) playerView(id tabs.TabID, appDark bool) {
	if m := a.mpvSetup; m != nil {
		ui.DynamicOn(m.missing.Get, func(missing bool) {
			if !missing {
				a.readyPlayerView(id, appDark)
				return
			}
			p := ui.Untrack(func() theme.Palette { return theme.Resolve(appDark) })
			ui.Column().Style(s.Size(s.Fill), s.Justify(s.Center), s.Background(p.Surface)).Children(func() {
				w.StateCard(p, w.Play, "需要播放引擎（libmpv）", "安装后即可播放当前视频。", "下载播放引擎 libmpv", func() { m.open.Set(true) })
			})
		})
		return
	}
	a.readyPlayerView(id, appDark)
}

func (a *App) readyPlayerView(id tabs.TabID, appDark bool) {
	c := a.ctrl
	p := ui.Untrack(theme.ResolveCinema)
	ctx := ui.Current()
	recent, hover := ui.NewSignal(true), ui.NewSignal(false)
	var cancel func()
	wake := func() {
		if cancel != nil {
			cancel()
		}
		recent.Set(true)
		cancel = nil
		if sec := a.cfg.Peek().Player.ControlsHideSec; sec > 0 {
			cancel = ctx.After(time.Duration(sec*float64(time.Second)), func() { recent.Set(false) })
		}
	}
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	ui.Watch(func() float64 { return a.cfg.Get().Player.ControlsHideSec }, func(_, _ float64) { wake() })
	ui.Watch(c.Status.Get, func(status, _ player.BackendStatus) {
		if status == player.Playing {
			wake()
		}
	})
	hidden := func() bool {
		return !a.audioMode.Get() && c.Status.Get() == player.Playing && !recent.Get() && !hover.Get()
	}
	// Only explicit opens belong to the tab snapshot. D pins a hover preview.
	preview := ui.NewSignal(false)
	open := func() bool { return a.video(id).DrawerOpen || preview.Get() }
	dismiss := func() {
		preview.Set(false)
		if a.video(id).DrawerOpen {
			a.tabs.UpdateVideo(id, func(v *tabs.VideoSnapshot) { v.DrawerOpen = false })
		}
	}
	toggle := func() {
		preview.Set(false)
		a.tabs.UpdateVideo(id, func(v *tabs.VideoSnapshot) { v.DrawerOpen = !v.DrawerOpen })
	}
	ui.DynamicOn(func() [12]ui.Key {
		return [12]ui.Key{a.key("audio_mode"), a.key("pip"), a.key("screenshot"), a.key("danmaku"), a.key("play_pause"), a.key("seek_back"), a.key("seek_forward"), a.key("vol_up"), a.key("vol_down"), a.key("fullscreen"), a.key("drawer"), a.key("mute")}
	}, func(keys [12]ui.Key) {
		for key, fn := range map[ui.Key]func(){
			keys[0]: a.toggleAudio, keys[1]: a.togglePip, keys[2]: a.screenshot, keys[3]: func() { a.change(func(c *store.Config) { c.Player.DanmakuEnabled = !c.Player.DanmakuEnabled }) },
			keys[4]: func() { a.toggleVideo(id) },
			keys[5]: func() { a.seekStep(-1) }, keys[6]: func() { a.seekStep(1) },
			keys[7]: func() { a.volumeStep(1) }, keys[8]: func() { a.volumeStep(-1) },
			keys[9]: a.fullscreen, keys[10]: toggle, keys[11]: c.ToggleMute, ui.KeyEscape: func() {
				if open() {
					dismiss()
				} else if a.full.Peek() {
					a.fullscreen()
				}
			}} {
			ui.Shortcut(0, key, func() { wake(); fn() })
		}
	})
	stage := ui.Themed(ui.Untrack(p.Theme)).Label("放映区").Style(s.Size(s.Fill), s.Overflow(s.Clip),
		s.Background(p.CinemaBg),
		s.When(hidden, s.Cursor(s.CursorNone)))
	stage.PopoverMenu(a.stageMenu(id, toggle))
	size := stage.Size()
	scale := ctx.Scale()
	ui.Effect(func() {
		if a.pipOpen.Get() {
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
	layout := func() (s.Transform, bool) {
		cfg := a.cfg.Get().Player
		ratio := c.Source.Get().AspectRatio
		if d := c.VideoSize.Get(); d.Width > 0 && d.Height > 0 {
			ratio = float32(d.Width) / float32(d.Height)
		}
		return drawerLayout(size.Get(), ratio, cfg.DrawerMode, cfg.AdaptiveFallback)
	}
	stage.OnPointerMove(func(x, y float32) {
		bounds := stage.Bounds()
		a.pointer = ui.Point{X: bounds.X + x, Y: bounds.Y + y}
		wake()
		if !a.cfg.Peek().Player.DrawerHoverReveal || a.video(id).DrawerOpen {
			return
		}
		if bounds.W <= 0 {
			return
		}
		// Keep the gap beside the floating drawer inside the hot zone.
		reveal := x >= bounds.W-12
		if preview.Peek() && !reveal {
			inset := float32(0)
			if _, overlay := layout(); overlay {
				inset = 12
			}
			reveal = x >= bounds.W-drawerWidth()-inset && y >= inset && y < bounds.H-inset
		}
		preview.Set(reveal)
	}).OnHover(func(in bool) {
		if !in {
			preview.Set(false)
		}
	})
	ui.Watch(func() bool { return a.cfg.Get().Player.DrawerHoverReveal }, func(enabled, _ bool) {
		if !enabled {
			preview.Set(false)
		}
	})
	stage.Children(func() {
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
					ui.Text("正在画中画小窗播放").Style(theme.HUDTitle)
					ui.Button("回到主窗口").OnClick(a.restorePip)
				})
				return
			}
			if mode == 2 {
				a.musicStage(id, p)
				return
			}
			ui.DynamicOn(func() string { return a.cfg.Get().Player.AspectMode }, func(mode string) {
				fit := ui.Contain
				if mode == "cover" {
					fit = ui.Cover
				} else if mode != "auto" {
					fit = ui.FillBox
				}
				ui.Box().Style(s.Size(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					video := ui.Video(c.VideoPlayer()).Fit(fit)
					video.Style(s.Size(s.Fill), s.Pose(func() s.Transform {
						if !open() {
							return s.Transform{Scale: 1}
						}
						pose, _ := layout()
						return pose
					}), s.When(func() bool { return !a.stageVideoReady(id) }, s.Opacity(0)), ui.Animate(ui.Untrack(theme.TransitionDrawer)))
					if mode == "16:9" || mode == "4:3" {
						ratio := float32(16.0 / 9)
						if mode == "4:3" {
							ratio = 4.0 / 3
						}
						video.Style(s.Width(func() float32 { v := size.Get(); return min(v.Width, v.Height*ratio) }), s.Height(func() float32 { v := size.Get(); return min(v.Height, v.Width/ratio) }))
					}
				})
			})
			a.danmaku(id, func() bool {
				_, overlay := layout()
				return open() && !overlay
			})
			a.subtitleOverlay(id, p, hidden)
			a.stageGestures(p, wake, func() func() {
				if _, overlay := layout(); open() && overlay {
					return dismiss
				}
				if a.tabs.PlayingID.Peek() != id || (!a.video(id).IsLive && a.cfg.Peek().Player.ClickTogglePlay) {
					return func() { a.toggleVideo(id) }
				}
				return nil
			})
		})
		a.streamStatus(id, p)
		ui.Show(func() bool { return a.tabs.ActiveID.Get() == id && a.tabs.PlayingID.Get() != id && a.live.Get() == nil }, func() {
			v := ui.Untrack(func() tabs.VideoSnapshot { return a.video(id) })
			ui.Column().Style(s.Position(s.Absolute), s.Insets(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Column().Style(theme.FadeMotion(), s.MaxWidth(420), s.Padding(22, 28), s.Gap(12), s.Align(s.Center), s.Background(p.OverlaySurface), s.Radius(theme.RadiusLG), s.BorderWidth(1), s.BorderColor(p.OverlayBorder), theme.OverlayShadow).Children(func() {
					ui.Text("继续观看").Style(theme.Caption, s.TextColor(p.TextSecondary))
					ui.Text(v.Title).Style(theme.HUDTitle, s.MaxLines(2), s.TextColor(p.Text))
					if v.PositionSec >= 1 {
						ui.Text("上次看到 "+stamp(seconds(v.PositionSec))).Style(theme.Body, theme.Tabular, s.TextColor(p.TextSecondary))
					}
					ui.PrimaryButton("继续播放").OnClick(func() { a.playTab(id, false) })
				})
			})
		})
		ui.Show(func() bool { return !a.audioMode.Get() && a.sleepTimer.Get() != 0 }, func() {
			ui.Text(a.timerLabel).Style(theme.FadeMotion(), s.Position(s.Absolute), s.Right(20), s.Top(16), s.Background(p.OverlaySurface), s.Padding(6, 10), s.Radius(8), theme.Caption)
		})
		a.resumePrompt(id, p)
		ui.Show(func() bool { return a.live.Get() == nil && c.ErrText.Get() != "" }, func() {
			ui.Text(func() string { return "无法播放视频 · " + c.ErrText.Get() }).Style(s.Position(s.Absolute), s.Top(80), s.Left(24), s.TextColor(p.Text))
		})
		ui.Show(a.diag.Get, func() {
			diagnosticsPanel(p, a.ctrl, func() ui.Material { return a.overlayMaterial(false, false) }, func() { a.diag.Set(false) })
		})
		ui.Box().Style(s.Position(s.Absolute), s.Right(18), s.Top(s.Percent(50)), s.Y(-20),
			s.When(func() bool { return open() || hidden() }, s.Opacity(0), s.X(10)), chromeMotion()).Children(func() {
			w.IconButton(w.PanelRight, "切换右侧抽屉", toggle, s.Size(40), s.Radius(theme.RadiusPill), s.Background(p.OverlaySurface), s.BorderWidth(1), s.BorderColor(p.OverlayBorder), theme.OverlayShadow, s.Hover(s.Background(p.DrawerSurface), s.TextColor(p.Accent))).MaterialFunc(func() ui.Material { return a.overlayMaterial(false, true) }).OnHover(hover.Set)
		})
		var controlsSize func() ui.Size
		ui.Row().Style(s.Position(s.Absolute), s.Bottom(20), s.Left(14), s.Right(14),
			s.Justify(s.Center),
			s.Pose(func() s.Transform {
				_, isOverlay := layout()
				return controlsPose(size.Get().Width, open(), isOverlay)
			}),
			ui.Animate(ui.Untrack(theme.TransitionDrawer))).Children(func() {
			bar := ui.Column().Label("播放控制栏").OnPointer(blockStage).Style(s.Width(s.Fill),
				s.MaxWidth(740),
				s.Padding(8, 14, 10),
				s.Radius(theme.RadiusLG),
				s.Background(p.OverlaySurface),
				s.BorderWidth(1), s.BorderColor(p.OverlayBorder), theme.OverlayShadow,
				s.When(hidden,
					s.Opacity(0), s.Y(12)), chromeMotion())
			a.controlMaterial(bar, hover)
			controlsSize = bar.Size().Get
			bar.Children(func() { a.controls(id, p, hidden) })
		})
		a.watchAirdrops(id)
		a.airdropPrompt(id, p, open)
		if !ui.Untrack(func() bool { return a.video(id).IsLive }) {
			a.upNext(id, p, func() s.Transform {
				_, overlay := layout()
				return upNextPose(size.Get().Width, controlsSize(), open(), overlay)
			})
		} else {
			ui.Show(func() bool { return !hidden() && !a.audioMode.Get() }, func() {
				ui.Text(func() string {
					v := a.video(id)
					if v.Author == "" {
						return v.Title
					}
					return v.Author + "  ·  " + v.Title
				}).Style(theme.FadeMotion(), s.Position(s.Absolute), s.Top(16), s.Left(20), s.MaxWidth(500), s.MaxLines(1), theme.Body, s.TextColor(p.Text), s.Background(p.OverlaySurface), s.Radius(8), s.Padding(6, 10))
			})
		}
		a.drawer(id, open, dismiss, appDark, func() bool { _, overlay := layout(); return overlay })
	})
}

func (a *App) controls(id tabs.TabID, p theme.Palette, hidden func() bool) {
	c := a.ctrl
	live := ui.Untrack(func() bool { return a.video(id).IsLive })
	if live {
		a.liveBar(id, p)
	} else {
		bar := seekTrack{timeline: a.bindTimeline(id), ctrl: c, chapters: a.chapters, timelineDrops: a.timelineDrops, seek: func(t time.Duration) {
			if a.tabs.PlayingID.Peek() == id {
				a.seek(t)
			}
		}, undoAdvance: func() { a.undoAdvance() }}
		bar.render(p, hidden)
	}
	ui.Row().Style(s.Gap(5)).Children(func() {
		ui.DynamicOn(func() bool { return c.Status.Get() == player.Playing }, func(playing bool) {
			if playing {
				w.IconButton(w.Pause, "暂停", a.togglePlaying, theme.HintMotion())
			} else {
				w.IconButton(w.Play, "播放", func() { a.toggleVideo(id) }, theme.HintMotion())
			}
		})
		if !live {
			ui.Show(a.audioMode.Get, func() {
				w.IconButton(w.SkipBack, "上一首", func() { a.mediaCommand(mygo.MediaPrevious, 0) }, s.Size(26))
			})
			w.IconButton(w.SkipForward, "下一个", func() { a.next(id) })
		}
		ui.DynamicOn(c.Muted.Get, func(muted bool) {
			if muted {
				w.IconButton(w.VolumeX, "取消静音", c.ToggleMute, theme.HintMotion())
			} else {
				w.IconButton(w.Volume2, "静音", c.ToggleMute, theme.HintMotion())
			}
		})
		volume := ui.NewSignal(c.Volume.Peek())
		track(volume, p, nil, hidden).Label("音量").Style(s.Width(52)).OnChange(func() { c.SetVolume(volume.Peek()) })
		ui.Spacer()
		ui.Watch(c.Volume.Get, func(v, _ float64) { volume.Set(v) })
		if !live {
			ui.DynamicOn(func() string { return a.cfg.Get().Player.LoopMode }, func(mode string) {
				icon := w.Repeat
				if mode == "single" {
					icon = w.Repeat1
				} else if mode == "shuffle" {
					icon = w.Shuffle
				}
				w.IconButton(icon, loopNames[max(0, slices.Index(loopModes, mode))], a.cycleLoop, s.Size(26), s.When(func() bool { return mode != "off" }, s.TextColor(p.Accent)))
			})
		}
		w.IconButton(w.Headphones, "仅音频", a.toggleAudio, s.Size(26), s.When(a.audioMode.Get, s.TextColor(p.Accent)))
		w.IconButton(w.PictureInPicture2, "画中画", a.togglePip, s.Size(26))
		w.IconButton(w.Camera, "截图", a.screenshot, s.Size(26))
		a.streamControls(id, p)
		if !live {
			ui.ButtonBase().Label("播放速度").Tooltip("切换播放速度").OnClick(func() {
				rates := a.cfg.Peek().Player.PlaybackRates
				a.chooseRate(rates[(slices.Index(rates, c.Rate.Peek())+1)%len(rates)])
			}).Style(s.Padding(8),
				s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer),
				theme.TapMotion(), s.Hover(s.Background(p.OverlayHover))).Children(func() {
				ui.Text(func() string { return fmt.Sprintf("%g×", c.Rate.Get()) }).Style(theme.Body, s.FontWeight(600))
			})
		}
		w.IconButton(w.Info, "播放诊断", func() { a.diag.Set(!a.diag.Peek()) }, s.When(a.diag.Get, s.TextColor(p.Accent)))
		ui.DynamicOn(a.full.Get, func(full bool) {
			if full {
				w.IconButton(w.Minimize2, "退出全屏", a.fullscreen, theme.HintMotion())
			} else {
				w.IconButton(w.Maximize2, "全屏", a.fullscreen, theme.HintMotion())
			}
		})
	})
}

// Blur replaces the background fill, so tint the sampled image after blurring.
type frostedOverlay struct{ tint s.Color }

func (f frostedOverlay) PaintMaterial(p *ui.Painter, r ui.Rect, radii [4]float32) {
	glass.Blur{Radius: 16}.PaintMaterial(p, r, radii)
	p.FillRadii(r, radii, f.tint)
}

func (a *App) overlayMaterial(drawer, interactive bool) ui.Material {
	cfg := a.cfg.Get()
	if drawer {
		return a.drawerMaterial(cfg.Player.DrawerTheme != "light")
	}
	if cfg.Appearance.LiteMode {
		return nil
	}
	switch cfg.Player.OverlayMaterial {
	case "plain":
		return nil
	case "frosted":
		return frostedOverlay{tint: s.RGBA(14, 16, 24, .70)}
	}
	k := float32(cfg.Player.GlassStrength) / 100
	return liquidOverlay{strength: k, tint: s.RGBA(12, 16, 28, glassTintAlpha(k)), dark: true, interactive: interactive}
}

func (a *App) toggleVideo(id tabs.TabID) {
	if a.tabs.PlayingID.Peek() != id {
		a.playTab(id, false)
		return
	}
	a.togglePlaying()
}
