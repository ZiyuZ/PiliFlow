package app

import (
	"fmt"
	"slices"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/filter"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func drawerTabs(v tabs.VideoSnapshot, online bool) ([]tabs.DrawerTab, []string) {
	if v.IsLive {
		return []tabs.DrawerTab{tabs.DrawerTabDanmaku, tabs.DrawerTabOverview}, []string{"直播聊天", "直播间简介"}
	}
	if v.IsPGC {
		return []tabs.DrawerTab{tabs.DrawerTabOverview, tabs.DrawerTabComments, tabs.DrawerTabEpisodes, tabs.DrawerTabDanmaku, tabs.DrawerTabQueue}, []string{"简介", "评论", "选集", "弹幕", "队列"}
	}
	if v.LocalPath != "" {
		return []tabs.DrawerTab{tabs.DrawerTabOverview, tabs.DrawerTabQueue}, []string{"简介", "队列"}
	}
	choices := []tabs.DrawerTab{tabs.DrawerTabOverview, tabs.DrawerTabComments, tabs.DrawerTabEpisodes, tabs.DrawerTabRelated}
	labels := []string{"简介", "评论", "选集", "推荐"}
	if online {
		choices = append(choices, tabs.DrawerTabAuthor)
		labels = append(labels, "投稿")
	}
	return append(choices, tabs.DrawerTabDanmaku, tabs.DrawerTabQueue), append(labels, "弹幕", "队列")
}

func (a *App) relatedIndex(id tabs.TabID, offset int) int {
	v := ui.Untrack(func() tabs.VideoSnapshot { return a.video(id) })
	for i, f := range catalog {
		if f.caption == v.ID {
			return (i + offset) % len(catalog)
		}
	}
	return offset % len(catalog)
}

func (a *App) drawer(id tabs.TabID, open func() bool, dismiss func(), appDark bool, overlay func() bool) {
	ui.DynamicOn(func() theme.Palette {
		p := theme.ResolveDrawer(a.cfg.Get().Player.DrawerTheme, appDark)
		if a.liquidDrawer() {
			// Let the same backdrop show through the profile, action and
			// chapter cards without running another blur for each one.
			if p.Dark {
				p.Bg = s.RGBA(226, 237, 255, .065)
				p.TabActiveBg = s.RGBA(235, 244, 255, .18)
			} else {
				p.Bg = s.RGBA(255, 255, 255, .46)
			}
		}
		return p
	}, func(p theme.Palette) {
		a.drawerPanel(id, open, dismiss, p, overlay)
	})
}

func (a *App) liquidDrawer() bool {
	cfg := a.cfg.Get()
	return !cfg.Appearance.LiteMode && cfg.Player.OverlayMaterial == "liquid"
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
	if a.liquidDrawer() {
		return drawerTint(dark, 1)
	}
	return drawerTint(dark, a.cfg.Get().Player.DrawerOpacity)
}

func (a *App) drawerMaterial(dark bool) ui.Material {
	if a.liquidDrawer() {
		return a.drawerLens(dark, false)
	}
	cfg := a.cfg.Get()
	if !cfg.Appearance.LiteMode && cfg.Player.OverlayMaterial == "frosted" && cfg.Player.DrawerOpacity < .995 {
		return frostedOverlay{tint: a.drawerBackground(dark)}
	}
	return nil
}

func (a *App) drawerLens(dark, docked bool) liquidOverlay {
	k := float32(a.cfg.Get().Player.GlassStrength) / 100
	// Use the control bar's curve, with more backing under long text.
	alpha := glassTintAlpha(k) + .15
	if docked {
		alpha += .62 * (1 - alpha)
	}
	return liquidOverlay{strength: k, tint: drawerTint(dark, 1).Alpha(alpha), dark: dark, drawer: true}
}

func (a *App) reflectDrawer() bool {
	return a.liquidDrawer() && a.cfg.Get().Player.GlassStrength > 0 && !theme.ReduceMotion.Get()
}

func (a *App) drawerReflectionLens(dark bool) {
	ui.Box().HitTest(func(float32, float32, ui.Rect) bool { return false }).
		Style(s.Position(s.Absolute), s.Insets(0), s.Radius(theme.RadiusLG)).
		MaterialFunc(func() ui.Material { return a.drawerLens(dark, true) })
}

// App.View rebuilds the shell when the development theme tokens change.
func drawerWidth() float32 { return theme.Current.Peek().DrawerWidth }

func drawerSelector(p theme.Palette, name string, labels []string, selected func() int, choose func(int), dismiss func()) ui.Element {
	return ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
		seg := w.SegmentedControl(p, labels, selected, choose, 0)
		seg.Label(name).Style(s.MinWidth(0), s.Grow(1))
		if len(labels) >= 7 {
			for i := range labels {
				seg.Choice(i).Style(s.Padding(5, 4))
			}
		}
		if dismiss != nil {
			w.IconButton(w.X, "关闭抽屉", dismiss, s.Size(28), s.NoShrink(true))
		}
	})
}

func (a *App) drawerPanel(id tabs.TabID, open func() bool, dismiss func(), p theme.Palette, overlay func() bool) {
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
	video := ui.Untrack(func() tabs.VideoSnapshot { return a.video(id) })
	online := a.bili != nil && isOnlineVideo(video)
	choices, labels := drawerTabs(video, online)
	index := func() int { return max(0, slices.Index(choices, a.video(id).DrawerTab)) }
	// Keep the inset inside the existing rail so the video, controls and
	// hover target use the same width even in adaptive mode.
	dockedGlass := func() bool { return !overlay() && a.liquidDrawer() }
	panel := ui.Themed(ui.Untrack(p.Theme)).Label("视频详情").OnPointer(blockStage).Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0),
		s.Width(drawerWidth()),
		s.Background(func() s.Color { return a.drawerBackground(p.Dark) }),
		s.BorderWidth(0, 0, 0, 1), s.BorderColor(border),
		s.When(func() bool { return overlay() || a.liquidDrawer() }, s.Top(12), s.Right(12), s.Bottom(12), s.Radius(theme.RadiusLG), s.Overflow(s.Clip), s.BorderWidth(1)),
		s.When(dockedGlass, s.Width(drawerWidth()-20)), theme.OverlayShadow,
		s.When(func() bool { return !open() }, s.Pose(s.Transform{X: drawerWidth() + 12}),
			s.Opacity(0)),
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
				Style(s.Position(s.Absolute), s.Insets(0), s.Pose(s.Transform{ScaleX: -1}))
			a.drawerReflectionLens(p.Dark)
		})
		drawerSelector(p, "详情分页", labels, index, func(i int) {
			a.tabs.UpdateVideo(id, func(v *tabs.VideoSnapshot) { v.DrawerTab = choices[i] })
		}, dismiss).Style(s.Padding(12, 14), s.BorderWidth(0, 0, 1, 0), s.BorderColor(border))
		ui.DynamicOn(index, func(i int) {
			if video.IsLive {
				ui.DynamicOn(a.live.Get, func(b *playback) {
					if b != nil && b.id == id && b.isLive() {
						ui.Show(open, func() { a.liveRoomDrawer(b, i == 0, p) })
					}
				})
				return
			}
			tab := choices[i]
			if online && (tab == tabs.DrawerTabDanmaku || tab == tabs.DrawerTabRelated || tab == tabs.DrawerTabAuthor) {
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
			ui.ScrollView().Style(theme.PaneMotion(), s.Size(s.Fill), s.Padding(12, 14, 18), s.Gap(gap)).Children(func() {
				a.drawerBody(id, tab, p)
			})
		})
	})
}

func (a *App) drawerBody(id tabs.TabID, tab tabs.DrawerTab, p theme.Palette) {
	v := ui.Untrack(func() tabs.VideoSnapshot { return a.video(id) })
	if tab != tabs.DrawerTabQueue && a.bili != nil && isOnlineVideo(v) {
		ui.DynamicOn(a.live.Get, func(b *playback) {
			if b.isVOD() && b.id == id {
				a.liveDrawer(b, tab, p)
			}
		})
		return
	}
	muted := s.Of(theme.Caption, s.TextColor(p.TextMuted))
	title := s.Of(theme.SectionTitle, s.TextColor(p.Text))
	row := s.Of(theme.HoverMotion(), s.Padding(8, 6), s.Gap(8), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.OverlayHover)), ui.Animate(ui.Untrack(theme.TransitionHover)))
	switch tab {
	case tabs.DrawerTabOverview:
		ui.Text(v.Title).Style(title)
		if v.LocalPath != "" {
			w.Pill("本地视频", p)
			ui.Text(v.LocalPath).Style(muted)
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
			return
		}
		info := card(v)
		if info.Views != "" {
			ui.Row().Style(s.Gap(5), s.Wrap(true)).Children(func() {
				for _, m := range []string{"播放 " + info.Views, "赞 3.2万", "投币 8156", "收藏 1.1万"} {
					w.Pill(m, p)
				}
			})
		}
		ui.Row().Style(s.Padding(8, 10), s.Gap(8), s.Background(p.Bg), s.BorderWidth(1), s.BorderColor(p.Hairline), s.Radius(theme.RadiusMD)).Children(func() {
			w.Avatar(p, "", v.Author, 34)
			ui.Column().Style(s.Gap(3)).Children(func() {
				ui.Text(v.Author).Style(theme.Body, s.FontWeight(600))
				ui.Text("UP 主 · " + info.Date).Style(muted)
			})
		})
		ui.Text("这期从「"+v.ID+"」出发，记录创作过程里最喜欢的几个瞬间。建议戴上耳机，留意最后一段的环境声。\n\n片尾放了制作花絮，还有几段没能剪进正片的素材。欢迎在评论区留下你最喜欢的时间点。").Style(theme.Body, s.LineHeight(1.65), s.TextColor(p.Text))
		ui.Row().Style(s.Gap(6)).Children(func() {
			w.Pill("#"+v.ID, p)
			w.Pill("#原创", p)
			w.Pill("#"+categories[catalog[info.Art].category], p)
		})
	case tabs.DrawerTabComments:
		a.comments(p)
	case tabs.DrawerTabQueue:
		a.queueView(id, p)
	case tabs.DrawerTabEpisodes, tabs.DrawerTabDanmaku:
		lines := []string{"来了，正好赶上开场", "这一帧好适合当壁纸", "戴耳机真的不一样", "这里的转场好自然", "前方高能", "细节太多了", "想看幕后花絮", "明天再来看一遍"}
		if tab == tabs.DrawerTabEpisodes {
			lines = []string{"序章 · 从这里开始", "第一幕 · 进入现场", "第二幕 · 故事展开", "第三幕 · 幕后细节", "尾声 · 最后的镜头"}
		}
		for i, line := range lines {
			at := func() time.Duration { return a.ctrl.Duration.Get() * time.Duration(i) / time.Duration(len(lines)) }
			ui.Row().Label(line).OnClick(func() { a.seek(at()) }).Style(row).Children(func() {
				ui.Text(func() string { return stamp(at()) }).Style(theme.Mono, s.TextColor(p.Accent))
				ui.Text(line).Style(theme.Body, s.MaxLines(1))
			})
		}
	case tabs.DrawerTabRelated:
		for i := 1; i <= 8; i++ {
			v := catalog[a.relatedIndex(id, i)].snapshot()
			ui.Show(func() bool { return !a.blockedIn(filter.ScopeRelated, v) }, func() { a.drawerVideoCard(v, card(v), 0, "推荐", p) })
		}
	}
}

func (a *App) openRelated(v tabs.VideoSnapshot) {
	a.open(v, !a.cfg.Peek().Navigation.OpenRelatedInBackground)
}

func (a *App) drawerVideos(items func() []bili.VideoItem, label string, scroll *ui.ScrollState, p theme.Palette) {
	visible := ui.NewMemoFunc(func() []bili.VideoItem {
		rows := items()
		out := make([]bili.VideoItem, 0, len(rows))
		seen := make(map[string]bool, len(rows))
		for _, item := range rows {
			if item.BVID == "" || seen[item.BVID] || a.blockedIn(filter.ScopeRelated, snapshot(item)) {
				continue
			}
			seen[item.BVID] = true
			out = append(out, item)
		}
		return out
	}, slices.Equal[[]bili.VideoItem])
	ui.Show(func() bool { return len(items()) > 0 && len(visible.Get()) == 0 }, func() {
		ui.Text("视频已全部过滤").Style(theme.Caption, s.TextColor(p.TextMuted))
	})
	ui.List(visible, func(item bili.VideoItem) string { return item.BVID }, func(item bili.VideoItem, _ ui.ListRow) {
		a.drawerVideoCard(snapshot(item), liveCard(item), item.Danmaku, label, p)
	}).EstimatedRowHeight(88).Style(s.Width(s.Fill), s.Height(0), s.MinHeight(0), s.Grow(1)).TrackScroll(scroll)
}

func (a *App) drawerVideoCard(related tabs.VideoSnapshot, cover w.Card, danmaku int64, label string, p theme.Palette) {
	row := s.Of(theme.HoverMotion(), s.Padding(8, 6), s.Gap(8), s.Align(s.Center), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.OverlayHover)))
	over := ui.NewSignal(false)
	action := a.bindCard(&cover, related)
	item := ui.Box().OnHover(over.Set).PopoverMenu(action.menu(""))
	cover.Title, cover.Author, cover.Caption = related.Title, related.Author, ""
	o := w.CompactRowOptions{Drawer: true}
	if danmaku > 0 {
		o.Danmaku = countLabel(danmaku)
	}
	o.CoverAction = func() (*ui.SVG, string, func()) {
		if cover.OpenFeedback() != "" || !(over.Get() || item.FocusWithin()) {
			return nil, "", nil
		}
		if a.cfg.Get().Navigation.OpenRelatedInBackground {
			return w.Play, "立即观看", func() { action.open(true) }
		}
		return w.TabPlus, "在后台新标签页打开", func() { action.open(false) }
	}
	item.Children(func() {
		ui.ButtonBase().Label(label + "：" + related.Title).OnClick(func() {
			action.open(!a.cfg.Peek().Navigation.OpenRelatedInBackground)
		}).Style(row).Children(func() { w.CompactVideoRow(p, cover, o) })
	})
}

func (a *App) comments(p theme.Palette) {
	// Newest first. Sort a copy so switching back always restores chronology.
	type comment struct {
		name, when, body, reply string
		likes                   int
	}
	list := []comment{
		{"北方慢车", "刚刚", "有没有人和我一样，看到片尾才想起手里的茶已经凉了？", "", 8},
		{"白桃汽水", "18 分钟前", "戴着耳机听了两遍，第二遍才注意到左边传来的脚步声。", "耳朵借我：又倒回去听了一次，真的有！", 256},
		{"林间投递员", "42 分钟前", "收藏了，周末回家用大屏和爸妈一起看。", "", 63},
		{"十二月的海", "1 小时前", "片头的光线一点点亮起来，蹲一期幕后，想知道是怎么拍的。", "UP 主：正在整理素材，下一期见。", 1284},
		{"胶片日记", "昨天", "最后一个长镜头舍不得快进。", "", 137},
	}
	order := ui.NewSignal(0)
	ui.Row().Children(func() {
		ui.Text(fmt.Sprintf("评论 %d", len(list))).Style(theme.SectionTitle, theme.Tabular)
		ui.Spacer()
		w.SegmentedControl(p, []string{"最热", "最新"}, order.Get, order.Set, 116)
	})
	ui.Dynamic(func() {
		i := order.Get()
		sorted := slices.Clone(list)
		if i == 0 {
			slices.SortStableFunc(sorted, func(a, b comment) int { return b.likes - a.likes })
		}
		for _, c := range sorted {
			if a.filterEngine().MatchComment(filter.CommentInput{Author: c.name, Content: c.body}) {
				continue
			}
			ui.Row().Style(s.Align(s.Start), s.Gap(10), s.Padding(10, 2), s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.Hairline)).Children(func() {
				w.Avatar(p, "", c.name, 34)
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Row().Children(func() {
						ui.Text(c.name).Style(theme.Body, s.FontWeight(600))
						ui.Spacer()
						ui.Text(c.when).Style(theme.Micro, s.TextColor(p.TextMuted))
					})
					ui.Text(c.body).Style(theme.Body, s.LineHeight(1.5))
					if c.reply != "" && !a.filterEngine().MatchComment(filter.CommentInput{Content: c.reply}) {
						ui.Text(c.reply).Style(theme.Caption, s.TextColor(p.TextMuted), s.Background(p.Bg), s.Padding(6, 10), s.BorderWidth(0, 0, 0, 2), s.BorderColor(p.HairlineStrong), s.Radius(theme.RadiusSM), s.LineHeight(1.5))
					}
					ui.Text(fmt.Sprintf("赞 %d", c.likes)).Style(theme.Micro, theme.Tabular, s.TextColor(p.TextMuted))
				})
			})
		}
	})
}
