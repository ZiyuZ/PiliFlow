package ui

import (
	"fmt"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var center = s.Of(s.Align(s.Center), s.Justify(s.Center))
var click = s.Of(s.Cursor(s.CursorPointer), s.Radius(theme.RadiusSM))

func IconButton(icon *ui.SVG, label string, fn func(), attrs ...s.Attr) ui.Element {
	el := ui.Box().Label(label).Tooltip(label).OnClick(fn).Group().Style(center, click, s.Size(34),
		s.TextColor(s.Palette.Text),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		ui.Animate(ui.Untrack(theme.TransitionHover))).Style(attrs...)
	el.Children(func() {
		ui.Icon(icon).Style(s.Size(18), s.GroupPressed(s.Scale(.90)), ui.Animate(ui.Untrack(theme.TransitionPress)))
	})
	return el
}

func SegmentedControl(p theme.Palette, labels []string, selected func() int, choose func(int), width float32) {
	step := (width - 6) / float32(len(labels))
	ui.Row().Style(s.Width(s.Length(width)), s.Height(30), s.Padding(3), s.Radius(theme.RadiusSM), s.BorderWidth(1), s.BorderColor(p.Hairline), s.Background(p.Hairline)).Children(func() {
		ui.Box().Style(s.Position(s.Absolute), s.Left(3), s.Top(3),
			s.Width(s.Length(step)), s.Height(24),
			s.Radius(theme.RadiusXS),
			s.Background(p.TabActiveBg), s.X(func() float32 { return step * float32(selected()) }),
			ui.Animate(ui.Untrack(theme.TransitionTab)))
		for i, label := range labels {
			ui.Box().Label(label).OnClick(func() { choose(i) }).Style(center, click,
				s.Width(s.Length(step)), s.Height(24),
				s.Radius(theme.RadiusXS),
				s.Hover(s.Background(p.TabHoverBg))).Children(func() {
				ui.Text(label).Style(theme.Caption, s.FontWeight(500),
					s.TextColor(p.TextMuted),
					s.When(func() bool { return selected() == i },
						s.TextColor(p.Text)),
					ui.Animate(ui.Untrack(theme.TransitionHover)))
			})
		}
	})
}

func SettingsRow(title, desc string, control func()) {
	ui.Row().Style(s.Height(48), s.Padding(0, 16), s.Gap(12)).Children(func() {
		ui.Text(title).Tooltip(desc).Style(theme.Body, s.FontWeight(500))
		ui.Spacer()
		control()
	})
}

type Card struct {
	Title, Author, Views, Date, Duration, Caption string
	Art                                           int
}

func VideoCard(p theme.Palette, c Card, open func(background bool)) {
	ui.Column().Group().Label(c.Title).OnClick(func() { open(false) }).OnPointer(func(e ui.PointerEvent) {
		if e.Kind == ui.PointerRelease && e.Button == 2 {
			open(true)
		}
	}).Style(click,
		s.Width(s.Fill),
		s.Radius(theme.RadiusMD),
		s.Gap(7),
		s.Hover(s.Y(-2), theme.CardShadow,
			s.Background(p.Surface)),
		ui.Animate(ui.Untrack(theme.TransitionCard))).Children(func() {
		Cover(c)
		ui.Column().Style(s.Gap(4), s.Padding(0, 3, 6)).Children(func() {
			ui.Text(c.Title).Style(theme.CardTitle, s.TextColor(p.Text))
			meta := c.Author + "  ·  " + c.Date
			if c.Views != "" {
				meta = fmt.Sprintf("%s  ·  %s播放  ·  %s", c.Author, c.Views, c.Date)
			}
			ui.Text(meta).Style(theme.Caption, s.TextColor(p.TextMuted), s.MaxLines(1))
		})
	})
}
