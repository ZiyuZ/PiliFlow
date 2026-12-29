package app

import (
	"slices"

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

var defaultRail = []tabs.BrowseSection{
	tabs.SectionHome, tabs.SectionHot, tabs.SectionLive, tabs.SectionDynamic,
	tabs.SectionMessages, tabs.SectionWatchLater, tabs.SectionFavorites, tabs.SectionHistory,
}

var railBadges = map[tabs.BrowseSection]func(*store.NavigationConfig) *bool{
	tabs.SectionDynamic:    func(n *store.NavigationConfig) *bool { return &n.ShowDynamicBadge },
	tabs.SectionMessages:   func(n *store.NavigationConfig) *bool { return &n.ShowMessageBadge },
	tabs.SectionWatchLater: func(n *store.NavigationConfig) *bool { return &n.ShowWatchLaterBadge },
	tabs.SectionFavorites:  func(n *store.NavigationConfig) *bool { return &n.ShowFavoritesBadge },
}

// Keep hidden pages in the order so showing one restores its position.
func railOrder(nav store.NavigationConfig) []tabs.BrowseSection {
	if len(nav.RailOrder) == 0 {
		return defaultRail
	}
	order := make([]tabs.BrowseSection, 0, len(defaultRail))
	for _, name := range nav.RailOrder {
		sec := tabs.BrowseSection(name)
		if slices.Contains(defaultRail, sec) && !slices.Contains(order, sec) {
			order = append(order, sec)
		}
	}
	for _, sec := range defaultRail {
		if !slices.Contains(order, sec) {
			order = append(order, sec)
		}
	}
	return order
}

func railVisible(nav store.NavigationConfig, sec tabs.BrowseSection) bool {
	return sec == tabs.SectionHome || !slices.Contains(nav.HiddenRailItems, string(sec))
}

var sections = map[tabs.BrowseSection]section{
	tabs.SectionMessages: {"消息", w.Bell}, tabs.SectionHome: {"首页", w.Home}, tabs.SectionHot: {"热榜", w.Flame}, tabs.SectionLive: {"直播", w.Radio}, tabs.SectionDynamic: {"动态", w.Dynamic}, tabs.SectionWatchLater: {"稍后再看", w.WatchLater}, tabs.SectionFavorites: {"收藏", w.Bookmark}, tabs.SectionHistory: {"历史", w.Clock}, tabs.SectionSettings: {"设置", w.Settings}, tabs.SectionDevPreview: {"组件预览", w.Sparkles},
}

func chromeMotion() s.Attr {
	t := ui.Untrack(theme.TransitionOverlay)
	t.Pose = !theme.ReduceMotion.Peek()
	return ui.Animate(t)
}

func (a *App) rail(p theme.Palette, hidden, hideTop func() bool) {
	ui.Column().OnHover(a.edge.Set).Style(s.ZIndex(1), s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0),
		s.Width(theme.RailWidth),
		s.Background(p.RailBg), s.TextColor(p.Text),
		s.Overflow(s.Clip),
		s.When(func() bool { return !hideTop() }, s.Top(theme.TitleBarHeight)),
		s.When(func() bool { return hidden() && !a.edge.Get() }, s.X(-theme.RailWidth+7),
			s.Opacity(0)),
		s.When(a.full.Get, s.X(-theme.RailWidth),
			s.Opacity(0)), chromeMotion()).MaterialFunc(theme.FloatingChrome(p.Dark, hidden)).Children(func() {
		concealed := func() bool { return a.full.Get() || hidden() && !a.edge.Get() }
		column := ui.Column().IgnoreInput(concealed).AccessHidden(concealed).Style(s.Size(s.Fill), s.Align(s.Center), s.Padding(6, 0), s.Gap(3))
		room := column.Size()
		column.Children(func() {
			a.railItems(p, func() float32 { return room.Get().Height })
		})
	})
}

func (a *App) railItems(p theme.Palette, available func() float32) {
	navList := ui.ScrollView().Scrollbars(false).Style(s.Width(s.Fill), s.Height(0), s.MinHeight(0), s.Grow(1), s.Gap(3))
	room := navList.Size()
	visible := ui.NewMemoFunc(func() []tabs.BrowseSection {
		nav := a.cfg.Get().Navigation
		order := railOrder(nav)
		if len(nav.HiddenRailItems) == 0 {
			return order
		}
		return slices.DeleteFunc(slices.Clone(order), func(sec tabs.BrowseSection) bool { return !railVisible(nav, sec) })
	}, slices.Equal[[]tabs.BrowseSection])
	// Keep the account, appearance and settings reachable at every zoom level.
	height := func() float32 {
		n := len(visible.Get())
		if dev.Enabled() {
			n++
		}
		// Three fixed actions share the same spacing and target height.
		return min(38, max(26, (available()-12+3)/float32(n+3)-3))
	}
	item := func(sec tabs.BrowseSection) {
		active := func() bool { return a.tabs.ActiveID.Get() == tabs.BrowseTabID && a.tabs.BrowseSec.Get() == sec }
		info := sections[sec]
		row := ui.Row().Style(theme.ReorderMotion(), s.Width(s.Fill), s.Justify(s.Center))
		if sec != tabs.SectionSettings {
			ui.Effect(func() {
				if active() && room.Get().Height > 0 {
					row.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
				}
			})
		}
		row.Children(func() {
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(func() float32 { return (height() - 18) / 2 }), s.Size(3, 18),
				s.Radius(theme.RadiusXS),
				s.Background(p.Accent),
				s.Opacity(0),
				s.When(active,
					s.Opacity(1)),
				ui.Animate(ui.Untrack(theme.TransitionTab)))
			ui.Box().Style(s.Width(38), s.Height(height)).Children(func() {
				w.IconButton(info.icon, info.title, func() {
					if active() && sec != tabs.SectionSettings && sec != tabs.SectionDevPreview {
						if a.cfg.Peek().Navigation.RefreshOnRailReselect && a.bili != nil {
							a.refreshBrowse(sec)
						} else if scroll := a.scroll[sec]; scroll != nil {
							a.scrollTop(scroll)
						}
						return
					}
					a.jump(sec)
				}, s.Width(38), s.Height(height), s.Radius(theme.RadiusMD), s.TextColor(p.TextSecondary), s.Hover(s.Background(p.TabHoverBg)), s.When(active, s.Background(p.AccentSoft), s.TextColor(p.AccentText)))
				if sec == tabs.SectionSettings {
					a.updateDot(p, 4, 4)
				}
				if railBadges[sec] != nil {
					w.CountBadge(p, func() int { return a.badgeCount(sec) })
				}
			})
		})
	}
	navList.Children(func() {
		ui.For(visible.Get, func(sec tabs.BrowseSection) tabs.BrowseSection { return sec }, item)
		if dev.Enabled() {
			item(tabs.SectionDevPreview)
		}
	})
	ui.DynamicOn(a.auth.Get, func(auth AuthSnapshot) {
		info := auth.Account
		if auth.IsBooting() {
			ui.Box().Style(s.Width(26), s.Height(height), s.Radius(theme.RadiusPill), s.Background(p.TabHoverBg))
			return
		}
		if !auth.IsSignedIn() {
			tip := "登录哔哩哔哩账号"
			if auth.Reason != "" {
				tip = auth.Reason
			}
			w.IconButton(w.User, tip, func() { a.loginOpen.Set(true) }, s.Width(38), s.Height(height), s.Radius(theme.RadiusMD), s.TextColor(p.TextSecondary), s.Hover(s.Background(p.TabHoverBg)))
			return
		}
		tip := info.displayName()
		ui.ButtonBase().Label(tip).Tooltip(tip).OnClick(func() { a.loginOpen.Set(true) }).Style(
			s.Width(38), s.Height(height), s.Radius(theme.RadiusMD), s.Cursor(s.CursorPointer),
			s.Hover(s.Background(p.TabHoverBg)), s.Focused(s.Background(p.AccentSoft)),
			ui.Animate(ui.Untrack(theme.TransitionHover)),
		).Children(func() {
			w.Avatar(p, info.AvatarURL, info.Name, 26, s.BorderWidth(1), s.BorderColor(p.HairlineStrong))
		})
	})
	ui.DynamicOn(func() string { return a.cfg.Get().Appearance.Theme }, func(mode string) {
		icon, tip, next := w.Monitor, "当前跟随系统，点击切换为浅色", "light"
		switch mode {
		case "light":
			icon, tip, next = w.Sun, "当前为浅色，点击切换为深色", "dark"
		case "dark":
			icon, tip, next = w.Moon, "当前为深色，点击改为跟随系统", "system"
		}
		change := func() { a.change(func(c *store.Config) { c.Appearance.Theme = next }) }
		w.IconButton(icon, tip, change, s.Width(38), s.Height(height), s.Radius(theme.RadiusMD), s.TextColor(p.TextSecondary), s.Hover(s.Background(p.TabHoverBg)))
	})
	item(tabs.SectionSettings)
}

func (a *App) updateDot(p theme.Palette, top, right float32) {
	ui.Show(a.hasAvailableUpdate, func() {
		ui.Box().HitTest(func(float32, float32, ui.Rect) bool { return false }).Style(theme.HintMotion(), s.Position(s.Absolute), s.Top(top), s.Right(right), s.Size(7), s.Radius(theme.RadiusPill), s.Background(p.Accent))
	})
}

func (a *App) badgeCount(sec tabs.BrowseSection) int {
	nav := a.cfg.Get().Navigation
	signed := a.auth.Get().IsSignedIn()
	switch sec {
	case tabs.SectionMessages:
		if nav.ShowMessageBadge && signed {
			n := 0
			for i, v := range a.inbox.unread.Get() {
				if !nav.OmitMessages[i] {
					n += v
				}
			}
			return n
		}
	case tabs.SectionDynamic:
		if nav.ShowDynamicBadge && signed {
			return a.dynamicUnread.Get()
		}
	case tabs.SectionWatchLater:
		if nav.ShowWatchLaterBadge && signed {
			return max(0, a.watchLaterCount.Get())
		}
	case tabs.SectionFavorites:
		if nav.ShowFavoritesBadge && signed {
			return max(0, a.favoritesCount.Get())
		}
	}
	return 0
}
