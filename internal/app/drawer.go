package app

import (
	"fmt"
	"slices"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var drawerTabs = []tabs.DrawerTab{tabs.DrawerTabOverview, tabs.DrawerTabComments, tabs.DrawerTabEpisodes, tabs.DrawerTabRelated, tabs.DrawerTabDanmaku, tabs.DrawerTabQueue}

func (a *App) relatedIndex(id tabs.TabID, offset int) int {
	v := ui.Untrack(func() tabs.VideoSnapshot { return a.video(id) })
	for i, f := range catalog {
		if f.caption == v.ID {
			return (i + offset) % len(catalog)
		}
	}
	return offset % len(catalog)
}

func (a *App) drawer(id tabs.TabID, toggle func(), p theme.Palette, overlay func() bool) {
	motion := ui.Untrack(theme.TransitionDrawer)
	motion.Colors = true
	index := func() int { return max(0, slices.Index(drawerTabs, a.video(id).DrawerTab)) }
	mode := func() int { return max(0, slices.Index(modes, a.cfg.Get().Player.DrawerMode)) }
	ui.Column().Label("视频详情").Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0),
		s.Width(theme.DrawerWidth),
		s.Background(p.DrawerSurface),
		s.BorderWidth(0, 0, 0, 1), s.BorderColor(p.DrawerBorder), s.When(overlay, s.Top(12), s.Right(12), s.Bottom(12), s.Radius(theme.RadiusLG), s.Overflow(s.Clip), s.BorderWidth(1), s.Background(p.DrawerOverlaySurface), s.BorderColor(p.DrawerOverlayBorder)), theme.OverlayShadow,
		s.When(func() bool { return !a.video(id).DrawerOpen }, s.Pose(s.Transform{X: theme.DrawerWidth + 12}),
			s.Opacity(0)),
		ui.Animate(motion)).MaterialFunc(func() ui.Material {
		if !overlay() || !a.video(id).DrawerOpen {
			return nil
		}
		return a.overlayMaterial(true, false)
	}).Children(func() {
		ui.Row().Style(s.Padding(16, 12, 12), s.Gap(6)).Children(func() {
			w.SegmentedControl(p, []string{"简介", "评论", "选集", "推荐", "弹幕", "队列"}, index, func(i int) { a.tabs.UpdateVideo(id, func(v *tabs.VideoSnapshot) { v.DrawerTab = drawerTabs[i] }) }, theme.DrawerWidth-60)
			w.IconButton(w.X, "关闭抽屉", toggle, s.Size(28))
		})
		ui.Row().Style(s.Padding(0, 18, 12), s.Gap(8)).Children(func() {
			ui.Text("显示方式").Style(theme.Caption, s.TextColor(p.TextMuted))
			ui.Text(func() string { return modeNames[mode()] }).Label("切换抽屉模式").Tooltip("切换自适应、挤压或覆盖").OnClick(func() { a.change(func(c *store.Config) { c.Player.DrawerMode = modes[(mode()+1)%3] }) }).Style(theme.Caption, s.FontWeight(600),
				s.TextColor(p.Accent), s.Cursor(s.CursorPointer),
				s.Padding(5, 10),
				s.Radius(theme.RadiusXS),
				s.Background(p.AccentSoft),
				s.Hover(s.Background(p.OverlayHover)))
			ui.Spacer()
			ui.Text("浮层材质").Style(theme.Caption, s.TextColor(p.TextMuted))
			ui.Text(func() string {
				return materialNames[max(0, slices.Index(materials, a.cfg.Get().Player.OverlayMaterial))]
			}).Label("切换浮层材质").Tooltip("液态玻璃 / 毛玻璃 / 纯净").OnClick(func() {
				a.change(func(c *store.Config) {
					c.Player.OverlayMaterial = materials[(slices.Index(materials, c.Player.OverlayMaterial)+1)%len(materials)]
				})
			}).Style(theme.Caption, s.FontWeight(600), s.TextColor(p.Accent), s.Cursor(s.CursorPointer), s.Padding(5, 10), s.Radius(theme.RadiusXS), s.Background(p.AccentSoft), s.Hover(s.Background(p.OverlayHover)))
		})
		ui.DynamicOn(index, func(i int) {
			ui.ScrollView().Style(s.Size(s.Fill), s.Padding(8, 18, 22), s.Gap(12)).Children(func() { a.drawerBody(id, drawerTabs[i], p) })
		})
	})
}

func (a *App) drawerBody(id tabs.TabID, tab tabs.DrawerTab, p theme.Palette) {
	v := ui.Untrack(func() tabs.VideoSnapshot { return a.video(id) })
	muted := s.Of(theme.Caption, s.TextColor(p.TextMuted))
	title := s.Of(theme.SectionTitle, s.TextColor(p.Text))
	row := s.Of(s.Padding(12), s.Gap(10), s.Radius(theme.RadiusMD), s.Background(p.Hairline), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.OverlayHover)), ui.Animate(ui.Untrack(theme.TransitionHover)))
	switch tab {
	case tabs.DrawerTabOverview:
		ui.Text(v.Title).Style(title)
		info := card(v)
		if info.Views != "" {
			ui.Row().Style(s.Gap(5)).Children(func() {
				for _, m := range []string{"播放 " + info.Views, "赞 3.2万", "投币 8156", "收藏 1.1万"} {
					pill(m, p)
				}
			})
		}
		ui.Row().Style(s.Padding(12), s.Gap(10), s.Background(p.Hairline), s.Radius(theme.RadiusMD)).Children(func() {
			avatar(v.Author, p)
			ui.Column().Style(s.Gap(3)).Children(func() {
				ui.Text(v.Author).Style(theme.Body, s.FontWeight(600))
				ui.Text("UP 主 · " + info.Date).Style(muted)
			})
		})
		if v.LocalPath != "" {
			ui.Text(v.LocalPath).Style(theme.Body)
			return
		}
		ui.Text("这期从「"+v.ID+"」出发，记录创作过程里最喜欢的几个瞬间。建议戴上耳机，留意最后一段的环境声。\n\n片尾放了制作花絮，还有几段没能剪进正片的素材。欢迎在评论区留下你最喜欢的时间点。").Style(theme.Body, s.LineHeight(1.65), s.TextColor(p.Text))
		ui.Row().Style(s.Gap(6)).Children(func() { pill("#"+v.ID, p); pill("#原创", p); pill("#"+categories[catalog[info.Art].category], p) })
	case tabs.DrawerTabComments:
		comments(p)
	case tabs.DrawerTabQueue:
		a.queueView(id, p)
	case tabs.DrawerTabEpisodes, tabs.DrawerTabDanmaku:
		lines := []string{"来了，正好赶上开场", "这一帧好适合当壁纸", "戴耳机真的不一样", "这里的转场好自然", "前方高能", "细节太多了", "想看幕后花絮", "明天再来看一遍"}
		if tab == tabs.DrawerTabEpisodes {
			lines = []string{"序章 · 从这里开始", "第一幕 · 进入现场", "第二幕 · 故事展开", "第三幕 · 幕后细节", "尾声 · 最后的镜头"}
		}
		for i, line := range lines {
			at := func() time.Duration { return a.ctrl.Duration.Get() * time.Duration(i) / time.Duration(len(lines)) }
			ui.Row().Label(line).OnClick(func() { a.ctrl.Seek(at()) }).Style(row).Children(func() {
				ui.Text(func() string { return stamp(at()) }).Style(theme.Mono, s.TextColor(p.Accent))
				ui.Text(line).Style(theme.Body, s.MaxLines(1))
			})
		}
	case tabs.DrawerTabRelated:
		for i := 1; i <= 8; i++ {
			related := catalog[a.relatedIndex(id, i)].snapshot()
			over := ui.NewSignal(false)
			ui.Box().OnHover(over.Set).Children(func() {
				ui.Row().Label("推荐：" + related.Title).OnClick(func() { a.openPreferred(related) }).Style(row).Children(func() {
					ui.Box().Style(s.Width(104), s.Shrink(0), s.Overflow(s.Clip),
						s.Radius(theme.RadiusSM)).Children(func() { cover := card(related); cover.Caption = ""; cover.Duration = ""; w.Cover(cover) })
					ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
						ui.Text(related.Title).Style(theme.CardTitle)
						ui.Text(fmt.Sprintf("%s · %s", related.Author, card(related).Duration)).Style(muted)
					})
				})
				ui.Show(over.Get, func() {
					ui.DynamicOn(func() bool { return a.cfg.Get().Navigation.ClickOpensInBackground }, func(bg bool) {
						label := "后台新开"
						if bg {
							label = "立即观看"
						}
						ui.Text(label).Label(label).OnClick(func() { a.open(related, bg) }).Style(theme.Micro, s.Position(s.Absolute), s.Left(18), s.Bottom(16), s.Padding(4, 8), s.Background(p.BadgeBg), s.TextColor(p.Text), s.Radius(theme.RadiusXS), s.Cursor(s.CursorPointer), s.Hover(s.TextColor(p.Accent)))
					})
				})
			})
		}
	}
}

func pill(text string, p theme.Palette) {
	ui.Text(text).Style(theme.Micro, theme.Tabular, s.TextColor(p.Text), s.Background(p.Hairline), s.Padding(5, 7), s.Radius(theme.RadiusXS))
}

func comments(p theme.Palette) {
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
	ui.DynamicOn(order.Get, func(i int) {
		sorted := slices.Clone(list)
		if i == 0 {
			slices.SortStableFunc(sorted, func(a, b comment) int { return b.likes - a.likes })
		}
		for _, c := range sorted {
			ui.Row().Style(s.Align(s.Start), s.Gap(10), s.Padding(12), s.Radius(theme.RadiusMD), s.Background(p.Hairline)).Children(func() {
				avatar(c.name, p)
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Row().Children(func() {
						ui.Text(c.name).Style(theme.Body, s.FontWeight(600))
						ui.Spacer()
						ui.Text(c.when).Style(theme.Micro, s.TextColor(p.TextMuted))
					})
					ui.Text(c.body).Style(theme.Body, s.LineHeight(1.5))
					if c.reply != "" {
						ui.Text(c.reply).Style(theme.Caption, s.TextColor(p.TextMuted), s.Background(p.Hairline), s.Padding(8), s.Radius(theme.RadiusSM), s.LineHeight(1.5))
					}
					ui.Text(fmt.Sprintf("赞 %d", c.likes)).Style(theme.Micro, theme.Tabular, s.TextColor(p.TextMuted))
				})
			})
		}
	})
}
