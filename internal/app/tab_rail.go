package app

import (
	"strconv"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) verticalTabs() bool { return a.cfg.Get().Appearance.TabLayout == "vertical" }

// Only the pinned width reserves space. A hover preview overlays the current
// page, so the grid and the video do not reflow as the pointer passes by.
type tabRailLayout struct {
	open           *ui.Signal[bool]
	width          func() float32
	folded, narrow func() bool
	drag           *ui.Signal[float32]
}

func (a *App) newTabRail() tabRailLayout {
	const minPageWidth = 620
	window := ui.Current().Size()
	drag := ui.NewSignal(float32(0))
	narrow := ui.NewMemo(func() bool { return window.Get().Width < 960 }).Get
	return tabRailLayout{
		drag: drag, narrow: narrow, open: ui.NewSignal(false),
		folded: func() bool { return narrow() || a.cfg.Get().Appearance.TabRailCollapsed },
		width: func() float32 {
			width := drag.Get()
			if width == 0 {
				width = float32(a.cfg.Get().Appearance.TabRailWidth)
			}
			if narrow() {
				return min(width, window.Get().Width*0.55)
			}
			return min(width, max(store.MinTabRailWidth, window.Get().Width-minPageWidth))
		},
	}
}

func (a *App) tabRail(p theme.Palette, rail tabRailLayout, hidden, hideTop func() bool) {
	ctx := ui.Current()
	preview := ui.NewSignal(false)
	// Folding the panel under the pointer must not immediately reopen it.
	ui.Watch(a.edge.Get, func(over, _ bool) {
		preview.Set(false)
		if rail.narrow() {
			if !over {
				rail.open.Set(false)
			} else if !rail.open.Peek() {
				ui.OnCleanup(ctx.After(200*time.Millisecond, func() {
					if rail.narrow() && a.edge.Peek() {
						rail.open.Set(true)
					}
				}))
			}
			return
		}
		if over && rail.folded() && !hidden() {
			ui.OnCleanup(ctx.After(200*time.Millisecond, func() { preview.Set(true) }))
		}
	})
	compact := func() bool { return rail.folded() && !hidden() && !preview.Get() }
	ui.Watch(rail.narrow, func(_, _ bool) { rail.open.Set(false); a.edge.Set(false) })
	ui.Watch(a.tabs.ActiveID.Get, func(_, _ tabs.TabID) { rail.open.Set(false) })
	concealed := func() bool {
		if rail.narrow() {
			return !rail.open.Get()
		}
		return hidden() && !a.edge.Get()
	}
	ui.Show(func() bool { return rail.narrow() && rail.open.Get() && !a.edge.Get() }, func() {
		ui.ButtonBase().Label("收起标签列表").OnClick(func() { rail.open.Set(false) }).Style(s.Position(s.Absolute), s.Insets(0), s.ZIndex(1))
	})
	width := func() float32 {
		if compact() {
			return theme.RailWidth
		}
		return rail.width()
	}
	transition := ui.Untrack(theme.TransitionOverlay)
	transition.Width = !theme.ReduceMotion.Peek()
	transition.Pose = transition.Width
	ui.Column().OnHover(a.edge.Set).Style(s.ZIndex(1), s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0),
		s.Width(width), s.Overflow(s.Clip), s.Background(p.RailBg), s.TextColor(p.Text),
		s.BorderWidth(0, 1, 0, 0), s.BorderColor(p.Hairline),
		s.When(func() bool { return !hideTop() }, s.Top(theme.TitleBarHeight)),
		s.When(func() bool { return hidden() || rail.folded() && preview.Get() }, theme.OverlayShadow),
		s.X(func() float32 {
			if concealed() {
				return 7 - width()
			}
			return 0
		}), s.When(concealed, s.Opacity(0)),
		ui.Animate(transition)).MaterialFunc(theme.FloatingChrome(p.Dark, hidden)).Children(func() {
		w.ContextMenu(ui.Column(), a.tabBarMenu).IgnoreInput(concealed).AccessHidden(concealed).Style(s.Size(s.Fill), s.Padding(6, 4), s.Gap(tabGap)).Children(func() {
			a.tabRailHeader(p, rail, compact)
			pill := s.Of(s.Align(s.Center), s.Justify(s.Start), s.Gap(7), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.TabHoverBg)), s.Focused(s.Background(p.AccentSoft)))
			a.tabStrip(p, hidden, nil, compact, pill, s.Of(s.Background(p.TabActiveBg), theme.CardShadow))
			ui.Show(func() bool { return !rail.folded() && !hidden() }, func() { a.tabRailGrip(p, rail) })
		})
	})
}

func (a *App) tabRailHeader(p theme.Palette, rail tabRailLayout, compact func() bool) {
	collapsed := func() bool { return a.cfg.Get().Appearance.TabRailCollapsed }
	ui.Row().Style(s.Width(s.Fill), s.Height(34), s.Align(s.Center), s.Padding(0, 6), s.Gap(4)).Children(func() {
		ui.DynamicOn(rail.narrow, func(narrow bool) {
			if narrow {
				w.IconButton(w.PanelLeft, "收起标签列表", func() { rail.open.Set(false) }, s.TextColor(p.TextSecondary))
				return
			}
			ui.DynamicOn(collapsed, func(folded bool) {
				label := "折叠标签栏"
				if folded {
					label = "固定展开标签栏"
				}
				w.IconButton(w.PanelLeft, label, func() { a.change(func(c *store.Config) { c.Appearance.TabRailCollapsed = !folded }) }, s.TextColor(p.TextSecondary))
			})
		})
		ui.Show(func() bool { return !compact() }, func() {
			ui.DynamicOn(func() bool { return a.tabs.ActiveID.Get() == tabs.BrowseTabID }, func(browsing bool) {
				if browsing {
					ui.Text("标签页").Style(theme.Body, s.FontWeight(600), s.TextColor(p.Text))
				} else {
					a.browseTab(p, s.Background(p.AccentSoft))
				}
			})
			ui.Spacer()
			ui.Text(func() string { return "共 " + strconv.Itoa(len(a.tabs.Tabs.Get())-1) + " 个" }).Style(theme.Micro, theme.Tabular, s.PaddingRight(6), s.TextColor(p.TextMuted))
		})
	})
	ui.ButtonBase().Label("新标签页（Ctrl+T）").OnClick(a.newTab).Style(theme.HoverMotion(), s.Width(s.Fill), s.Height(34), s.Align(s.Center), s.Justify(s.Start), s.Padding(0, 14), s.Gap(9), s.TextColor(p.TextSecondary), s.Cursor(s.CursorPointer), s.Radius(theme.RadiusSM), s.Hover(s.Background(p.TabHoverBg)), s.Focused(s.Background(p.AccentSoft))).Children(func() {
		ui.Icon(w.Plus).Style(s.Size(18))
		ui.Show(func() bool { return !compact() }, func() {
			ui.Text("新建标签页").Style(s.FontSize(13))
			ui.Spacer()
			ui.Text("Ctrl+T").Style(theme.Micro, theme.Tabular, s.TextColor(p.TextMuted))
		})
	})
}

func (a *App) tabRailGrip(p theme.Palette, rail tabRailLayout) {
	var offset float32
	ui.OnCleanup(func() { rail.drag.Set(0) })
	ui.Box().Label("拖动调整标签栏宽度").Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Right(0), s.Width(5), s.Cursor(s.CursorResizeEW), s.Hover(s.Background(p.Accent.Alpha(.4))), s.Pressed(s.Background(p.Accent))).OnPointer(func(e ui.PointerEvent) {
		if e.Button != 0 && e.Kind != ui.PointerCancel {
			return
		}
		switch e.Kind {
		case ui.PointerPress:
			width := ui.Untrack(rail.width)
			offset = e.Window.X - width
			rail.drag.Set(width)
		case ui.PointerMove:
			if rail.drag.Peek() > 0 {
				rail.drag.Set(max(store.MinTabRailWidth, min(store.MaxTabRailWidth, e.Window.X-offset)))
			}
		case ui.PointerRelease:
			if rail.drag.Peek() > 0 {
				width := int(ui.Untrack(rail.width) + .5)
				a.change(func(c *store.Config) { c.Appearance.TabRailWidth = width })
			}
			rail.drag.Set(0)
		case ui.PointerCancel:
			rail.drag.Set(0)
		}
	})
}

func (a *App) tabThumbnail(p theme.Palette, id tabs.TabID, kind tabs.TabKind, cover string, compact func() bool) {
	const thumbWidth = 39
	thumb := ui.Box().Style(s.Width(thumbWidth), s.Height(26), s.NoShrink(true), s.Radius(theme.RadiusXS), s.Overflow(s.Clip), s.Background(p.SurfaceHover), s.Align(s.Center), s.Justify(s.Center))
	near := thumb.InView(ui.InViewOptions{Margin: s.Pad(100, 0)})
	thumb.Children(func() {
		ui.Show(near.Get, func() {
			switch {
			case kind == tabs.KindUser && cover != "":
				w.Avatar(p, cover, "", 26)
			case cover != "":
				w.RemoteImage(cover, 320)
			default:
				icon := w.Play
				if kind == tabs.KindUser {
					icon = w.User
				} else if kind == tabs.KindNewTab {
					icon = w.Search
				}
				ui.Icon(icon).Style(s.Size(16), s.TextColor(p.TextSecondary))
			}
		})
		if kind != tabs.KindVideo {
			return
		}
		ui.Show(func() bool { return compact() && a.tabs.PlayingID.Get() == id }, func() {
			ui.Box().Style(s.Position(s.Absolute), s.Insets(0), s.Background(p.BadgeBg), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.DynamicOn(a.ctrl.Muted.Get, func(muted bool) {
					icon := w.Volume2
					if muted {
						icon = w.VolumeX
					}
					ui.Icon(icon).Style(s.Size(15), s.TextColor(p.OverlayText))
				})
			})
		})
	})
}
