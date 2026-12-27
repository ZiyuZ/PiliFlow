package app

import (
	"fmt"
	"slices"

	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) musicStage(id tabs.TabID, p theme.Palette, stageSize func() ui.Size, layout func() controlLayout, toggleDrawer func()) {
	// The backdrop follows the artwork. Playback checkpoints and drawer changes
	// must not remount the controls or restart the entrance animation.
	cover := ui.NewMemo(func() string { return a.video(id).CoverURL })
	ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Insets(0), theme.FadeMotion(),
		s.Align(s.Center), s.Justify(s.Center), s.Overflow(s.Clip),
		ui.GradientFill(ui.LinearGradient{From: s.Hex("#202334").Mix(p.Accent, .12), To: s.Hex("#101118"), Angle: 160})).Children(func() {
		ui.DynamicOn(cover.Get, func(url string) {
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
	stage := ui.Row().Style(theme.AudioMotion(false), s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(func() float32 { return layout().inset }),
		s.Align(s.Center), s.Justify(s.Center), s.Gap(40))
	// Start at the final size even on the first frame after switching from video.
	size := ui.NewMemo(func() ui.Size {
		sz := stageSize()
		sz.Width -= layout().inset
		return sz
	})
	wide := ui.NewMemo(func() bool { return size.Get().Width >= 880 && size.Get().Height >= 410 && len(a.chapters()) > 0 })
	current := ui.NewMemo(func() int { return activeChapter(a.chapters(), a.ctrl.Progress.Get().Seconds()) })
	sheet := ui.NewSignal(false)
	width := func() float32 {
		space := size.Get().Width - 48
		if wide.Get() {
			space -= 390
		}
		return max(1, min(space, max(410, min(536, size.Get().Height*.76))))
	}
	short := func() bool { return size.Get().Height < 420 }
	compact := func() bool { return width() < 370 || width() < 400 && a.sleepTimer.Get() == -2 }
	stage.Children(func() {
		ui.Column().Label("音频播放器").Style(s.Width(width), s.Gap(14), s.When(short, s.Gap(7)), s.Align(s.Center),
			ui.Animate(ui.Untrack(theme.TransitionDrawer))).Children(func() {
			ui.Show(func() bool { return !short() }, func() {
				ui.Box().Style(theme.AudioMotion(true), s.Width(func() float32 { return min(width(), max(1, (size.Get().Height-295)*16/9)) }),
					s.AspectRatio(16.0/9), s.Radius(theme.RadiusLG), theme.OverlayShadow, s.Overflow(s.Clip)).Children(func() {
					ui.DynamicOn(cover.Get, func(url string) {
						if url != "" {
							w.RemoteImage(url, 960).Label("音频封面").Style(theme.ContentFade())
						} else {
							w.CoverFlush(w.Card{})
						}
					})
				})
			})
			ui.Column().Style(s.Width(s.Fill), s.Gap(12), s.When(short, s.Gap(6))).Children(func() {
				a.audioHeading(id, p, current.Get, short)
				alwaysVisible := func() bool { return false }
				live := ui.Untrack(func() bool { return a.video(id).IsLive })
				a.playbackSeek(id, p, alwaysVisible, live)
				a.audioTransport(id, p, live, compact)
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(5), s.PaddingTop(8), s.BorderWidth(1, 0, 0, 0), s.BorderColor(p.OverlayBorder)).Children(func() {
					a.volumeControls(p, alwaysVisible, 32, 74)
					ui.Spacer()
					if !live {
						ui.Show(func() bool { return !wide.Get() && len(a.chapters()) > 0 }, func() {
							w.IconButton(w.Chapters, "章节列表", func() { sheet.Set(true) }, s.Size(32))
						})
						ui.DynamicOn(a.live.Get, func(b *playback) {
							if !b.isVOD() || b.id != id {
								return
							}
							ui.DynamicOn(b.stream.Get, func(st *streamInfo) {
								if st == nil || len(b.vod.audioTracks) < 2 {
									return
								}
								w.MenuButton(ui.ButtonBase().Label("音轨").Tooltip("选择音轨"), a.trackMenu(b, st)).Style(theme.TapMotion(), s.Size(32), s.Cursor(s.CursorPointer), s.Radius(theme.RadiusSM), s.Hover(s.Background(p.OverlayHover))).Children(func() { ui.Icon(w.Headphones).Style(s.Size(18)) })
							})
						})
						if !slices.Contains(a.cfg.Peek().Player.HiddenControls, "倍速") {
							a.speedButton(p)
						}
					}
					w.IconButton(w.PanelRight, "切换右侧抽屉", toggleDrawer, s.Size(32), s.When(func() bool { return a.video(id).DrawerOpen }, s.TextColor(p.Accent)))
					a.fullscreenButton(32)
				})
			})
		})
		ui.Show(wide.Get, func() {
			ui.Column().Style(theme.PaneMotion(), s.Width(350), s.Height(func() float32 { return min(size.Get().Height-48, width()*9/16+234) }),
				s.Padding(16), s.Gap(12), s.Background(p.OverlaySurface), s.BorderWidth(1), s.BorderColor(p.OverlayBorder), s.Radius(theme.RadiusLG)).
				MaterialFunc(func() ui.Material { return theme.PanelMaterial(true) }).Children(func() {
				ui.Text(func() string { return fmt.Sprintf("章节 · %d", len(a.chapters())) }).Style(theme.SectionTitle)
				a.audioChapters(p, current.Get, nil)
			})
		})
	})
	w.DialogFrame(p, sheet, "章节列表", 410, 12, func(panel ui.Element, p theme.Palette) {
		panel.Style(s.Height(460), s.MaxHeight(s.Percent(86)))
		closeSheet := func() { sheet.Set(false) }
		w.DialogTitle("章节列表", "关闭章节列表", closeSheet, nil)
		a.audioChapters(p, current.Get, closeSheet)
	})
}

func (a *App) audioHeading(id tabs.TabID, p theme.Palette, current func() int, short func() bool) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(14), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Width(0), s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
			ui.Text(func() string { return a.video(id).Title }).TooltipTruncated().Style(s.FontSize(20), s.FontWeight(650), s.LineHeight(1.35),
				s.TextColor(p.Text), s.MaxLines(2), s.When(short, s.MaxLines(1), s.FontSize(17)), s.Width(s.Fill))
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(7)).Children(func() {
				ui.DynamicOn(func() string { return a.video(id).Author }, func(name string) {
					if name == "" {
						return
					}
					author := ui.Text(name).Style(theme.Body, s.TextColor(p.TextSecondary), s.MaxLines(1), s.MaxWidth(s.Percent(60)))
					if a.video(id).AuthorMID > 0 {
						author.Role(ui.RoleButton).Focusable().Label("查看 "+name+" 的空间").Style(theme.HoverMotion(), s.Cursor(s.CursorPointer), s.Hover(s.TextColor(p.Accent))).OnClick(func() {
							v := a.video(id)
							a.openUser(v.AuthorMID, v.Author, "")
						})
					}
				})
				ui.DynamicOn(func() string {
					i := current()
					ch := a.chapters()
					if i < 0 || i >= len(ch) {
						return ""
					}
					return ch[i].Content
				}, func(chapter string) {
					if chapter == "" {
						return
					}
					ui.Text(chapter).TooltipTruncated().Style(theme.PaneMotion(), theme.Body, s.TextColor(p.AccentText), s.Width(0), s.MinWidth(0), s.Grow(1), s.MaxLines(1))
				})
			})
		})
		ui.ButtonBase().Label("切回视频").OnClick(a.toggleAudio).Style(theme.TapMotion(), s.Height(34), s.Padding(0, 12), s.Gap(6),
			s.Cursor(s.CursorPointer), s.Radius(theme.RadiusPill), s.Background(p.OverlayHover), s.BorderWidth(1), s.BorderColor(p.OverlayBorder),
			s.Hover(s.Background(p.AccentSoft), s.TextColor(p.AccentText))).Children(func() {
			ui.Icon(w.Monitor).Style(s.Size(16))
			ui.Text("切回视频").Style(theme.Body, s.FontWeight(500))
		})
	})
}

func (a *App) audioTransport(id tabs.TabID, p theme.Palette, live bool, compact func() bool) {
	visible := func(name string) bool { return !slices.Contains(a.cfg.Peek().Player.HiddenControls, name) }
	menu := func(icon *ui.SVG, name string, label func() string, active func() bool, build func(*w.Menu)) {
		w.MenuButton(ui.ButtonBase().Label(name).Tooltip(label), build).Style(theme.TapMotion(), s.Height(34), s.Gap(5), s.Padding(0, 7),
			s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.TextColor(p.TextSecondary), s.When(active, s.TextColor(p.Accent)),
			s.Hover(s.Background(p.OverlayHover), s.TextColor(p.Text))).Children(func() {
			ui.Icon(icon).Style(s.Size(17))
			ui.Show(func() bool { return !compact() }, func() { ui.Text(label).Style(theme.Body, theme.Tabular, s.MaxLines(1)) })
			if icon == w.Clock {
				ui.Show(func() bool { return compact() && a.sleepTimer.Get() > 0 }, func() {
					ui.Text(func() string { n := a.sleepTimer.Get(); return fmt.Sprintf("%02d:%02d", n/60, n%60) }).Style(theme.Micro, theme.Tabular)
				})
			}
		})
	}
	wing := func(align s.Alignment, content func()) {
		ui.Row().Style(s.Width(0), s.Grow(1), s.Justify(align), s.Align(s.Center)).Children(content)
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
		wing(s.Start, func() {
			if live || !visible("循环模式") {
				return
			}
			ui.DynamicOn(func() string { return a.cfg.Get().Player.LoopMode }, func(mode string) {
				icon := loopIcon(mode)
				menu(icon, "播放模式", func() string { return loopNames[max(0, slices.Index(loopModes, mode))] }, func() bool { return mode != "off" }, a.loopMenu)
			})
		})
		skip := !live && visible("下一个")
		if skip {
			w.IconButton(w.SkipBack, "上一个", func() { a.mediaCommand(mygo.MediaPrevious, 0) }, s.Size(40), s.Radius(theme.RadiusPill), s.Hover(s.Background(p.OverlayHover)))
		}
		playing := func() bool { return a.ctrl.Status.Get() == player.Playing }
		label := func() string {
			if playing() {
				return "暂停"
			}
			return "播放"
		}
		ui.ButtonBase().Label(label).Tooltip(label).OnClick(func() { a.toggleVideo(id) }).Style(theme.TapMotion(), s.Size(54),
			s.Background(p.Accent), s.TextColor(p.OnAccent), s.Cursor(s.CursorPointer), s.Radius(theme.RadiusPill),
			s.Hover(s.Background(p.AccentHover)), s.Shadow(s.BoxShadow{Y: 4, Blur: 18, Color: p.Accent.Alpha(.2)})).Children(func() {
			ui.DynamicOn(playing, func(on bool) {
				icon := w.Play
				if on {
					icon = w.Pause
				}
				ui.Icon(icon).Style(theme.HintMotion(), s.Size(26))
			})
		})
		if skip {
			w.IconButton(w.SkipForward, "下一个", func() { a.next(id) }, s.Size(40), s.Radius(theme.RadiusPill), s.Hover(s.Background(p.OverlayHover)))
		}
		wing(s.End, func() {
			menu(w.Clock, "定时关闭", a.timerLabel, func() bool { return a.sleepTimer.Get() != 0 }, a.sleepMenu)
		})
	})
}

func (a *App) audioChapters(p theme.Palette, current func() int, closeSheet func()) {
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.MinHeight(0), s.Gap(3)).Children(func() {
		ui.Dynamic(func() {
			ch := a.chapters()
			for i, c := range ch {
				active := func() bool { return current() == i }
				loop := func() bool { return a.chapterLoop.Get() == i }
				ui.Row().Style(theme.HoverMotion(), s.Width(s.Fill), s.Align(s.Center), s.Radius(theme.RadiusSM),
					s.When(active, s.Background(p.AccentSoft)), s.Hover(s.Background(p.OverlayHover))).Children(func() {
					ui.ButtonBase().Label(c.Content).Style(s.Width(0), s.Grow(1), s.Padding(12, 9), s.Gap(10), s.Cursor(s.CursorPointer)).OnClick(func() {
						a.seek(seconds(c.From))
						if closeSheet != nil {
							closeSheet()
						}
					}).Children(func() {
						ui.Text(stamp(seconds(c.From))).Style(theme.Caption, theme.Tabular, s.TextColor(p.TextMuted))
						ui.Text(c.Content).TooltipTruncated().Style(theme.Body, s.Width(0), s.Grow(1), s.MaxLines(1), s.When(active, s.TextColor(p.AccentText)))
					})
					w.IconButton(w.Repeat1, "单段循环", func() {
						if loop() {
							a.chapterLoop.Set(-1)
						} else {
							a.chapterLoop.Set(i)
							a.seekWithinChapter(seconds(c.From))
						}
					}, s.When(loop, s.TextColor(p.Accent)))
				})
			}
		})
	})
}
