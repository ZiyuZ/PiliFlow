package ui

import (
	"fmt"
	"math"
	"unicode/utf8"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func HorizontalStrip(strip *ui.ScrollState) ui.Element {
	return ui.Row().TrackScroll(strip).Scrollbars(false).OnScroll(StripWheel(strip, nil)).Style(s.MinWidth(0), s.Overflow(s.ScrollX))
}

func StripWheel(strip *ui.ScrollState, step func() float32) func(ui.ScrollEvent) bool {
	return func(ev ui.ScrollEvent) bool {
		if ev.DX != 0 || ev.DY == 0 || strip.MaxX() == 0 {
			return false
		}
		var size float32
		if step != nil && !ev.Precise {
			size = step()
		}
		moveStrip(strip, ev.DY, size, ev.Precise)
		return true
	}
}

func moveStrip(strip *ui.ScrollState, delta, step float32, precise bool) {
	x := strip.X()
	if target, _, ok := strip.Target(); ok {
		x = target
	}
	switch {
	case step <= 0:
		x += delta
	case delta > 0:
		x = (float32(math.Floor(float64(x/step+.001))) + 1) * step
	default:
		x = (float32(math.Ceil(float64(x/step-.001))) - 1) * step
	}
	x = min(strip.MaxX(), max(0, x))
	if precise || theme.ReduceMotion.Peek() {
		strip.ScrollTo(x, 0)
	} else {
		strip.ScrollTo(x, 0, theme.AnimTab)
	}
}

func NavButton(p theme.Palette, icon *ui.SVG, label string, enabled func() bool, click func()) {
	disabled := func() bool { return !enabled() }
	IconButton(icon, label, click, s.Size(26), s.Shrink(0), s.TextColor(p.TextSecondary), s.Radius(theme.RadiusSM), s.When(disabled, s.Opacity(.35))).Disabled(disabled)
}

func ActionButton(button ui.Element, icon *ui.SVG, label string) ui.Element {
	return button.Label(label).Style(s.Gap(6), s.NoShrink(true)).Children(func() {
		ui.Icon(icon).Style(s.Size(16))
		ui.Text(label).Style(theme.Body, s.FontWeight(500))
	})
}

func Pill(text string, p theme.Palette) {
	ui.Text(text).Style(theme.Micro, theme.Tabular, s.TextColor(p.Text), s.Background(p.Bg), s.Padding(4, 9), s.Radius(theme.RadiusPill), s.BorderWidth(1), s.BorderColor(p.Hairline))
}

func Badge(p theme.Palette, text string) ui.Element {
	return ui.Text(text).Style(theme.Caption, theme.Tabular, s.Padding(3, 8), s.Radius(theme.RadiusPill), s.Background(p.AccentSoft), s.TextColor(p.AccentText))
}

func DialogFrame(p theme.Palette, open *ui.Signal[bool], label string, width s.Length, gap float32, content func(ui.Element, theme.Palette)) {
	ui.Dialog(open, func(panel ui.Element) {
		p := ui.Untrack(func() theme.Palette { return theme.SurfacePalette(p) })
		panel.MaterialFunc(func() ui.Material { return theme.PanelMaterial(p.Dark) }).Style(theme.PopupMotion(), s.Width(width), s.MaxWidth(s.Percent(95)), s.Padding(22), s.Background(p.Surface), s.BorderWidth(1), s.BorderColor(p.Hairline), s.Radius(theme.RadiusLG), theme.OverlayShadow)
		if label != "" {
			panel.Label(label)
		}
		ui.Themed(ui.Untrack(p.Theme)).Style(s.Background(s.Transparent), s.TextColor(p.Text), s.Gap(gap), s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() { content(panel, p) })
	})
}

func DialogTitle(title, closeLabel string, close func(), actions func()) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text(title).Style(theme.SectionTitle, s.Width(0), s.Grow(1))
		if actions != nil {
			actions()
		}
		IconButton(X, closeLabel, close, s.Size(26))
	})
}

// DialogActions keeps the primary action at the right edge. Optional secondary
// actions such as resetting a rule stay separate from cancel and submit.
func DialogActions(cancel func(), leading, primary func()) {
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		if leading != nil {
			leading()
		}
		ui.Spacer()
		ui.Button("取消").OnClick(cancel)
		primary()
	})
}

func ConfirmDialog(p theme.Palette, title, body string, run func()) func() {
	open := ui.NewSignal(false)
	DialogFrame(p, open, title, 370, 16, func(panel ui.Element, p theme.Palette) {
		ui.Text(title).Style(theme.SectionTitle, s.TextColor(p.Text))
		ui.Text(body).Style(theme.Body, s.TextColor(p.TextSecondary))
		DialogActions(func() { open.Set(false) }, nil, func() {
			ui.PrimaryButton(title).Style(s.Background(p.DangerFill), s.TextColor(p.OverlayText), s.Hover(s.Background(p.DangerHover))).OnClick(func() { open.Set(false); run() })
		})
	})
	return func() { open.Set(true) }
}

func SettingsGroup(p theme.Palette, name string, rows func()) ui.Element {
	if name != "" {
		ui.Text(name).Style(theme.SectionTitle, s.TextColor(p.Text))
	}
	return ui.Column().Style(s.Width(s.Fill), s.Background(p.Surface), s.Radius(theme.RadiusMD), s.BorderWidth(1), s.BorderColor(p.Hairline)).Children(rows)
}

// SettingsAction keeps a standalone action aligned with the inset of SettingsRow.
func SettingsAction(label string, click func()) ui.Element {
	return ui.Row().Style(s.Width(s.Fill), s.Padding(10, 16)).Children(func() {
		ui.Button(label).Style(s.Width(s.Fill)).OnClick(click)
	})
}

func PageFooter(p theme.Palette, loading, failed bool, load func()) {
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Height(60), s.Align(s.Center), s.Gap(8)).Children(func() {
		if loading {
			ui.Spinner().Style(s.Size(16), s.TextColor(p.AccentText))
			ui.Text("加载中…").Style(theme.Caption, s.TextColor(p.TextMuted))
			return
		}
		if failed {
			ui.Text("加载失败").Style(theme.Caption, s.TextColor(p.TextMuted))
		}
		ui.Button("加载更多").OnClick(load)
	})
}

func Avatar(p theme.Palette, url, name string, size s.Length, attrs ...s.Attr) {
	ui.Box().Style(s.Size(size), s.Shrink(0), s.Radius(theme.RadiusPill), s.Overflow(s.Clip), s.Align(s.Center), s.Justify(s.Center), s.Background(p.AccentSoft)).Style(attrs...).Children(func() {
		if url != "" {
			RemoteImage(url, 128).Style(s.Size(s.Fill))
			return
		}
		r, _ := utf8.DecodeRuneInString(name)
		if r == utf8.RuneError || r == 0 {
			ui.Icon(User).Style(s.Size(size/2), s.TextColor(p.TextSecondary))
			return
		}
		ui.Text(string(r)).Style(theme.SectionTitle, s.FontSize(max(12, float32(size)*.43)), s.TextColor(p.AccentText))
	})
}

func AuthorHeaderCard(p theme.Palette, url, name, sign, stats string, compact bool, action func()) {
	size := s.Length(64)
	title, body := theme.PageTitle, theme.Body
	lines := 2
	if compact {
		size = 52
		title, body = theme.CardTitle, theme.Caption
		lines = 1
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(14)).Children(func() {
		Avatar(p, url, name, size)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
			ui.Text(name).Style(title, s.TextColor(p.Text), s.MaxLines(1))
			if sign != "" {
				ui.Text(sign).Style(body, s.TextColor(p.TextSecondary), s.MaxLines(lines))
			}
			ui.Text(stats).Style(theme.Caption, s.TextColor(p.TextMuted))
		})
		if action != nil {
			action()
		}
	})
}

func CountBadge(p theme.Palette, count func() int) {
	ui.Show(func() bool { return count() > 0 }, func() {
		label := func() string {
			if n := count(); n <= 99 {
				return fmt.Sprint(n)
			}
			return "99+"
		}
		passive := func(float32, float32, ui.Rect) bool { return false }
		ui.Box().HitTest(passive).Style(theme.HintMotion(), s.Position(s.Absolute), s.Top(-2), s.Right(4), s.MinWidth(16), s.Height(16), s.Padding(0, 4), s.Radius(theme.RadiusPill), s.Background(p.Accent), s.BorderWidth(1.5), s.BorderColor(p.RailBg), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Text(label).HitTest(passive).Style(s.FontSize(10), s.FontWeight(700), theme.Tabular, s.TextColor(p.OnAccent))
		})
	})
}
