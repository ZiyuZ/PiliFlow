package ui

import (
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// MyGo owns placement, keyboard navigation, dismissal and submenu aim.
// Styling the panel itself lets the material sample the backdrop just once.
type Menu struct {
	parts *ui.MenuParts
	left  func() bool
}

type popupState struct {
	window *ui.Context
	open   *ui.Signal[bool]
}

var activePopup = ui.NewSignal(popupState{})

func MenuOpen(ctx *ui.Context) bool {
	p := activePopup.Get()
	return p.window == ctx && p.open.Get()
}

func trackPopup(open *ui.Signal[bool]) {
	p := popupState{ui.Current(), open}
	ui.Watch(open.Get, func(show, _ bool) {
		if !show {
			return
		}
		activePopup.Set(p)
		ui.OnCleanup(func() {
			if activePopup.Peek() == p {
				activePopup.Set(popupState{})
			}
		})
	})
}

func ContextMenu(target ui.Element, build func(*Menu)) ui.Element {
	open := ui.NewSignal(false)
	ctx := ui.Current()
	var pressY float32
	var anchor *ui.Signal[float32]
	target.OnMenuPress(func(at ui.Point) {
		if open.Peek() && anchor != nil {
			anchor.Set(at.Y)
			return
		}
		pressY = at.Y
		// A nested target can take this press. Don't reuse it for Shift+F10.
		ctx.Post(func() { pressY = 0 })
	})
	parts := ui.ContextMenuBase(target, open)
	const edge = 4
	parts.Popup(func(panel ui.Element) {
		trackPopup(open)
		menuPanel(panel)
		y := ui.NewSignal(pressY)
		anchor = y
		size, window := panel.Size(), ctx.Size()
		// MyGo pins the menu to the bottom edge when it can't fit below.
		// Prefer the roomier side in that case, even if neither side fits.
		panel.Style(ui.LivePose(func() s.Transform {
			h, bottom := size.Get().Height, window.Get().Height-edge
			at := min(y.Get(), bottom)
			above, below := at-edge, bottom-at
			if h > below && above > below {
				top := max(edge, at-h)
				return s.Transform{Y: top - max(edge, bottom-h)}
			}
			return s.Transform{}
		}), ui.LiveOpacity(func() float32 {
			if size.Get().Height == 0 {
				return 0
			}
			return 1
		}))
		build(&Menu{parts: parts})
	}, ui.Placement{Side: ui.SideRight, Offset: 2, EdgeMargin: edge})
	return target
}

func MenuButton(target ui.Element, build func(*Menu), panelStyle ...s.Attr) ui.Element {
	return PlacedMenuButton(target, ui.Placement{Offset: 4}, build, panelStyle...)
}
func PlacedMenuButton(target ui.Element, place ui.Placement, build func(*Menu), panelStyle ...s.Attr) ui.Element {
	open := ui.NewSignal(false)
	attachMenu(target.MenuBase(open), open, build, panelStyle, place)
	return target
}

func attachMenu(parts *ui.MenuParts, open *ui.Signal[bool], build func(*Menu), panelStyle []s.Attr, place ...ui.Placement) {
	parts.Popup(func(panel ui.Element) {
		m := &Menu{parts: parts}
		if open != nil {
			trackPopup(open)
		} else {
			// Continue away from the parent when MyGo flipped this submenu.
			// Only its triggers change direction; ordinary items still read LTR.
			panel.Direction(ui.LeftToRight)
			size := panel.Size()
			m.left = ui.NewMemo(func() bool {
				return size.Get().Width > 0 && panel.LayoutBounds().X < parts.Trigger.LayoutBounds().X
			}).Get
		}
		menuPanel(panel)
		panel.Style(panelStyle...)
		build(m)
	}, place...)
}

func menuPanel(panel ui.Element) {
	const radius = 12
	t := ui.Untrack(ui.Current().Theme)
	panel.Style(theme.PopupMotion(), s.MinWidth(160), s.MaxWidth(288), s.Overflow(s.Scroll),
		s.Padding(5), s.Radius(radius), s.Background(t.Surface), s.TextColor(t.Text),
		s.BorderWidth(1), s.BorderColor(t.Border), s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, .20)}),
		s.When(theme.Liquid, s.TextColor(theme.Dark.Text), s.BorderColor(theme.Dark.Hairline)))
	panel.MaterialFunc(func() ui.Material { return theme.PanelMaterial(t.Dark) })
}

// MenuPreview uses the same backing and typography without live menu commands.
func MenuPreview() {
	panel := ui.Column().Label("菜单预览")
	menuPanel(panel)
	panel.Style(s.AlignSelf(s.Start)).Children(func() {
		menuRow(ui.Row(), "播放倍速", submenuArrow(nil)).IgnoreInput(true)
		menuRow(ui.Row(), "播放选项", submenuArrow(nil)).IgnoreInput(true)
	})
}

func menuRow(el ui.Element, label string, trailing func()) ui.Element {
	return menuRowIcon(el, label, nil, trailing)
}

func (m *Menu) IconItem(icon *ui.SVG, label, hint string) ui.Element {
	return menuRowIcon(m.parts.Item(), label, icon, func() {
		if hint != "" {
			menuHint(hint)
		}
	}).Style(s.MinHeight(25), s.FontSize(13), s.Padding(2, 4), s.Gap(5))
}

func (m *Menu) IconAction(icon *ui.SVG, label string) ui.Element {
	return m.parts.Item().Label(label).Tooltip(label).Style(s.Size(32, 26), s.Cursor(s.CursorPointer), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Focused(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfacePressed))).Children(func() { ui.Icon(icon).Style(s.Size(16)) })
}

func menuRowIcon(el ui.Element, label string, icon *ui.SVG, trailing func()) ui.Element {
	return el.Label(label).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12),
		s.MinHeight(30), s.Padding(5, 10), s.Radius(7), s.Cursor(s.CursorPointer),
		s.Focused(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfacePressed)),
		s.When(theme.Liquid, s.Focused(s.Background(theme.Dark.Text.Alpha(.10))), s.Pressed(s.Background(theme.Dark.Text.Alpha(.17)))),
		s.Disabled(s.Cursor(s.CursorDefault))).Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.Size(15), s.NoShrink(true))
		}
		ui.Text(label).Style(s.Grow(1), s.SingleLine(true), s.MinWidth(0))
		if trailing != nil {
			trailing()
		}
	})
}

func menuHint[V ui.StringValue](hint V) {
	ui.Text(hint).Style(theme.Caption, theme.Tabular, s.NoShrink(true), s.TextColor(s.Palette.TextMuted), s.When(theme.Liquid, s.TextColor(theme.Dark.TextSecondary)))
}

func (m *Menu) Item(label string, hint ...string) ui.Element {
	return menuRow(m.parts.Item(), label, func() {
		if len(hint) > 0 && hint[0] != "" {
			menuHint(hint[0])
		}
	})
}

func (m *Menu) Danger(label string, hint ...string) ui.Element {
	return m.Item(label, hint...).Style(s.TextColor(s.Palette.Danger), s.When(theme.Liquid, s.TextColor(theme.Dark.Danger)))
}

func checkMark(selected bool) func() {
	return func() {
		ui.Icon(Check).Style(s.Size(15), s.NoShrink(true), s.TextColor(s.Palette.Accent), s.When(!selected, s.Opacity(0)))
	}
}

func (m *Menu) Radio(label string, selected bool) ui.Element {
	return menuRow(m.parts.RadioItem(ui.NewSignal(selected), true), label, checkMark(selected))
}

func (m *Menu) Checked(label string, checked bool) ui.Element {
	return menuRow(m.parts.CheckItem(ui.NewSignal(checked)), label, checkMark(checked))
}

func (m *Menu) Separator() {
	m.parts.Separator().Style(s.Height(1), s.NoShrink(true), s.Margin(4, 8), s.Background(s.Palette.Border), s.When(theme.Liquid, s.Background(theme.Dark.HairlineStrong)))
}

func submenuArrow(left func() bool) func() {
	return func() {
		ui.Icon(func() *ui.SVG {
			if left != nil && left() {
				return ChevronLeft
			}
			return ChevronRight
		}).Style(s.Size(14), s.NoShrink(true))
	}
}

func (m *Menu) Submenu(label string, build func(*Menu), hint ...func() string) {
	sub := m.parts.Submenu()
	if m.left != nil {
		ui.Watch(m.left, func(left, _ bool) {
			if left {
				sub.Trigger.Direction(ui.RightToLeft)
			} else {
				sub.Trigger.Direction(ui.LeftToRight)
			}
		})
	}
	arrow := submenuArrow(m.left)
	menuRow(sub.Trigger, label, func() {
		if len(hint) > 0 {
			ui.Show(func() bool { return hint[0]() != "" }, func() { menuHint(hint[0]) })
		}
		arrow()
	})
	attachMenu(sub, nil, build, nil)
}

// Select keeps the framework's selection, focus and change events.
func Select(selected *ui.Signal[string], options []string) ui.Element {
	open := ui.NewSignal(false)
	sel := ui.SelectBaseOpen(selected, open)
	sel.Trigger.Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Padding(6, 10),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(theme.RadiusSM),
		s.Cursor(s.CursorPointer), theme.TapMotion(), s.Hover(s.Background(s.Palette.SurfaceHover))).Children(func() {
		ui.Text(selected).Style(s.MinWidth(0), s.Grow(1), s.SingleLine(true))
		ui.Icon(ChevronDown).Style(s.Size(14), s.NoShrink(true))
	})
	sel.Popup(func(panel ui.Element) {
		trackPopup(open)
		menuPanel(panel)
		panel.Style(s.MinWidth(max(140, sel.Trigger.Bounds().W)))
		for _, option := range options {
			menuRow(sel.Item(option), option, checkMark(selected.Peek() == option))
		}
	})
	return sel.Trigger
}
