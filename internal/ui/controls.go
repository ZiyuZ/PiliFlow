package ui

import (
	"fmt"
	"math"
	"strconv"
	"strings"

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
	return SegmentedChoice(p, labels, sig, choose, width)
}

// SegmentedChoice binds directly to a selection, including one local to a results page.
func SegmentedChoice(p theme.Palette, labels []string, sig *ui.Signal[int], choose func(int), width float32) *ui.ChoiceElement {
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

type SliderInputOptions struct {
	Label          string
	Min, Max, Step float64
	Value          func() float64
	OnChange       func(float64)
	Unit           string
	Decimals       int
	ZeroLabel      string
	Width          float32
}

// SliderInput snaps dragging to Step, but accepts typed values to Decimals.
func SliderInput(p theme.Palette, opts SliderInputOptions) {
	if opts.Width <= 0 {
		opts.Width = 160
	}
	precision := math.Pow10(opts.Decimals)
	round := func(v float64) float64 { return math.Round(max(opts.Min, min(opts.Max, v))*precision) / precision }
	format := func(v float64) string { return strconv.FormatFloat(round(v), 'f', -1, 64) }
	value := ui.NewSignal(ui.Untrack(opts.Value))
	input := ui.NewSignal(format(value.Peek()))
	invalid := ui.NewSignal(false)
	syncValue := func(v float64) { value.Set(v); input.Set(format(v)) }
	ui.Watch(opts.Value, func(v, _ float64) { syncValue(v) })
	change := func(v float64) {
		v = round(v)
		syncValue(v)
		if v != round(ui.Untrack(opts.Value)) {
			opts.OnChange(v)
		}
	}
	commit := func() {
		v, err := strconv.ParseFloat(strings.TrimSpace(input.Peek()), 64)
		if err != nil || math.IsInf(v, 0) || math.IsNaN(v) {
			invalid.Set(true)
			syncValue(ui.Untrack(opts.Value))
			return
		}
		invalid.Set(v < opts.Min || v > opts.Max)
		// When zero disables the setting, the first step is its minimum enabled value.
		if opts.ZeroLabel != "" && opts.Min == 0 && v > 0 && v < opts.Step {
			v = math.Round(v/opts.Step) * opts.Step
		}
		change(v)
	}
	ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.StepSlider(value, opts.Min, opts.Max, opts.Step).Label(opts.Label).Style(s.Width(s.Length(opts.Width))).OnChange(func() { invalid.Set(false); change(value.Peek()) })
		field := ui.TextInput(input).OnSubmit(commit).Label(opts.Label+"数值").OnFocusLeave(commit).Style(theme.Body, theme.Tabular, s.Width(58), s.Height(30), s.Padding(0, 4), s.TextAlign(s.Center), s.Radius(theme.RadiusSM), s.BorderWidth(1), s.BorderColor(p.Hairline), s.TextColor(p.Text), s.Hover(s.BorderColor(p.TextMuted)), s.Focused(s.BorderColor(p.Accent)))
		hint := fmt.Sprintf("可输入 %s 至 %s%s", format(opts.Min), format(opts.Max), opts.Unit)
		if opts.ZeroLabel != "" {
			hint += "，0 表示" + opts.ZeroLabel
		}
		field.Tooltip(hint).Style(s.When(invalid.Get, s.BorderColor(p.Danger)))
		ui.Text(opts.Unit).Style(theme.Caption, s.TextColor(p.TextMuted), s.Width(20))
	})
}

func SettingsRow(title, desc string, control func()) {
	ui.Row().Style(s.MinHeight(48), s.Align(s.Center), s.Padding(0, 16), s.Gap(12)).Children(func() {
		ui.Column().Style(s.Width(0), s.Grow(1), s.MinWidth(0), s.Gap(3), s.Padding(8, 0)).Children(func() {
			ui.Text(title).Style(theme.Body, s.FontWeight(500))
			if desc != "" {
				ui.Text(desc).Style(theme.Caption, s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
			}
		})
		control()
	})
}

type Card struct {
	OpenFeedback                                  func() string
	Progress                                      func() float32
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
				ui.Row().Tooltip(meta).Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
					ui.ButtonBase().Label(c.Author).OnClick(c.OnAuthor).Style(s.MaxWidth(s.Percent(55)), s.Shrink(1), s.MinWidth(0), s.Cursor(s.CursorPointer), s.TextColor(p.TextMuted), s.Hover(s.TextColor(p.AccentText))).Children(func() { ui.Text(c.Author).Style(theme.Caption, s.MaxLines(1)) })
					ui.Text(meta[len(c.Author):]).Style(theme.Caption, s.TextColor(p.TextMuted), s.MaxLines(1))
				})
				return
			}
			ui.Text(meta).Tooltip(meta).Style(theme.Caption, s.TextColor(p.TextMuted), s.MaxLines(1))
		})
	})
}
