package ui

import (
	"fmt"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var center = s.Of(s.Align(s.Center), s.Justify(s.Center))
var click = s.Of(s.Cursor(s.CursorPointer), s.Radius(theme.RadiusSM))

func IconButton[V ui.SVGValue](icon V, label string, fn func(), attrs ...s.Attr) ui.Element {
	el := ui.ButtonBase().Label(label).Tooltip(label).OnClick(fn).Group().Style(center, click, s.Size(34),
		s.TextColor(s.Palette.Text),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		ui.Animate(ui.Untrack(theme.TransitionHover))).Style(attrs...)
	el.Children(func() {
		ui.Icon(icon).Style(s.Size(18), s.GroupPressed(s.Scale(.90)), ui.Animate(ui.Untrack(theme.TransitionPress)))
	})
	return el
}

func SegmentedControl(p theme.Palette, labels []string, selected func() int, choose func(int), width float32) *ui.ChoiceElement {
	sig := ui.NewSignal(ui.Untrack(selected))
	ui.Watch(selected, func(v, _ int) {
		if sig.Peek() != v {
			sig.Set(v)
		}
	})
	seg := SegmentedAuto(p, sig, labels)
	seg.FillEqually().Style(s.Width(s.Length(width)))
	seg.OnChange(func() { choose(sig.Peek()) })
	return seg
}

func SegmentedAuto(p theme.Palette, sig *ui.Signal[int], labels []string) *ui.ChoiceElement {
	seg := ui.Segmented(sig, labels...)
	seg.Style(
		s.Padding(3),
		s.Gap(2),
		s.Radius(theme.RadiusSM),
		s.Background(p.Hairline),
		s.BorderWidth(0),
	)
	for i := range labels {
		seg.Choice(i).Style(
			theme.Caption,
			s.FontWeight(500),
			s.Padding(5, 8),
			s.Radius(theme.RadiusXS),
			s.Cursor(s.CursorPointer),
			s.TextColor(p.TextMuted),
			s.Hover(s.Background(p.TabHoverBg), s.TextColor(p.Text)),
			s.Checked(
				s.Background(p.TabActiveBg),
				s.TextColor(p.Text),
				s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: s.RGBA(0, 0, 0, .10)}),
			),
			ui.Animate(ui.Untrack(theme.TransitionHover)),
		)
	}
	return seg
}

func SettingsRow(title, desc string, control func()) {
	ui.Row().Style(s.Height(48), s.Padding(0, 16), s.Gap(12)).Children(func() {
		ui.Text(title).Tooltip(desc).Style(theme.Body, s.FontWeight(500))
		ui.Spacer()
		control()
	})
}

type Card struct {
	OnAuthor                                      func()
	CoverURL                                      string
	Title, Author, Views, Date, Duration, Caption string
	Art                                           int
}

func VideoCard(p theme.Palette, c Card, open func(background bool)) ui.Element {
	return ui.Column().Group().Label(c.Title).OnClick(func() { open(false) }).OnPointer(func(e ui.PointerEvent) {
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
			meta := c.Author
			if c.Views != "" {
				meta = fmt.Sprintf("%s  ·  %s播放", c.Author, c.Views)
			}
			if c.Date != "" {
				meta += "  ·  " + c.Date
			}
			if c.OnAuthor != nil && c.Author != "" {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
					ui.ButtonBase().Label(c.Author).OnClick(c.OnAuthor).Style(s.MaxWidth(s.Percent(55)), s.Cursor(s.CursorPointer), s.TextColor(p.TextMuted), s.Hover(s.TextColor(p.AccentText))).Children(func() { ui.Text(c.Author).Style(theme.Caption, s.MaxLines(1)) })
					ui.Text(meta[len(c.Author):]).Style(theme.Caption, s.TextColor(p.TextMuted), s.MaxLines(1))
				})
				return
			}
			ui.Text(meta).Style(theme.Caption, s.TextColor(p.TextMuted), s.MaxLines(1))
		})
	})
}
