package ui

import (
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type FilterButton func(label string, selected func() bool, choose func(), trailing ...func()) ui.Element

// FilterStrip builds the options together so the highlight can use their
// measured widths, including badges. Rebuild the strip when the list changes.
func FilterStrip(p theme.Palette, strip *ui.ScrollState, name string, content func(FilterButton)) ui.Element {
	row := ui.Row().Style(s.MinWidth(0), s.Align(s.Center), s.Gap(6))
	outer := row.Size()
	row.Children(func() {
		list := HorizontalStrip(strip).Style(s.Width(0), s.Grow(1), s.Gap(6), s.Align(s.Center))
		viewport := list.Size()
		list.Children(func() {
			track := ui.Row().Style(s.NoShrink(true), s.Gap(6), s.Align(s.Center))
			static := theme.ReduceMotion.Peek()
			var buttons []ui.Element
			var states []func() bool
			track.Children(func() {
				content(func(label string, selected func() bool, choose func(), trailing ...func()) ui.Element {
					button := filterOption(p, label, selected, choose, !static, trailing...)
					ui.Effect(func() {
						if selected() && viewport.Get().Width > 0 {
							button.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
						}
					})
					if !static {
						buttons = append(buttons, button)
						states = append(states, selected)
					}
					return button
				})
			})
			if len(buttons) == 0 {
				return
			}
			current := ui.NewMemo(func() int {
				for i, selected := range states {
					if selected() {
						return i
					}
				}
				return -1
			})
			slideIndicator(track, current.Get, len(buttons), func(i int) ui.Element { return buttons[i] }, p.AccentSoft, theme.RadiusSM, false)
		})
		ui.Show(func() bool {
			// Test against the full row so the arrows don't keep themselves visible.
			width := outer.Get().Width
			return width > 0 && strip.MaxX()+viewport.Get().Width > width+.5
		}, func() {
			move := func(direction float32) {
				moveStrip(strip, direction*min(180, viewport.Get().Width), 0, false)
			}
			ui.Row().Style(s.NoShrink(true)).Children(func() {
				NavButton(p, ChevronLeft, "向左查看"+name, func() bool { return strip.X() > .5 }, func() { move(-1) })
				NavButton(p, ChevronRight, "向右查看"+name, func() bool { return strip.X() < strip.MaxX()-.5 }, func() { move(1) })
			})
		})
	})
	return row
}

func FilterOption(p theme.Palette, label string, selected func() bool, choose func(), trailing ...func()) ui.Element {
	return filterOption(p, label, selected, choose, false, trailing...)
}

func filterOption(p theme.Palette, label string, selected func() bool, choose func(), sliding bool, trailing ...func()) ui.Element {
	hover := s.Hover(s.Background(p.TabHoverBg))
	fill := p.AccentSoft
	if sliding {
		// Only the track paints the pill, even while the new choice is hovered.
		hover = s.Hover(s.TextColor(p.AccentText))
		fill = s.Transparent
	}
	return ui.ButtonBase().Label(label).OnClick(choose).Style(
		s.NoShrink(true), s.Padding(6, 10), s.Align(s.Center), s.Gap(5), s.Cursor(s.CursorPointer),
		s.Radius(theme.RadiusSM), s.TextColor(p.TextSecondary), hover,
		s.When(selected, s.Background(fill), s.TextColor(p.AccentText)),
		theme.TapMotion(),
	).Children(func() {
		ui.Text(label).Style(s.FontSize(13), s.FontWeight(500), s.MaxLines(1))
		for _, render := range trailing {
			render()
		}
	})
}
