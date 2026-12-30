package ui

import (
	"fmt"
	"math"
	"slices"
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
		s.Hover(s.Background(s.Palette.SurfaceHover)), s.Focused(s.Background(s.Palette.SurfaceHover)),
		ui.Animate(ui.Untrack(theme.TransitionHover))).Style(attrs...)
	el.Children(func() {
		ui.Icon(icon).Style(s.Size(18), s.GroupPressed(s.Scale(.90)), ui.Animate(ui.Untrack(theme.TransitionPress)))
	})
	return el
}

// ReorderButtons uses destination indices, including for lists that reorder in place.
func ReorderButtons(up, down string, index func() int, count int, size s.Length, move func(int, int)) {
	button := func(icon *ui.SVG, label string, step int) {
		IconButton(icon, label, func() { i := index(); move(i, i+step) }, s.Size(size)).Disabled(func() bool { j := index() + step; return j < 0 || j >= count })
	}
	button(ChevronUp, up, -1)
	button(ChevronDown, down, 1)
}

// ControlValue mirrors external changes into the writable signal MyGo controls
// need. Only the control's OnChange handler commits edits back to the model.
func ControlValue[T comparable](read func() T) *ui.Signal[T] {
	sig := ui.NewSignal(ui.Untrack(read))
	ui.Watch(read, func(v, _ T) {
		if sig.Peek() != v {
			sig.Set(v)
		}
	})
	return sig
}

// SelectIndex shares the selection contract of SegmentedControl.
func SelectIndex(label string, labels []string, selected func() int, choose func(int)) ui.Element {
	value := ControlValue(func() string { return labels[selected()] })
	return Select(value, labels).Label(label).OnChange(func() {
		if i := slices.Index(labels, value.Peek()); i >= 0 {
			choose(i)
		}
	})
}

func SegmentedControl(p theme.Palette, labels []string, selected func() int, choose func(int), width float32) *ui.ChoiceElement {
	return SegmentedChoice(p, labels, ControlValue(selected), choose, width)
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
	fill := s.Background(p.TabActiveBg)
	shadow := s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: s.RGBA(0, 0, 0, .10)})
	if len(labels) > 1 && !theme.ReduceMotion.Peek() {
		fill, shadow = s.Background(s.RGBA(0, 0, 0, 0)), s.Shadow(s.BoxShadow{})
		slideIndicator(seg.Element, sig.Get, len(labels), seg.Choice, p.TabActiveBg, theme.RadiusXS, true)
	}
	for i := range labels {
		seg.Choice(i).Style(
			theme.Caption,
			s.FontWeight(500),
			s.Padding(5, 8),
			s.Radius(theme.RadiusXS),
			s.Cursor(s.CursorPointer),
			s.TextColor(p.TextMuted),
			s.Hover(s.Background(p.TabHoverBg), s.TextColor(p.Text)),
			s.Checked(fill, shadow, s.TextColor(p.Text)),
			ui.Animate(ui.Untrack(theme.TransitionHover)),
		)
	}
	return seg
}

// Move only the paint behind the labels. Derive both edges from actual
// layout so unequal segments and window resizes keep their hit targets.
func slideIndicator(host ui.Element, selected func() int, count int, choice func(int) ui.Element, fill s.Color, radius float32, shadow bool) {
	position := ui.AnimateTo(func() float32 { return float32(selected()) }, ui.Untrack(theme.TransitionTabOpen).Animation)
	ui.Effect(func() {
		_ = position.Get()
		host.Repaint()
	})
	host.Draw(func(paint *ui.Painter, r ui.Rect) {
		if i := ui.Untrack(selected); i < 0 || i >= count {
			return
		}
		x := max(0, min(position.Peek(), float32(count-1)))
		i := int(x)
		t := x - float32(i)
		a, b := choice(i).LayoutBounds(), choice(min(i+1, count-1)).LayoutBounds()
		parent := host.LayoutBounds()
		rect := ui.Rect{X: r.X + a.X - parent.X + (b.X-a.X)*t, Y: r.Y + a.Y - parent.Y, W: a.W + (b.W-a.W)*t, H: a.H}
		if shadow {
			paint.Shadow(rect, radius, 0, 1, 3, 0, s.RGBA(0, 0, 0, .10))
		}
		paint.Fill(rect, fill, radius)
	})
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

// Keep StepSlider's input, snapping, focus and accessibility. Its built-in
// knob always turns transparent when pressed, regardless of the app theme.
func settingSlider(p theme.Palette, value *ui.Signal[float64], opts SliderInputOptions) ui.Element {
	el := ui.StepSlider(value, opts.Min, opts.Max, opts.Step)
	var thumb theme.SliderThumb
	var ticks int
	if opts.Step > 0 {
		n := int(math.Floor((opts.Max-opts.Min)/opts.Step+1e-9)) + 1
		if n <= 15 {
			ticks = n
		}
	}
	return el.Style(s.Height(30)).Draw(func(b *ui.Painter, r ui.Rect) {
		// StepSlider maps the value range between the centers of its 20 DIP knob.
		const width = 20
		span := r.W - width
		fraction := float32((value.Peek() - opts.Min) / (opts.Max - opts.Min))
		x, y := r.X+width/2+span*max(0, min(1, fraction)), r.Y+r.H/2
		track := ui.Rect{X: r.X, Y: y - 3, W: r.W, H: 6}
		b.Fill(track, p.Hairline, 3)
		track.W = x - r.X
		b.Fill(track, p.Accent, 3)
		for i := range ticks {
			dx := span * float32(i) / float32(max(1, ticks-1))
			b.Fill(ui.Rect{X: r.X + width/2 + dx - .5, Y: y + 10, W: 1, H: 5}, p.TextMuted.Alpha(.6), 0)
		}
		thumb.Paint(b, x, y, width, 16, s.RGB(255, 255, 255))
	})
}

// SliderSetting snaps dragging to Step, but accepts typed values to Decimals.
func SliderSetting(p theme.Palette, desc string, opts SliderInputOptions) ui.Element {
	if opts.Width <= 0 {
		opts.Width = 160
	}
	precision := math.Pow10(opts.Decimals)
	round := func(v float64) float64 { return math.Round(max(opts.Min, min(opts.Max, v))*precision) / precision }
	format := func(v float64) string { return strconv.FormatFloat(round(v), 'f', -1, 64) }
	value := ui.NewSignal(ui.Untrack(opts.Value))
	display := func(v float64) string {
		if opts.ZeroLabel != "" && v == 0 {
			return ""
		}
		return format(v)
	}
	input := ui.NewSignal(display(value.Peek()))
	invalid := ui.NewSignal(false)
	syncValue := func(v float64) { value.Set(v); input.Set(display(v)) }
	ui.Watch(opts.Value, func(v, _ float64) { syncValue(v) })
	change := func(v float64) {
		v = round(v)
		syncValue(v)
		if v != round(ui.Untrack(opts.Value)) {
			opts.OnChange(v)
		}
	}
	commit := func() {
		text := strings.TrimSpace(input.Peek())
		if text == "" && opts.ZeroLabel != "" && value.Peek() == 0 {
			return
		}
		v, err := strconv.ParseFloat(text, 64)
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
	const fieldWidth = 84
	return settingsRow(opts.Label, desc, opts.Width+8+fieldWidth, func() {
		settingSlider(p, value, opts).Label(opts.Label).Style(s.Width(0), s.Grow(1)).OnChange(func() { invalid.Set(false); change(value.Peek()) })
		ui.Row().Style(s.Width(fieldWidth), s.Height(30), s.NoShrink(true), s.Align(s.Center)).Children(func() {
			field := ui.TextInput(input).OnSubmit(commit).Label(opts.Label+"数值").OnFocusLeave(commit).Style(theme.HoverMotion(), theme.Body, theme.Tabular, s.Size(s.Fill), s.MinWidth(0), s.Padding(0, 4), s.TextAlign(s.Center), s.Radius(theme.RadiusSM), s.BorderWidth(1), s.BorderColor(p.Hairline), s.TextColor(p.Text), s.Hover(s.BorderColor(p.TextMuted)), s.Focused(s.BorderColor(p.Accent)))
			hint := fmt.Sprintf("可输入 %s 至 %s%s", format(opts.Min), format(opts.Max), opts.Unit)
			if opts.ZeroLabel != "" {
				hint += "，0 表示" + opts.ZeroLabel
				field.Placeholder(opts.ZeroLabel)
			}
			field.Tooltip(hint).Style(s.When(invalid.Get, s.BorderColor(p.Danger)))
			if unit := strings.TrimSpace(opts.Unit); unit != "" {
				showUnit := func() bool { return opts.ZeroLabel == "" || value.Get() != 0 }
				field.Style(s.When(showUnit, s.Padding(0, 26, 0, 6)))
				ui.Show(showUnit, func() {
					ui.Row().IgnoreInput(true).Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Right(8), s.Align(s.Center)).Children(func() {
						ui.Text(unit).Style(theme.Caption, s.TextColor(p.TextMuted))
					})
				})
			}
		})
	})
}

func SettingsRow(title, desc string, control func()) ui.Element {
	return settingsRow(title, desc, 0, control)
}

func settingsRow(title, desc string, preferredWidth float32, control func()) ui.Element {
	row := ui.Row().Style(s.Width(s.Fill), s.MinHeight(48), s.Align(s.Center), s.Padding(8, 16), s.Gap(12))
	room := row.Size()
	var actions func() ui.Size
	stacked := func() bool {
		const labelWidth, insets, gap = 158, 32, 12
		width := preferredWidth
		if width == 0 && actions != nil {
			width = actions().Width
		}
		return room.Get().Width < width+labelWidth+insets+gap
	}
	row.Style(s.When(stacked, s.Direction(s.Vertical), s.Align(s.Start), s.Gap(8)))
	return row.Children(func() {
		ui.Column().Style(s.Width(0), s.MinWidth(0), s.Grow(1), s.Gap(4), s.When(stacked, s.Width(s.Fill), s.Grow(0))).Children(func() {
			ui.Text(title).Style(theme.Body, s.FontWeight(500))
			if desc != "" {
				ui.Text(desc).Style(theme.Caption, s.LineHeight(1.45), s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
			}
		})
		buttons := ui.Row().Style(s.Align(s.Center), s.Gap(8), s.MaxWidth(s.Fill), s.NoShrink(true), s.Wrap(true))
		if preferredWidth > 0 {
			buttons.Style(s.Width(s.Length(preferredWidth)), s.Wrap(false), s.When(stacked, s.Width(s.Fill)))
		} else {
			actions = buttons.Size().Get
		}
		buttons.Children(control)
	})
}

type Card struct {
	ChargingExclusive                             bool
	Art                                           func(*ui.Painter, ui.Rect)
	Preview                                       func(*ui.Signal[float32])
	PosterScores                                  func() string
	Poster                                        bool
	OpenFeedback                                  func() string
	Progress                                      func() float32
	OnAuthor                                      func()
	CoverURL                                      string
	Title, Author, Views, Date, Duration, Caption string
}

func VideoCard(p theme.Palette, c Card, open func(background bool)) ui.Element {
	return ui.Column().Group().Role(ui.RoleButton).Focusable().Label(c.Title).OnClick(func() { open(false) }).OnPointer(func(e ui.PointerEvent) {
		if e.Kind == ui.PointerRelease && e.Button == 2 {
			open(true)
		}
	}).Style(click,
		s.Width(s.Fill),
		s.Radius(theme.RadiusMD),
		s.Gap(7),
		s.Hover(theme.CardShadow, s.Background(p.Surface)),
		theme.CardMotion()).Children(func() {
		Cover(c)
		ui.Column().Style(s.Gap(4), s.Padding(0, 3, 6)).Children(func() {
			// Keep the metadata on the same baseline across the grid.
			const titleLine = 19
			ui.Column().Style(s.Width(s.Fill), s.MinHeight(2*titleLine)).Children(func() {
				ui.Text(c.Title).TooltipTruncated().Style(theme.CardTitle, s.FixedLineHeight(titleLine), s.TextColor(p.Text))
			})
			var parts []string
			if c.Author != "" {
				parts = append(parts, c.Author)
			}
			if c.Views != "" {
				parts = append(parts, c.Views+" 播放")
			}
			if c.Date != "" {
				parts = append(parts, c.Date)
			}
			if len(parts) == 0 {
				return
			}
			meta := strings.Join(parts, "  ·  ")
			if c.OnAuthor != nil && c.Author != "" {
				ui.Row().TooltipTruncated().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
					ui.ButtonBase().Label(c.Author).OnClick(c.OnAuthor).Style(theme.HoverMotion(), s.MaxWidth(s.Percent(60)), s.Shrink(1), s.MinWidth(0), s.Cursor(s.CursorPointer), s.TextColor(p.TextMuted), s.Hover(s.TextColor(p.AccentText))).Children(func() { ui.Text(c.Author).Style(theme.Caption, s.MaxLines(1)) })
					ui.Text(meta[len(c.Author):]).Style(theme.Caption, s.MinWidth(0), s.Shrink(1), s.TextColor(p.TextMuted), s.MaxLines(1))
				})
				return
			}
			ui.Text(meta).TooltipTruncated().Style(theme.Caption, s.TextColor(p.TextMuted), s.MaxLines(1))
		})
	})
}
