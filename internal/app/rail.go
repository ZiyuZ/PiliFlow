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
	visible := a.navigationPages()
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
		active := func() bool { return a.pageActive(sec) }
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
					a.selectPage(sec)
				}, s.Width(38), s.Height(height), s.Radius(theme.RadiusMD), s.TextColor(p.TextSecondary), s.Hover(s.Background(p.TabHoverBg)), s.When(active, s.Background(p.AccentSoft), s.TextColor(p.AccentText)))
				if sec == tabs.SectionSettings {
					a.updateDot(p, 4, 4)
				}
				a.pageBadge(p, sec)
			})
		})
	}
	navList.Children(func() {
		ui.For(visible.Get, func(sec tabs.BrowseSection) tabs.BrowseSection { return sec }, item)
		if dev.Enabled() {
			item(tabs.SectionDevPreview)
		}
	})
	a.accountActions(p, height)
	item(tabs.SectionSettings)
}

func (a *App) navigationPages() *ui.Memo[[]tabs.BrowseSection] {
	return ui.NewMemoFunc(func() []tabs.BrowseSection {
		nav := a.cfg.Get().Navigation
		order := railOrder(nav)
		if len(nav.HiddenRailItems) == 0 {
			return order
		}
		return slices.DeleteFunc(slices.Clone(order), func(sec tabs.BrowseSection) bool { return !railVisible(nav, sec) })
	}, slices.Equal[[]tabs.BrowseSection])
}

func (a *App) pageActive(sec tabs.BrowseSection) bool {
	return a.tabs.ActiveID.Get() == tabs.BrowseTabID && a.tabs.BrowseSec.Get() == sec
}

func (a *App) selectPage(sec tabs.BrowseSection) {
	if a.pageActive(sec) && sec != tabs.SectionSettings && sec != tabs.SectionDevPreview {
		if a.cfg.Peek().Navigation.RefreshOnRailReselect && a.bili != nil {
			a.refreshBrowse(sec)
		} else if scroll := a.scroll[sec]; scroll != nil {
			a.scrollTop(scroll)
		}
		return
	}
	a.jump(sec)
}

func (a *App) pageBadge(p theme.Palette, sec tabs.BrowseSection) {
	if railBadges[sec] != nil {
		w.CountBadge(p, func() int { return a.badgeCount(sec) })
	}
}

// Reserve a draggable lane between page navigation and window actions.
func (a *App) topNavigation(p theme.Palette) {
	pages := a.navigationPages()
	lane := ui.Row().Style(s.Width(0), s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Align(s.Center))
	room := lane.Size()
	lane.Children(func() {
		available := func() float32 { return max(0, room.Get().Width-dragSpace) }
		count := func() int {
			n := len(pages.Get())
			if dev.Enabled() {
				n++
			}
			return n
		}
		labels := ui.NewMemo(func() bool { return available() >= float32(count()*90+32) })
		slot := func() float32 {
			return min(40, max(30, available()/float32(count())))
		}
		items := w.HorizontalStrip(ui.NewScrollState()).Style(s.MaxWidth(available), s.Height(s.Fill), s.Align(s.Center))
		size := items.Size()
		item := func(sec tabs.BrowseSection) {
			info := sections[sec]
			active := func() bool { return a.pageActive(sec) }
			width := func() float32 {
				if !labels.Get() {
					return slot()
				}
				if sec == tabs.SectionWatchLater || sec == tabs.SectionDevPreview {
					return 104
				}
				return 84
			}
			row := ui.Box().Style(theme.ReorderMotion(), s.Width(width), s.Height(32), s.NoShrink(true), s.Padding(0, 2))
			ui.Effect(func() {
				if active() && size.Get().Width > 0 {
					row.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
				}
			})
			row.Children(func() {
				button := ui.ButtonBase().Label(info.title).Tooltip(func() string {
					if labels.Get() {
						return ""
					}
					return info.title
				}).OnClick(func() { a.selectPage(sec) }).Style(
					theme.HoverMotion(), s.Size(s.Fill), s.Gap(6), s.Align(s.Center), s.Justify(s.Center),
					s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.TextColor(p.TextSecondary),
					s.Hover(s.Background(p.TabHoverBg)), s.Focused(s.Background(p.TabHoverBg)),
					s.When(active, s.Background(p.AccentSoft), s.TextColor(p.AccentText)))
				button.Children(func() {
					ui.Icon(info.icon).Style(s.Size(17))
					ui.Show(labels.Get, func() { ui.Text(info.title).Style(theme.Body, s.FontWeight(500)) })
				})
				a.pageBadge(p, sec)
			})
		}
		items.Children(func() {
			ui.For(pages.Get, func(sec tabs.BrowseSection) tabs.BrowseSection { return sec }, item)
			if dev.Enabled() {
				item(tabs.SectionDevPreview)
			}
		})
		w.ContextMenu(ui.Spacer().DragWindow(), a.tabBarMenu).Style(s.MinWidth(dragSpace), s.Height(s.Fill))
	})
	height := func() float32 { return 34 }
	a.accountActions(p, height)
	ui.Box().Style(s.Size(34)).Children(func() {
		w.IconButton(w.Settings, "设置", func() { a.jump(tabs.SectionSettings) }, s.TextColor(p.TextSecondary),
			s.When(func() bool { return a.pageActive(tabs.SectionSettings) }, s.Background(p.AccentSoft), s.TextColor(p.AccentText)))
		a.updateDot(p, 3, 3)
	})
}

func (a *App) accountActions(p theme.Palette, height func() float32) {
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
