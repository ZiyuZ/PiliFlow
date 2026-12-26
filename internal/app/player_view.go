package app

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/danmaku"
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
	if width <= theme.DrawerWidth || height <= 0 || ratio <= 0 || mode == "overlay" {
		return s.Transform{Scale: 1}, true
	}
	fitted := min(width, height*ratio)
	rightMargin := (width - fitted) / 2
	if rightMargin >= theme.DrawerWidth {
		return s.Transform{Scale: 1}, false
	}
	if width-fitted >= theme.DrawerWidth {
		return s.Transform{X: -(theme.DrawerWidth - rightMargin), Scale: 1}, false
	}
	if mode == "adaptive" && fallback == "overlay" {
		return s.Transform{Scale: 1}, true
	}
	return s.Transform{
		X:     -theme.DrawerWidth / 2,
		Scale: min(1, (width-theme.DrawerWidth)/fitted),
	}, false
}

// Glide the bottom control bar on the same GPU Pose spring as the drawer so it
// never teleports or gets clipped by the drawer at narrower window widths.
// When the right margin already clears the drawer, keep the bar centered.
func controlsPose(stageW float32, open, overlay bool) s.Transform {
	if !open || stageW <= 0 {
		return s.Transform{Scale: 1}
	}
	drawerSpan := float32(theme.DrawerWidth)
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
		wake()
		if !a.cfg.Peek().Player.DrawerHoverReveal || a.video(id).DrawerOpen {
			return
		}
		bounds := stage.Bounds()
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
			reveal = x >= bounds.W-theme.DrawerWidth-inset && y >= inset && y < bounds.H-inset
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
				videoReady := func() bool {
					if a.tabs.PlayingID.Get() != id {
						return false
					}
					if b := a.live.Get(); b != nil {
						if b.id != id {
							return false
						}
						st := b.stream.Get()
						if st == nil || st.err != nil {
							return false
						}
					}
					st := c.Status.Get()
					if st == player.Idle || st == player.Loading || st == player.Error {
						return false
					}
					return c.VideoSize.Get().Width > 0
				}
				ui.Box().Style(s.Size(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					video := ui.Video(c.VideoPlayer()).Fit(fit)
					video.Style(s.Size(s.Fill), s.Pose(func() s.Transform {
						if !open() {
							return s.Transform{Scale: 1}
						}
						pose, _ := layout()
						return pose
					}), s.When(func() bool { return !videoReady() }, s.Opacity(0)), ui.Animate(ui.Untrack(theme.TransitionDrawer)))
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
				ui.Column().Style(s.MaxWidth(420), s.Padding(22, 28), s.Gap(12), s.Align(s.Center), s.Background(p.OverlaySurface), s.Radius(theme.RadiusLG), s.BorderWidth(1), s.BorderColor(p.OverlayBorder), theme.OverlayShadow).Children(func() {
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
			ui.Text(a.timerLabel).Style(s.Position(s.Absolute), s.Right(20), s.Top(16), s.Background(p.OverlaySurface), s.Padding(6, 10), s.Radius(8), theme.Caption)
		})
		a.resumePrompt(id, p)
		ui.Show(func() bool { return a.live.Get() == nil && c.ErrText.Get() != "" }, func() {
			ui.Text(func() string { return "无法播放视频 · " + c.ErrText.Get() }).Style(s.Position(s.Absolute), s.Top(80), s.Left(24), s.TextColor(p.Text))
		})
		ui.Show(a.diag.Get, func() { a.diagnostics(p) })
		ui.Box().Style(s.Position(s.Absolute), s.Right(18), s.Top(s.Percent(50)), s.Y(-20),
			s.When(func() bool { return open() || hidden() }, s.Opacity(0), s.X(10)), chromeMotion()).Children(func() {
			w.IconButton(w.PanelRight, "切换右侧抽屉", toggle, s.Size(40), s.Radius(theme.RadiusPill), s.Background(p.OverlaySurface), s.BorderWidth(1), s.BorderColor(p.OverlayBorder), theme.OverlayShadow, s.Hover(s.Background(p.DrawerSurface), s.TextColor(p.Accent))).MaterialFunc(func() ui.Material { return a.overlayMaterial(false, true) }).OnHover(hover.Set)
		})
		ui.Row().Style(s.Position(s.Absolute), s.Bottom(20), s.Left(14), s.Right(14),
			s.Justify(s.Center),
			s.Pose(func() s.Transform {
				_, isOverlay := layout()
				return controlsPose(size.Get().Width, open(), isOverlay)
			}),
			ui.Animate(ui.Untrack(theme.TransitionDrawer))).Children(func() {
			ui.Column().Label("播放控制栏").OnPointer(blockStage).OnHover(hover.Set).Style(s.Width(s.Fill),
				s.MaxWidth(740),
				s.Padding(8, 14, 10),
				s.Radius(theme.RadiusLG),
				s.Background(p.OverlaySurface),
				s.BorderWidth(1), s.BorderColor(p.OverlayBorder), theme.OverlayShadow,
				s.When(hidden,
					s.Opacity(0), s.Y(12)), chromeMotion()).MaterialFunc(func() ui.Material { return a.overlayMaterial(false, false) }).Children(func() { a.controls(id, p, hidden) })
		})
		a.watchAirdrops(id)
		a.airdropPrompt(id, p, open)
		if !ui.Untrack(func() bool { return a.video(id).IsLive }) {
			a.upNext(id, p, open)
		} else {
			ui.Show(func() bool { return !hidden() && !a.audioMode.Get() }, func() {
				ui.Text(func() string {
					v := a.video(id)
					if v.Author == "" {
						return v.Title
					}
					return v.Author + "  ·  " + v.Title
				}).Style(s.Position(s.Absolute), s.Top(16), s.Left(20), s.MaxWidth(500), s.MaxLines(1), theme.Body, s.TextColor(p.Text), s.Background(p.OverlaySurface), s.Radius(8), s.Padding(6, 10))
			})
		}
		a.drawer(id, open, dismiss, appDark, func() bool { _, overlay := layout(); return overlay })
	})
}

func chapterHoverLabel(sec, durationSec float64, chapters []bili.VideoChapter, drops []danmaku.AirdropPoint) string {
	ts := stamp(seconds(sec))
	for _, pt := range drops {
		if math.Abs(sec-pt.TriggerSec) <= max(3., durationSec*.015) {
			return fmt.Sprintf("%s · 空降 → %s", ts, stamp(seconds(pt.TargetSec)))
		}
	}
	for i := len(chapters) - 1; i >= 0; i-- {
		ch := chapters[i]
		if ch.From <= sec && (ch.To <= ch.From || sec < ch.To) && ch.Content != "" {
			return fmt.Sprintf("%s · %s", ts, ch.Content)
		}
	}
	return ts
}

func (a *App) controls(id tabs.TabID, p theme.Palette, hidden func() bool) {
	c := a.ctrl
	live := ui.Untrack(func() bool { return a.video(id).IsLive })
	if live {
		a.liveBar(id, p)
	} else {
		progress := ui.NewSignal(0.0)
		second := ui.NewSignal(time.Duration(0))
		type timeline struct {
			position, duration time.Duration
			hidden             bool
		}
		ui.Watch(func() timeline {
			if hidden() {
				return timeline{hidden: true}
			}
			pos, d := c.Position.Get(), c.Duration.Get()
			// Keep scrubbing precise. During normal playback only the
			// displayed second needs to advance the control.
			if c.Status.Get() == player.Playing && pos < d {
				pos = pos.Truncate(time.Second)
			}
			return timeline{pos, d, false}
		}, func(v, _ timeline) {
			if v.hidden {
				return
			}
			second.Set(v.position.Truncate(time.Second))
			if v.duration <= 0 {
				progress.Set(0)
				return
			}
			progress.Set(float64(v.position) / float64(v.duration))
		})
		hoverText, hoverFrac, hovering := ui.NewSignal(""), ui.NewSignal(float32(0)), ui.NewSignal(false)
		ui.Row().Style(s.Gap(10)).Children(func() {
			ui.Text(func() string { return stamp(second.Get()) }).Style(theme.Micro, theme.Tabular, s.TextColor(p.Text), s.MinWidth(42))
			ui.Box().OnHover(func(in bool) {
				if !in {
					hoverText.Set("")
					hovering.Set(false)
				}
			}).Style(s.Width(0), s.Grow(1), s.MinWidth(0), s.Height(20)).Children(func() {
				bar := track(progress, p, a, hidden).Label("播放进度").Style(s.Width(s.Fill), s.Height(20)).OnChange(func() {
					if a.tabs.PlayingID.Peek() == id {
						a.seek(time.Duration(progress.Peek() * float64(c.Duration.Peek())))
					}
				})
				bar.OnPointer(func(e ui.PointerEvent) {
					// Keep the start of the track easy to grab. Require a deliberate overshoot.
					if e.Kind == ui.PointerRelease && e.Button == 0 && e.X < -12 {
						a.undoAdvance()
					}
				})
				bar.OnPointerMove(func(x, y float32) {
					fraction := min(1, max(0, x/max(1, bar.Bounds().W)))
					hoverFrac.Set(fraction)
					duration := c.Duration.Peek().Seconds()
					hoverText.Set(chapterHoverLabel(float64(fraction)*duration, duration, a.chapters(), a.timelineDrops()))
					hovering.Set(true)
				}).Tooltip(hoverText.Get)
				barSize := bar.Size()
				ui.Show(hovering.Get, func() {
					pill := ui.Box().Label("进度预览")
					size := pill.Size()
					pill.Style(s.Position(s.Absolute), s.Bottom(26), s.MaxWidth(s.Fill), s.Left(func() float32 {
						width, w := barSize.Get().Width, size.Get().Width
						return max(0, min(width-w, width*hoverFrac.Get()-w/2))
					}), s.Background(s.RGBA(20, 22, 29, .97)), s.Radius(theme.RadiusPill), s.Padding(6, 12), s.BorderWidth(1), s.BorderColor(p.OverlayBorder)).Children(func() {
						ui.Text(hoverText.Get).Style(theme.Caption, theme.Tabular, s.TextColor(p.Text), s.MaxLines(1))
					})
				})
			})
			ui.Text(func() string { return stamp(c.Duration.Get()) }).Style(theme.Micro, theme.Tabular, s.TextColor(p.TextMuted), s.MinWidth(42))
		})
	}
	ui.Row().Style(s.Gap(5)).Children(func() {
		ui.DynamicOn(func() bool { return c.Status.Get() == player.Playing }, func(playing bool) {
			if playing {
				w.IconButton(w.Pause, "暂停", a.togglePlaying)
			} else {
				w.IconButton(w.Play, "播放", func() { a.toggleVideo(id) })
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
				w.IconButton(w.VolumeX, "取消静音", c.ToggleMute)
			} else {
				w.IconButton(w.Volume2, "静音", c.ToggleMute)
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
				s.Hover(s.Background(p.OverlayHover))).Children(func() {
				ui.Text(func() string { return fmt.Sprintf("%g×", c.Rate.Get()) }).Style(theme.Body, s.FontWeight(600))
			})
		}
		w.IconButton(w.Info, "播放诊断", func() { a.diag.Set(!a.diag.Peek()) }, s.When(a.diag.Get, s.TextColor(p.Accent)))
		ui.DynamicOn(a.full.Get, func(full bool) {
			if full {
				w.IconButton(w.Minimize2, "退出全屏", a.fullscreen)
			} else {
				w.IconButton(w.Maximize2, "全屏", a.fullscreen)
			}
		})
	})
}

func bufferedEnd(progress, cached, duration float64) float64 {
	if !(cached > 0 && duration > 0) {
		return progress
	}
	return min(1, progress+cached/duration)
}

// Keep the full hit area while only painting a fine line and thumb.
func track(value *ui.Signal[float64], p theme.Palette, a *App, hidden func() bool) ui.Element {
	over := ui.NewSignal(false)
	el := ui.SliderBase(value, 0, 1).OnHover(over.Set).Style(s.Height(22), s.Cursor(s.CursorPointer))
	el.Draw(func(b *ui.Painter, r ui.Rect) {
		h, thumb := float32(3), float32(4)
		if over.Peek() {
			h, thumb = 5, 6
		}
		mid := r.Y + r.H/2
		fill := r.W * float32(value.Peek())
		b.Fill(ui.Rect{X: r.X, Y: mid - h/2, W: r.W, H: h}, p.Text.Alpha(.24), h/2)
		if a != nil {
			c := a.ctrl
			end := bufferedEnd(value.Peek(), c.Diag.Peek().CacheDurationSec, c.Duration.Peek().Seconds())
			if width := r.W*float32(end) - fill; width > 0 {
				b.Fill(ui.Rect{X: r.X + fill, Y: mid - h/2, W: width, H: h}, p.Text.Alpha(.52), h/2)
			}
		}
		b.Fill(ui.Rect{X: r.X, Y: mid - h/2, W: fill, H: h}, p.Accent, h/2)
		if a != nil {
			if d := a.ctrl.Duration.Peek().Seconds(); d > 0 {
				for _, pt := range a.timelineDrops() {
					if pt.TriggerSec >= 0 && pt.TriggerSec < d {
						b.Fill(ui.Rect{X: r.X + r.W*float32(pt.TriggerSec/d) - 1.5, Y: mid - 4, W: 3, H: 8}, s.RGBA(255, 185, 64, .9), 1)
					}
				}
				for _, ch := range a.chapters() {
					if ch.From > 0 && ch.From < d {
						b.Fill(ui.Rect{X: r.X + r.W*float32(ch.From/d) - 1, Y: mid - 4, W: 2, H: 8}, p.Text.Alpha(.78), 1)
					}
				}
			}
		}
		b.Fill(ui.Rect{X: r.X + fill - thumb, Y: mid - thumb, W: thumb * 2, H: thumb * 2}, p.Text, thumb)
	})
	cache := ui.NewMemo(func() int {
		if a == nil || hidden() {
			return 0
		}
		return int(a.ctrl.Diag.Get().CacheDurationSec * 4)
	})
	ui.Effect(func() {
		if hidden() {
			return
		}
		if a != nil {
			a.chapters()
			a.timelineDrops()
			a.ctrl.Duration.Get()
			_ = cache.Get()
		}
		value.Get()
		over.Get()
		el.Repaint()
	})
	return el
}

func formatRateBytes(bps int64) string {
	if bps <= 0 {
		return ""
	}
	if bps >= 1024*1024 {
		return fmt.Sprintf("%.2f MB/s", float64(bps)/(1024*1024))
	}
	return fmt.Sprintf("%.0f KB/s", float64(bps)/1024)
}

func (a *App) diagnostics(p theme.Palette) {
	ui.Column().OnPointer(blockStage).Style(s.Position(s.Absolute), s.Left(18), s.Top(18), s.Width(312), s.Padding(12, 16, 16), s.Gap(8), s.Background(p.OverlaySurface), s.BorderWidth(1), s.BorderColor(p.OverlayBorder), s.Radius(theme.RadiusMD), theme.OverlayShadow, s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)), ui.Animate(ui.Untrack(theme.TransitionOverlay))).MaterialFunc(func() ui.Material { return a.overlayMaterial(false, false) }).Children(func() {
		ui.Row().Children(func() {
			ui.Text("播放信息").Style(theme.HUDTitle, s.TextColor(p.Text))
			ui.Spacer()
			w.IconButton(w.X, "关闭播放信息", func() { a.diag.Set(false) }, s.Size(24))
		})
		ui.Box().Style(s.Height(1), s.Background(p.Hairline))
		ui.Row().Children(func() {
			ui.Text("状态诊断").Style(theme.Caption, s.TextColor(p.TextMuted))
			ui.Spacer()
			ui.Text(func() string {
				_, text := a.ctrl.Diag.Get().StutterDiagnosis(a.ctrl.Source.Get().Kind == player.KindLive)
				return text
			}).Style(theme.Mono, s.FontWeight(600), s.MaxLines(1), s.TextColor(func() s.Color {
				kind, _ := a.ctrl.Diag.Get().StutterDiagnosis(a.ctrl.Source.Get().Kind == player.KindLive)
				switch kind {
				case player.StutterNetwork:
					return s.Hex("#FBBF24")
				case player.StutterLocal:
					return s.Hex("#FB7185")
				default:
					return s.Hex("#34D399")
				}
			}))
		})
		metric := func(label string, value func(player.Diagnostics) string) {
			ui.Row().Children(func() {
				ui.Text(label).Style(theme.Caption, s.TextColor(p.TextMuted))
				ui.Spacer()
				ui.Text(func() string {
					v := value(a.ctrl.Diag.Get())
					if v == "" {
						return "—"
					}
					return v
				}).Style(theme.Mono, s.TextColor(p.Text), s.MaxLines(1))
			})
		}
		metric("播放后端", func(d player.Diagnostics) string { return d.BackendName })
		metric("渲染路径", func(d player.Diagnostics) string { return d.RenderPath })
		metric("硬件解码", func(d player.Diagnostics) string { return d.HWDec })
		metric("视频编码", func(d player.Diagnostics) string { return d.VideoCodec })
		metric("视频源", func(d player.Diagnostics) string {
			if d.Width <= 0 || d.Height <= 0 {
				return ""
			}
			return fmt.Sprintf("%d × %d", d.Width, d.Height)
		})
		metric("渲染目标", func(d player.Diagnostics) string {
			if d.VideoHidden {
				return "已暂停渲染"
			}
			if d.RenderWidth <= 0 || d.RenderHeight <= 0 {
				return ""
			}
			return fmt.Sprintf("%d × %d", d.RenderWidth, d.RenderHeight)
		})
		metric("滤镜输出 / 片源", func(d player.Diagnostics) string {
			if d.ActualFPS > 0 && d.FPS > 0 {
				return fmt.Sprintf("%.1f / %.1f fps", d.ActualFPS, d.FPS)
			}
			if d.FPS <= 0 {
				return ""
			}
			return fmt.Sprintf("%.2f fps", d.FPS)
		})
		metric("提交帧率 / 最长间隔", func(d player.Diagnostics) string {
			if d.RenderFPS <= 0 {
				return ""
			}
			return fmt.Sprintf("%.1f fps / %d ms", d.RenderFPS, d.MaxFrameGap.Milliseconds())
		})
		metric("网络缓冲", func(d player.Diagnostics) string {
			if d.PausedForCache && d.BufferingPct > 0 && d.BufferingPct < 100 {
				return fmt.Sprintf("%.1fs (%d%%)", d.CacheDurationSec, d.BufferingPct)
			}
			if d.CacheDurationSec <= 0 && d.CacheSpeedBps <= 0 {
				return ""
			}
			if speed := formatRateBytes(d.CacheSpeedBps); speed != "" {
				return fmt.Sprintf("%.1fs · %s", d.CacheDurationSec, speed)
			}
			return fmt.Sprintf("%.1fs", d.CacheDurationSec)
		})
		metric("累计掉帧", func(d player.Diagnostics) string {
			return fmt.Sprintf("渲染 %d / 解码 %d", d.DroppedFrames, d.DecoderDroppedFrames)
		})
		metric("音频模式", func(d player.Diagnostics) string {
			if d.AudioOnly {
				return "仅音频"
			}
			return "音视频"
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
	return glass.Glass{Clarity: .32, Tint: s.RGBA(16, 18, 26, .44), Interactive: interactive}
}

func (a *App) toggleVideo(id tabs.TabID) {
	if a.tabs.PlayingID.Peek() != id {
		a.playTab(id, false)
		return
	}
	a.togglePlaying()
}
