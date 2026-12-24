package app

import (
	"fmt"
	"unicode/utf8"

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
	tabs.SectionHome: {"首页", w.Home}, tabs.SectionHot: {"热榜", w.Flame}, tabs.SectionLive: {"直播", w.Radio}, tabs.SectionDynamic: {"动态", w.Dynamic}, tabs.SectionWatchLater: {"稍后再看", w.WatchLater}, tabs.SectionFavorites: {"收藏", w.Bookmark}, tabs.SectionHistory: {"历史", w.Clock}, tabs.SectionSettings: {"设置", w.Settings}, tabs.SectionDevPreview: {"组件预览", w.Sparkles},
}

func chromeMotion() s.Attr {
	t := ui.Untrack(theme.TransitionOverlay)
	t.Pose = !theme.ReduceMotion.Peek()
	return ui.Animate(t)
}

func (a *App) rail(p theme.Palette, hidden, hideTop func() bool) {
	ui.Column().OnHover(a.edge.Set).Style(s.ZIndex(1), s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0),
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
				ui.Box().Style(s.Size(38)).Children(func() {
					w.IconButton(info.icon, info.title, func() { a.jump(sec) }, s.Size(38), s.Radius(theme.RadiusMD), s.TextColor(p.TextSecondary), s.Hover(s.Background(p.TabHoverBg)), s.When(active, s.Background(p.AccentSoft), s.TextColor(p.AccentText)))
					if sec == tabs.SectionSettings {
						a.updateDot(p, 4, 4)
					}
					if sec == tabs.SectionDynamic || sec == tabs.SectionFavorites || sec == tabs.SectionWatchLater {
						railBadge(p, func() int { return a.badgeCount(sec) })
					}
				})
			})
		}
		for _, sec := range []tabs.BrowseSection{tabs.SectionHome, tabs.SectionHot, tabs.SectionLive, tabs.SectionDynamic, tabs.SectionWatchLater, tabs.SectionFavorites, tabs.SectionHistory} {
			item(sec)
		}
		ui.Spacer()
		w.IconButton(w.EyeOff, "无痕模式", func() { a.change(func(c *store.Config) { c.Player.Incognito = !c.Player.Incognito }) }, s.When(func() bool { return a.cfg.Get().Player.Incognito }, s.TextColor(p.Accent), s.Background(p.TabHoverBg)))
		ui.Show(func() bool { return a.cfg.Get().Player.Incognito }, func() { ui.Text("无痕").Style(theme.Micro, s.TextColor(p.Accent)) })
		if dev.Enabled() {
			item(tabs.SectionDevPreview)
		}
		ui.DynamicOn(a.auth.Get, func(auth AuthSnapshot) {
			info := auth.Account
			if auth.IsBooting() {
				ui.Box().Style(s.Size(30), s.Radius(theme.RadiusPill), s.Background(p.TabHoverBg))
				return
			}
			if !auth.IsSignedIn() {
				tip := "登录哔哩哔哩账号"
				if auth.Reason != "" {
					tip = auth.Reason
				}
				w.IconButton(w.User, tip, func() { a.loginOpen.Set(true) }, s.Size(38), s.Radius(theme.RadiusMD), s.TextColor(p.TextSecondary), s.Hover(s.Background(p.TabHoverBg)))
				return
			}
			tip := info.displayName()
			ui.ButtonBase().Label(tip).Tooltip(tip).OnClick(func() { a.loginOpen.Set(true) }).Style(
				s.Size(38), s.Radius(theme.RadiusMD), s.Cursor(s.CursorPointer),
				s.Hover(s.Background(p.TabHoverBg)),
				ui.Animate(ui.Untrack(theme.TransitionHover)),
			).Children(func() {
				avatar := ui.Box().Style(s.Size(26), s.Shrink(0), s.Radius(theme.RadiusPill), s.Overflow(s.Clip), s.Align(s.Center), s.Justify(s.Center))
				if info.AvatarURL != "" {
					avatar = avatar.Style(s.Background(p.SurfaceHover), s.BorderWidth(1), s.BorderColor(p.HairlineStrong))
					avatar.Children(func() {
						w.RemoteImage(info.AvatarURL, 96).Style(s.Size(s.Fill), s.Radius(theme.RadiusPill))
					})
				} else {
					avatar = avatar.Style(s.Background(p.AccentSoft), s.BorderWidth(1), s.BorderColor(p.Hairline))
					avatar.Children(func() {
						r, _ := utf8.DecodeRuneInString(info.Name)
						if r == utf8.RuneError || r == 0 {
							r = '?'
						}
						ui.Text(string(r)).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(p.AccentText))
					})
				}
			})
		})
		ui.DynamicOn(func() string { return a.cfg.Get().Appearance.Theme }, func(mode string) {
			icon, tip, next := w.Monitor, "外观：跟随系统（点击切至日间）", "light"
			switch mode {
			case "light":
				icon, tip, next = w.Sun, "外观：日间模式（点击切至夜间）", "dark"
			case "dark":
				icon, tip, next = w.Moon, "外观：夜间模式（点击切至跟随系统）", "system"
			}
			change := func() { a.change(func(c *store.Config) { c.Appearance.Theme = next }) }
			w.IconButton(icon, tip, change, s.Size(38), s.Radius(theme.RadiusMD), s.TextColor(p.TextSecondary), s.Hover(s.Background(p.TabHoverBg)))
		})
		item(tabs.SectionSettings)
	})
}

func (a *App) updateDot(p theme.Palette, top, right float32) {
	ui.Show(a.hasAvailableUpdate, func() {
		ui.Box().HitTest(func(float32, float32, ui.Rect) bool { return false }).Style(s.Position(s.Absolute), s.Top(top), s.Right(right), s.Size(7), s.Radius(theme.RadiusPill), s.Background(p.Accent))
	})
}

func railBadge(p theme.Palette, count func() int) {
	ui.DynamicOn(count, func(n int) {
		if n <= 0 {
			return
		}
		label := fmt.Sprintf("%d", n)
		if n > 99 {
			label = "99+"
		}
		passive := func(float32, float32, ui.Rect) bool { return false }
		ui.Box().HitTest(passive).Style(s.Position(s.Absolute), s.Top(-2), s.Right(4), s.MinWidth(16), s.Height(16), s.Padding(0, 4), s.Radius(theme.RadiusPill), s.Background(p.Accent), s.BorderWidth(1.5), s.BorderColor(p.RailBg), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Text(label).HitTest(passive).Style(s.FontSize(10), s.FontWeight(700), theme.Tabular, s.TextColor(p.OnAccent))
		})
	})
}

func (a *App) badgeCount(sec tabs.BrowseSection) int {
	nav := a.cfg.Get().Navigation
	signed := a.auth.Get().IsSignedIn()
	switch sec {
	case tabs.SectionDynamic:
		if nav.ShowDynamicBadge && signed {
			return a.dynamicUnread.Get()
		}
	case tabs.SectionWatchLater:
		if nav.ShowWatchLaterBadge && (signed || a.bili == nil) {
			return max(0, a.watchLaterCount.Get())
		}
	case tabs.SectionFavorites:
		if nav.ShowFavoritesBadge && signed {
			return max(0, a.favoritesCount.Get())
		}
	}
	return 0
}
