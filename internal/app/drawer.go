package app

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/filter"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func drawerTabs(v tabs.VideoSnapshot, online bool) ([]tabs.DrawerTab, []string) {
	if v.IsLive {
		return []tabs.DrawerTab{tabs.DrawerTabDanmaku, tabs.DrawerTabOverview}, []string{"直播聊天", "直播间简介"}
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
	ui.DynamicOn(func() theme.Palette { return theme.ResolveDrawer(a.cfg.Get().Player.DrawerTheme, appDark) }, func(p theme.Palette) {
		a.drawerPanel(id, open, dismiss, p, overlay)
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

func (a *App) drawerMaterial(dark bool) ui.Material {
	cfg := a.cfg.Get()
	if cfg.Player.DrawerOpacity >= .995 || cfg.Appearance.LiteMode || cfg.Player.OverlayMaterial == "plain" {
		return nil
	}
	tint := drawerTint(dark, cfg.Player.DrawerOpacity)
	if cfg.Player.OverlayMaterial == "frosted" {
		return frostedOverlay{tint: tint}
	}
	return glass.Glass{Clarity: .30, Tint: tint}
}

func (a *App) drawerPanel(id tabs.TabID, open func() bool, dismiss func(), p theme.Palette, overlay func() bool) {
	border := s.RGBA(255, 255, 255, .12)
	if !p.Dark {
		border = s.RGBA(15, 23, 42, .12)
		p.OverlayHover = p.TabHoverBg
		p.BadgeBg = p.Surface
	}

	motion := ui.Untrack(theme.TransitionDrawer)
	motion.Colors = true
	video := ui.Untrack(func() tabs.VideoSnapshot { return a.video(id) })
	online := a.bili != nil && onlineID(video) != ""
	choices, labels := drawerTabs(video, online)
	index := func() int { return max(0, slices.Index(choices, a.video(id).DrawerTab)) }
	ui.Themed(ui.Untrack(p.Theme)).Label("视频详情").OnPointer(blockStage).Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0),
		s.Width(theme.DrawerWidth),
		s.Background(func() s.Color { return drawerTint(p.Dark, a.cfg.Get().Player.DrawerOpacity) }),
		s.BorderWidth(0, 0, 0, 1), s.BorderColor(border), s.When(overlay, s.Top(12), s.Right(12), s.Bottom(12), s.Radius(theme.RadiusLG), s.Overflow(s.Clip), s.BorderWidth(1)), theme.OverlayShadow,
		s.When(func() bool { return !open() }, s.Pose(s.Transform{X: theme.DrawerWidth + 12}),
			s.Opacity(0)),
		ui.Animate(motion)).MaterialFunc(func() ui.Material {
		if !overlay() || !open() {
			return nil
		}
		return a.drawerMaterial(p.Dark)
	}).Children(func() {
		ui.Row().Style(s.Padding(12, 14), s.Gap(6), s.BorderWidth(0, 0, 1, 0), s.BorderColor(border)).Children(func() {
			w.SegmentedControl(p, labels, index, func(i int) { a.tabs.UpdateVideo(id, func(v *tabs.VideoSnapshot) { v.DrawerTab = choices[i] }) }, theme.DrawerWidth-64)
			w.IconButton(w.X, "关闭抽屉", dismiss, s.Size(28))
		})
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
				ui.Column().Style(s.Size(s.Fill), s.Padding(12, 14, 18), s.Gap(6)).Children(func() {
					ui.Show(open, func() { a.drawerBody(id, tab, p) })
				})
				return
			}
			gap := float32(4)
			if tab == tabs.DrawerTabOverview {
				gap = 10
			}
			ui.ScrollView().Style(s.Size(s.Fill), s.Padding(12, 14, 18), s.Gap(gap)).Children(func() {
				a.drawerBody(id, tab, p)
			})
		})
	})
}

func (a *App) drawerBody(id tabs.TabID, tab tabs.DrawerTab, p theme.Palette) {
	v := ui.Untrack(func() tabs.VideoSnapshot { return a.video(id) })
	if tab != tabs.DrawerTabQueue && a.bili != nil && onlineID(v) != "" {
		ui.DynamicOn(a.live.Get, func(b *playback) {
			if b.isVOD() && b.id == id {
				a.liveDrawer(b, tab, p)
			}
		})
		return
	}
	muted := s.Of(theme.Caption, s.TextColor(p.TextMuted))
	title := s.Of(theme.SectionTitle, s.TextColor(p.Text))
	row := s.Of(s.Padding(8, 6), s.Gap(8), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.OverlayHover)), ui.Animate(ui.Untrack(theme.TransitionHover)))
	switch tab {
	case tabs.DrawerTabOverview:
		ui.Text(v.Title).Style(title)
		if v.LocalPath != "" {
			pill("本地视频", p)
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
					pill(m, p)
				}
			})
		}
		ui.Row().Style(s.Padding(8, 10), s.Gap(8), s.Background(p.Bg), s.BorderWidth(1), s.BorderColor(p.Hairline), s.Radius(theme.RadiusMD)).Children(func() {
			avatar(v.Author, p)
			ui.Column().Style(s.Gap(3)).Children(func() {
				ui.Text(v.Author).Style(theme.Body, s.FontWeight(600))
				ui.Text("UP 主 · " + info.Date).Style(muted)
			})
		})
		ui.Text("这期从「"+v.ID+"」出发，记录创作过程里最喜欢的几个瞬间。建议戴上耳机，留意最后一段的环境声。\n\n片尾放了制作花絮，还有几段没能剪进正片的素材。欢迎在评论区留下你最喜欢的时间点。").Style(theme.Body, s.LineHeight(1.65), s.TextColor(p.Text))
		ui.Row().Style(s.Gap(6)).Children(func() { pill("#"+v.ID, p); pill("#原创", p); pill("#"+categories[catalog[info.Art].category], p) })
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
	muted := s.Of(theme.Micro, theme.Tabular, s.TextColor(p.TextMuted), s.MaxLines(1))
	row := s.Of(s.Padding(8, 6), s.Gap(8), s.Align(s.Center), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.OverlayHover)))
	over := ui.NewSignal(false)
	item := ui.Box().OnHover(over.Set).PopoverMenu(a.videoCardMenu(related))
	item.Children(func() {
		ui.ButtonBase().Label(label + "：" + related.Title).OnClick(func() { a.openRelated(related) }).Style(row).Children(func() {
			cover.Caption = ""
			ui.Box().Style(s.Width(104), s.Shrink(0), s.Overflow(s.Clip),
				s.Radius(theme.RadiusSM)).Children(func() { w.CompactCover(cover, 0) })
			ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Text(related.Title).Style(theme.CardTitle)
				if related.Author != "" || cover.Date != "" {
					ui.Row().Style(s.Gap(6)).Children(func() {
						if related.Author != "" {
							ui.Text(related.Author).Style(muted, s.MinWidth(0), s.Shrink(1))
						}
						if cover.Date != "" {
							ui.Text(cover.Date).Style(muted, s.Shrink(0))
						}
					})
				}
				var stats []string
				if cover.Views != "" {
					stats = append(stats, cover.Views+" 播放")
				}
				if danmaku > 0 {
					stats = append(stats, countLabel(danmaku)+" 弹幕")
				}
				if len(stats) > 0 {
					ui.Text(strings.Join(stats, " · ")).Style(muted)
				}
			})
		})
		ui.Show(func() bool { return over.Get() || item.FocusWithin() }, func() {
			ui.DynamicOn(func() bool { return a.cfg.Get().Navigation.OpenRelatedInBackground }, func(bg bool) {
				label := "后台新开"
				if bg {
					label = "立即观看"
				}
				ui.ButtonBase().Label(label).OnClick(func() { a.open(related, bg) }).Style(s.Position(s.Absolute), s.Left(12), s.Top(12), s.Padding(4, 8), s.Background(p.BadgeBg), s.TextColor(p.Text), s.Radius(theme.RadiusXS), s.Cursor(s.CursorPointer), s.Hover(s.TextColor(p.Accent))).Children(func() { ui.Text(label).Style(theme.Micro) })
			})
		})
	})
}

func pill(text string, p theme.Palette) {
	ui.Text(text).Style(theme.Micro, theme.Tabular, s.TextColor(p.Text), s.Background(p.Bg), s.Padding(4, 9), s.Radius(theme.RadiusPill), s.BorderWidth(1), s.BorderColor(p.Hairline))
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
				avatar(c.name, p)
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
