package app

import (
	"fmt"
	"slices"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/filter"
	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func drawerTabs(v media.Video) ([]tabs.DrawerTab, []string) {
	if v.IsLive {
		return []tabs.DrawerTab{tabs.DrawerTabDanmaku, tabs.DrawerTabOverview}, []string{"直播聊天", "直播间简介"}
	}
	if v.IsPGC {
		return []tabs.DrawerTab{tabs.DrawerTabOverview, tabs.DrawerTabComments, tabs.DrawerTabEpisodes, tabs.DrawerTabDanmaku, tabs.DrawerTabMarks, tabs.DrawerTabQueue}, []string{"简介", "评论", "选集", "弹幕", "书签", "队列"}
	}
	if v.LocalPath != "" {
		return []tabs.DrawerTab{tabs.DrawerTabOverview, tabs.DrawerTabMarks, tabs.DrawerTabQueue}, []string{"简介", "书签", "队列"}
	}
	return []tabs.DrawerTab{tabs.DrawerTabOverview, tabs.DrawerTabComments, tabs.DrawerTabEpisodes, tabs.DrawerTabRelated, tabs.DrawerTabAuthor, tabs.DrawerTabDanmaku, tabs.DrawerTabMarks, tabs.DrawerTabQueue}, []string{"简介", "评论", "选集", "推荐", "投稿", "弹幕", "书签", "队列"}
}

func (a *App) drawer(width func() float32, drag *ui.Signal[float32], id tabs.TabID, open func() bool, dismiss func(), appDark bool, overlay func() bool, bottom func() float32) {
	ui.DynamicOn(func() theme.Palette {
		p := theme.ResolveDrawer(a.cfg.Get().Player.DrawerTheme, appDark)
		if theme.Liquid() {
			// Let the same backdrop show through the profile, action and
			// chapter cards without running another blur for each one.
			p.Bg = s.RGBA(226, 237, 255, .065)
			p.TabActiveBg = s.RGBA(235, 244, 255, .18)
		}
		return p
	}, func(p theme.Palette) {
		// A direct action (for example a comment link) may target a hidden page.
		ui.DynamicOn(func() tabs.DrawerTab {
			v := a.video(id)
			if !a.tabs.Drawer(id).Open || v.IsLive {
				return ""
			}
			tab := a.tabs.Drawer(id).Page
			if tab == tabs.DrawerTabTranscript {
				tab = tabs.DrawerTabMarks
			}
			all, names := drawerTabs(v)
			if j := slices.Index(all, tab); j >= 0 && slices.Contains(a.cfg.Get().Player.HiddenDrawer, names[j]) {
				return tab
			}
			return ""
		}, func(extra tabs.DrawerTab) {
			a.drawerPanel(width, drag, id, open, dismiss, p, overlay, bottom, extra)
		})
	})
}

func drawerTint(dark bool, opacity float64) s.Color {
	alpha := float32(max(.5, min(1., opacity)))
	if alpha >= .995 {
		alpha = 1
	}
	if dark {
		return s.RGBA(20, 22, 29, alpha)
	}
	return s.RGBA(255, 255, 255, alpha)
}

func (a *App) drawerBackground(dark bool) s.Color {
	if theme.Liquid() {
		return drawerTint(dark, 1)
	}
	return drawerTint(dark, a.cfg.Get().Player.DrawerOpacity)
}

func (a *App) drawerMaterial(dark bool) ui.Material {
	if !theme.Liquid() && a.cfg.Get().Player.DrawerOpacity >= .995 {
		return nil
	}
	return theme.SurfaceMaterial(a.drawerBackground(dark))
}

func (a *App) reflectDrawer() bool {
	return theme.Liquid() && theme.GlassStrength() > 0 && !theme.ReduceMotion.Get()
}

// Dim only the mirrored video behind a docked drawer, not the lens.
const reflectionOpacity = .38

func drawerReflectionLens() {
	ui.Box().HitTest(func(float32, float32, ui.Rect) bool { return false }).
		Style(s.Position(s.Absolute), s.Insets(0), s.Radius(theme.RadiusLG)).
		MaterialFunc(theme.ControlMaterial)
}

func (a *App) drawerGrip(p theme.Palette, width func() float32, drag *ui.Signal[float32]) {
	var anchor, initial float32
	ui.OnCleanup(func() { drag.Set(0) })
	ui.Box().Label("拖动调整详情栏宽度").Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Width(6), s.Cursor(s.CursorResizeEW), s.Hover(s.Background(p.Accent.Alpha(.4))), s.Pressed(s.Background(p.Accent))).OnPointer(func(e ui.PointerEvent) {
		if e.Button != 0 && e.Kind != ui.PointerCancel {
			return
		}
		switch e.Kind {
		case ui.PointerPress:
			w := ui.Untrack(width)
			initial = w
			anchor = e.Window.X + w
			drag.Set(w)
		case ui.PointerMove:
			if drag.Peek() > 0 {
				drag.Set(max(320, min(720, anchor-e.Window.X)))
			}
		case ui.PointerRelease:
			if drag.Peek() > 0 {
				w := int(ui.Untrack(width) + .5)
				if w >= 320 && w != int(initial+.5) {
					a.change(func(c *store.Config) { c.Appearance.DrawerWidth = w })
				}
			}
			drag.Set(0)
		case ui.PointerCancel:
			drag.Set(0)
		}
	})
}

func drawerSelector(p theme.Palette, name string, labels []string, selected func() int, choose func(int), dismiss func()) ui.Element {
	return ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
		seg := w.SegmentedControl(p, labels, selected, choose, 0)
		seg.Label(name).Style(s.MinWidth(0), s.Grow(1))
		if len(labels) >= 7 {
			for i := range labels {
				seg.Choice(i).Style(s.Padding(5, 2))
			}
		}
		if dismiss != nil {
			w.IconButton(w.X, "关闭抽屉", dismiss, s.Size(28), s.NoShrink(true))
		}
	})
}

func (a *App) drawerPanel(width func() float32, drag *ui.Signal[float32], id tabs.TabID, open func() bool, dismiss func(), p theme.Palette, overlay func() bool, bottom func() float32, extra tabs.DrawerTab) {
	border := s.RGBA(255, 255, 255, .12)
	if !p.Dark {
		border = s.RGBA(15, 23, 42, .12)
		p.OverlayHover = p.TabHoverBg
		p.BadgeBg = p.Surface
		p.DrawerSurface = p.SurfaceElevated
	}

	motion := ui.Untrack(theme.TransitionDrawer)
	motion.Colors = true
	// Pose already slides the whole drawer. A second layout animation
	// leaves the controls at fractional offsets when changing modes.
	motion.Position = false
	video := ui.Untrack(func() media.Video { return a.video(id) })
	choices, labels := drawerTabs(video)
	if !video.IsLive {
		cfg := a.cfg.Peek().Player
		pages := visibleLabels(labels, cfg.DrawerPages, cfg.HiddenDrawer)
		tabsByName := make([]tabs.DrawerTab, 0, len(pages))
		for _, name := range pages {
			tabsByName = append(tabsByName, choices[slices.Index(labels, name)])
		}
		if j := slices.Index(choices, extra); j >= 0 {
			tabsByName = append(tabsByName, extra)
			pages = append(pages, labels[j])
		}
		choices, labels = tabsByName, pages
	}
	index := func() int {
		t := a.tabs.Drawer(id).Page
		if t == tabs.DrawerTabTranscript {
			t = tabs.DrawerTabMarks
		}
		return max(0, slices.Index(choices, t))
	}
	// Keep the inset inside the existing rail so the video, controls and
	// hover target use the same width even in adaptive mode.
	dockedGlass := func() bool { return !overlay() && theme.Liquid() }
	panel := ui.Themed(ui.Untrack(p.Theme)).Label("视频详情").IgnoreInput(func() bool { return !open() }).AccessHidden(func() bool { return !open() }).OnPointer(blockStage).Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(func() float32 {
		if inset := bottom(); inset > 0 {
			return inset
		}
		if overlay() || theme.Liquid() {
			return drawerMargin
		}
		return 0
	}),
		s.Width(func() float32 {
			if dockedGlass() {
				return max(0, width()-20)
			}
			return width()
		}),
		s.Background(func() s.Color { return a.drawerBackground(p.Dark) }),
		s.BorderWidth(0, 0, 0, 1), s.BorderColor(border),
		s.When(func() bool { return overlay() || theme.Liquid() }, s.Top(drawerMargin), s.Right(drawerMargin), s.Radius(theme.RadiusLG), s.Overflow(s.Clip), s.BorderWidth(1)),
		theme.OverlayShadow,
		s.Pose(func() s.Transform {
			if open() {
				return s.Transform{Scale: 1}
			}
			return s.Transform{X: width() + drawerMargin, Scale: 1}
		}),
		s.When(func() bool { return !open() }, s.Opacity(0)),
		ui.Animate(motion)).MaterialFunc(func() ui.Material {
		if !overlay() {
			return nil
		}
		return a.drawerMaterial(p.Dark)
	})
	panel.Children(func() {
		// With no picture under the rail, reflect the nearest slice of the
		// existing video texture. Both views share one player and decoder.
		ui.Show(func() bool {
			return open() && !overlay() && a.reflectDrawer() && a.stageVideoReady(id)
		}, func() {
			passive := func(float32, float32, ui.Rect) bool { return false }
			ui.Video(a.ctrl.VideoPlayer()).Fit(ui.Cover).ObjectPosition(1, .5).HitTest(passive).
				Style(s.Position(s.Absolute), s.Insets(0), s.Opacity(reflectionOpacity), s.Pose(s.Transform{ScaleX: -1}))
			drawerReflectionLens()
		})
		drawerSelector(p, "详情分页", labels, index, func(i int) {
			a.tabs.SetDrawer(id, a.tabs.Drawer(id).Open, choices[i])
		}, dismiss).Style(s.Padding(12, 14), s.BorderWidth(0, 0, 1, 0), s.BorderColor(border))
		ui.DynamicOn(index, func(i int) {
			if video.IsLive {
				if ui.Untrack(func() bool { return a.readingTab(id) }) {
					w.EmptyState(p, w.Radio, "播放后可查看直播间信息和聊天")
					return
				}
				ui.DynamicOn(a.live.Get, func(b *playback) {
					if b != nil && b.id == id && b.isLive() {
						ui.Show(open, func() { a.liveRoomDrawer(b, i == 0, p) })
					}
				})
				return
			}
			tab := choices[i]
			if tab == tabs.DrawerTabComments || tab == tabs.DrawerTabMarks || tab == tabs.DrawerTabDanmaku || tab == tabs.DrawerTabRelated || tab == tabs.DrawerTabAuthor {
				// Lists own their scrolling and need a bounded viewport.
				ui.Column().Style(theme.PaneMotion(), s.Size(s.Fill), s.Padding(12, 14, 18), s.Gap(6)).Children(func() {
					ui.Show(open, func() { a.drawerBody(id, tab, p) })
				})
				return
			}
			gap := float32(4)
			if tab == tabs.DrawerTabOverview {
				gap = 10
			}
			scroll := ui.NewScrollState()
			viewport := drawerScroll(ui.ScrollView(), scroll, p).Style(theme.PaneMotion(), s.Width(s.Fill), s.Height(0), s.Grow(1), s.MinHeight(0))
			if tab == tabs.DrawerTabEpisodes {

				ui.Show(func() bool { return scroll.MaxY() > 0 }, func() {
					ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Align(s.Center), s.Gap(18), s.Padding(5, 10), s.NoShrink(true), s.BorderWidth(1, 0, 0, 0), s.BorderColor(border)).Children(func() {
						w.ActionButton(ui.Button(""), w.ArrowUpToLine, "回到顶部").Disabled(func() bool { return scroll.Y() <= 0 }).OnClick(func() { a.scrollTop(scroll) })
						w.ActionButton(ui.Button(""), w.ArrowDownToLine, "直达底部").Disabled(func() bool { return scroll.Y() >= scroll.MaxY()-0.5 }).OnClick(func() { scroll.ScrollTo(0, scroll.MaxY()) })
					})
				})
			}
			viewport.Children(func() {
				ui.Column().Style(s.Width(s.Fill), w.ViewportMinHeight(viewport), s.Padding(12, 14, 18), s.Gap(gap)).Children(func() {
					a.drawerBody(id, tab, p)
				})
			})
		})
		a.drawerGrip(p, width, drag)
	})
}

func (a *App) drawerBody(id tabs.TabID, tab tabs.DrawerTab, p theme.Palette) {
	v := ui.Untrack(func() media.Video { return a.video(id) })
	if tab == tabs.DrawerTabMarks {
		a.notesPanel(id, p)
		return
	}
	if tab == tabs.DrawerTabQueue {
		a.queueView(id, p)
		return
	}
	if v.IsOnlineVideo() {
		ui.DynamicOn(func() *playback { return a.drawerPlayback(id) }, func(b *playback) {
			if b.isVOD() {
				if b == a.reading.Peek() {
					if tab == tabs.DrawerTabDanmaku {
						w.EmptyState(p, w.Danmaku, "播放后可查看和发送弹幕")
						return
					}
					ui.OnCleanup(ui.Current().After(0, func() {
						if tab == tabs.DrawerTabRelated {
							if b == a.reading.Peek() && b.vod.related.Peek() == nil {
								a.loadRelated(b, v.OnlineID())
							}
							return
						}
						a.loadDrawerDetails(b, v)
					}))
				}
				a.liveDrawer(b, tab, p)
			}
		})
		return
	}
	muted := s.Of(theme.Caption, s.TextColor(p.TextMuted))
	ui.Text(v.Title).Style(theme.SectionTitle, s.TextColor(p.Text))
	if v.LocalPath != "" {
		w.Pill("本地视频", p)
		ui.Text(v.LocalPath).Style(muted)
		if ui.Untrack(func() bool { return a.readingTab(id) }) {
			return
		}
		ui.Text(func() string {
			duration := a.ctrl.Duration.Get()
			if duration <= 0 {
				duration = seconds(v.DurationSec)
			}
			return "时长 · " + stamp(duration)
		}).Style(muted)
		ui.Text(func() string {
			d := a.ctrl.Diag.Get()
			if d.Width <= 0 || d.Height <= 0 {
				return d.VideoCodec
			}
			return fmt.Sprintf("%d × %d  %s", d.Width, d.Height, d.VideoCodec)
		}).Style(muted)
	}
}

func (a *App) openRelated(v media.Video) {
	a.open(v, !a.cfg.Peek().Navigation.OpenRelatedInBackground)
}

func (a *App) drawerVideos(items func() []bili.VideoItem, label string, scroll *ui.ScrollState, current *bili.VideoDetail, p theme.Palette) {
	isCurrent := func(item bili.VideoItem) bool {
		return current != nil && (item.BVID == current.BVID || current.AID > 0 && item.AID == current.AID)
	}
	visible := ui.NewMemoFunc(func() []bili.VideoItem {
		rows := items()
		out := make([]bili.VideoItem, 0, len(rows))
		seen := make(map[string]bool, len(rows))
		for _, item := range rows {
			if item.BVID == "" || seen[item.BVID] {
				continue
			}
			if current != nil && !isCurrent(item) && a.hiddenByProgress(item) {
				continue
			}
			if a.blockedIn(filter.ScopeRelated, snapshot(item), item.HomeLikePct) {
				continue
			}
			seen[item.BVID] = true
			out = append(out, item)
		}
		return out
	}, slices.Equal[[]bili.VideoItem])
	ui.DynamicOn(func() bool { return len(visible.Get()) == 0 }, func(empty bool) {
		if empty {
			w.EmptyState(p, w.EyeOff, "视频已全部过滤")
			return
		}
		drawerScroll(ui.List(visible, func(item bili.VideoItem) string { return item.BVID }, func(item bili.VideoItem, _ ui.ListRow) {
			a.drawerVideoCard(snapshot(item), a.videoItemCard(item), item.Danmaku, label, isCurrent(item), p)
		}).EstimatedRowHeight(88).Style(s.Width(s.Fill), s.Height(0), s.MinHeight(0), s.Grow(1)).Element, scroll, p)
	})
}

func (a *App) drawerVideoCard(related media.Video, cover w.Card, danmaku int64, label string, current bool, p theme.Palette) {
	row := s.Of(theme.HoverMotion(), s.Padding(8, 6), s.Gap(8), s.Align(s.Center), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.OverlayHover)))
	cover.Title, cover.Author, cover.Caption = related.Title, related.Author, ""
	o := w.CompactRowOptions{Drawer: true, Current: current}
	if danmaku > 0 {
		o.Danmaku = countLabel(danmaku)
	}
	if current {
		w.ContextMenu(ui.Box(), func(m *w.Menu) { a.videoMediaItems(m, related) }).Label("当前视频："+related.Title).Style(s.Width(s.Fill), s.Padding(8, 6), s.Radius(theme.RadiusSM), s.Background(p.AccentSoft)).Children(func() {
			w.CompactVideoRow(p, cover, o)
		})
		return
	}
	over := ui.NewSignal(false)
	action := a.bindCard(&cover, related)
	item := w.ContextMenu(ui.Box().OnHover(func(in bool) { over.Set(in); action.hover(in) }), action.menu(""))
	o.CoverAction = func() (*ui.SVG, string, func()) {
		if cover.OpenFeedback() != "" || !(over.Get() || item.FocusWithin()) {
			return nil, "", nil
		}
		return alternateVideoAction(a.cfg.Get().Navigation.OpenRelatedInBackground, action.open)
	}
	item.Children(func() {
		ui.ButtonBase().Label(label + "：" + related.Title).OnClick(func() {
			action.open(!a.cfg.Peek().Navigation.OpenRelatedInBackground)
		}).Style(row).Children(func() { w.CompactVideoRow(p, cover, o) })
	})
}
