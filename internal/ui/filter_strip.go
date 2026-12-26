package ui

import (
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// FilterStrip displays a horizontally scrollable set of single-choice filters.
func FilterStrip(strip *ui.ScrollState, name string, content func()) ui.Element {
	row := ui.Row().Style(s.MinWidth(0), s.Align(s.Center), s.Gap(6))
	outer := row.Size()
	row.Children(func() {
		list := HorizontalStrip(strip).Style(s.Width(0), s.Grow(1), s.Gap(6), s.Align(s.Center))
		viewport := list.Size()
		list.Children(content)
		ui.Show(func() bool {
			// Test against the full row so the arrows don't keep themselves visible.
			width := outer.Get().Width
			return width > 0 && strip.MaxX()+viewport.Get().Width > width+.5
		}, func() {
			move := func(direction float32) {
				moveStrip(strip, direction*min(180, viewport.Get().Width), 0, false)
			}
			ui.Row().Style(s.NoShrink(true)).Children(func() {
				IconButton(ChevronLeft, "向左查看"+name, func() { move(-1) }, s.Size(26), s.When(func() bool { return strip.X() <= 0 }, s.Opacity(.35)))
				IconButton(ChevronRight, "向右查看"+name, func() { move(1) }, s.Size(26), s.When(func() bool { return strip.X() >= strip.MaxX() }, s.Opacity(.35)))
			})
		})
	})
	return row
}

func FilterOption(p theme.Palette, label string, selected func() bool, choose func(), trailing ...func()) ui.Element {
	return ui.ButtonBase().Label(label).OnClick(choose).Style(
		s.NoShrink(true), s.Padding(6, 10), s.Align(s.Center), s.Gap(5), s.Cursor(s.CursorPointer),
		s.Radius(theme.RadiusSM), s.TextColor(p.TextSecondary), s.Hover(s.Background(p.TabHoverBg)),
		s.When(selected, s.Background(p.AccentSoft), s.TextColor(p.AccentText)),
		ui.Animate(ui.Untrack(theme.TransitionHover)),
	).Children(func() {
		ui.Text(label).Style(s.FontSize(13), s.FontWeight(500), s.MaxLines(1))
		for _, render := range trailing {
			render()
		}
	})
}
