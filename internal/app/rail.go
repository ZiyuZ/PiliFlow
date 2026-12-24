package app

import (
	"github.com/ZiyuZ/PiliFlow/internal/dev"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type section struct {
	title string
	icon  *ui.SVG
}

var sections = map[tabs.BrowseSection]section{
	tabs.SectionHome: {"首页", w.Home}, tabs.SectionDynamic: {"动态", w.Flame}, tabs.SectionFavorites: {"收藏", w.Bookmark}, tabs.SectionHistory: {"历史", w.Clock}, tabs.SectionSettings: {"设置", w.Settings}, tabs.SectionDevPreview: {"组件预览", w.Sparkles},
}

func chromeMotion() s.Attr {
	t := ui.Untrack(theme.TransitionOverlay)
	t.Pose = !theme.ReduceMotion.Peek()
	return ui.Animate(t)
}

func (a *App) rail(p theme.Palette, hidden, hideTop func() bool) {
	ui.Column().OnHover(a.edge.Set).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0),
		s.Width(theme.RailWidth),
		s.Background(p.RailBg),
		s.Align(s.Center),
		s.Padding(14, 0),
		s.Gap(8),
		s.When(func() bool { return !hideTop() }, s.Top(theme.TitleBarHeight)),
		s.When(func() bool { return hidden() && !a.edge.Get() }, s.X(-theme.RailWidth+7),
			s.Opacity(0)),
		s.When(a.full.Get, s.X(-theme.RailWidth),
			s.Opacity(0)), chromeMotion()).Children(func() {
		item := func(sec tabs.BrowseSection) {
			active := func() bool { return a.tabs.ActiveID.Get() == tabs.BrowseTabID && a.tabs.BrowseSec.Get() == sec }
			info := sections[sec]
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center)).Children(func() {
				ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(10), s.Size(3, 18),
					s.Radius(theme.RadiusXS),
					s.Background(p.Accent),
					s.Opacity(0),
					s.When(active,
						s.Opacity(1)),
					ui.Animate(ui.Untrack(theme.TransitionTab)))
				w.IconButton(info.icon, info.title, func() { a.jump(sec) }, s.Size(38), s.Radius(theme.RadiusMD), s.TextColor(p.TextSecondary), s.Hover(s.Background(p.TabHoverBg)), s.When(active, s.Background(p.AccentSoft), s.TextColor(p.AccentText)))
			})
		}
		for _, sec := range []tabs.BrowseSection{tabs.SectionHome, tabs.SectionDynamic, tabs.SectionFavorites, tabs.SectionHistory} {
			item(sec)
		}
		ui.Spacer()
		if dev.Enabled() {
			item(tabs.SectionDevPreview)
		}
		ui.DynamicOn(func() string { return a.cfg.Get().Appearance.Theme }, func(mode string) {
			icon, tip, next := w.Monitor, "外观：跟随系统（点击切至日间）", "light"
			switch mode {
			case "light":
				icon, tip, next = w.Sun, "外观：日间模式（点击切至夜间）", "dark"
			case "dark":
				icon, tip, next = w.Moon, "外观：夜间模式（点击切至跟随系统）", "system"
			}
			change := func() { a.change(func(c *store.Config) { c.Appearance.Theme = next }) }
			ui.Box().Style(s.Size(38)).Children(func() {
				w.IconButton(icon, tip, change, s.Size(38), s.TextColor(p.TextSecondary), s.Hover(s.Background(p.TabHoverBg)))
				if mode == "system" {
					ui.Box().OnClick(change).Tooltip(tip).Style(s.Position(s.Absolute), s.Right(0), s.Bottom(0), s.Size(16), s.Radius(theme.RadiusPill), s.Background(p.Accent), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).Children(func() { ui.Text("A").Style(theme.Micro, s.FontWeight(700), s.TextColor(p.OnAccent)) })
				}
			})
		})
		item(tabs.SectionSettings)
	})
}
