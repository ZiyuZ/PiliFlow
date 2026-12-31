package ui

import (
	"strings"
	"unicode/utf8"

	"github.com/ZiyuZ/PiliFlow/internal/theme"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Applied returns the last submitted query for server-side searches.
type SearchOptions struct {
	Placeholder string
	Enter       func()
	Applied     func() string
	Busy        func() bool
	Dismiss     func()
}

func SearchField(input *ui.Signal[string], label string, opts SearchOptions, attrs ...s.Attr) ui.Element {
	hint := opts.Placeholder
	if hint == "" {
		hint = label
	}
	entry := ui.TextInput(input).Placeholder(hint)
	if opts.Dismiss != nil {
		entry.AutoFocus(ui.FocusOptions{PreventScroll: true})
		entry.OnTextKey(DismissOnEscape(opts.Dismiss))
	}
	field := entry.Label(label).Style(s.Width(0), s.MinWidth(0), s.Grow(1)).Style(attrs...)
	busy := func() bool { return opts.Busy != nil && opts.Busy() }
	if opts.Enter != nil {
		submit := func() {
			if !busy() {
				opts.Enter()
			}
		}
		entry.OnSubmit(submit)
		if opts.Applied != nil {
			IconButton(Search, label, submit, s.Size(28)).Disabled(busy)
		}
	}
	ui.Show(func() bool { return input.Get() != "" || opts.Applied != nil && opts.Applied() != "" }, func() {
		IconButton(X, "清除"+label, func() {
			refresh := opts.Applied != nil && opts.Applied() != ""
			input.Set("")
			field.Focus()
			if refresh {
				opts.Enter()
			}
		}, s.Size(28)).Disabled(busy)
	})
	return field
}

func DismissOnEscape(dismiss func()) func(ui.TextKey) bool {
	return func(k ui.TextKey) bool {
		if k.Mods != 0 || k.Key != ui.KeyEscape {
			return false
		}
		dismiss()
		return true
	}
}

// SearchToolbar swaps the normal actions for a focused, local search field.
func SearchToolbar(active func() bool, query *ui.Signal[string], label string, dismiss, normal func()) {
	ui.DynamicOn(active, func(searching bool) {
		if !searching {
			normal()
			return
		}
		closeSearch := func() { query.Set(""); dismiss() }
		ui.Row().Style(theme.FadeMotion(), s.Align(s.Center), s.Width(s.Fill), s.Gap(4), s.NoShrink(true)).Children(func() {
			IconButton(ChevronLeft, "退出搜索", closeSearch, s.Size(30))
			SearchField(query, label, SearchOptions{Dismiss: closeSearch})
		})
	})
}

const searchBarWidth = 760

func SearchBar(p theme.Palette, input *ui.Signal[string], compact *ui.Signal[bool], optionCount func() int, selected *ui.Signal[int], submit, dismiss, openFile func(), keyword func(string) bool, extra func(focus func()), quick func()) ui.Element {
	progress := theme.LayoutProgress(compact.Get, theme.TransitionTabOpen)
	dim := func(from, to float32) func() float32 {
		return func() float32 { return from + (to-from)*progress() }
	}
	return ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Shrink(0), s.Padding(func() s.Edges {
		if quick == nil {
			return s.Edges{}
		}
		t := progress()
		return s.Edges{Top: 18 - 4*t, Right: theme.PagePadX, Bottom: 22 - 12*t, Left: theme.PagePadX}
	})).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.MaxWidth(searchBarWidth), s.Height(dim(58, 46)), s.Align(s.Center), s.Gap(10), s.Padding(func() s.Edges {
			pad := 6 - 2*progress()
			return s.Edges{Top: pad, Right: pad, Bottom: pad, Left: 6 + 2*pad}
		}),
			s.Radius(dim(18, 14)), s.Background(p.Surface), s.BorderWidth(1), s.BorderColor(p.HairlineStrong),
			s.Shadow(s.BoxShadow{Y: 4, Blur: 14, Color: p.BadgeBg.Alpha(.06)}),
			s.FocusWithin(s.BorderColor(p.Accent), s.Shadow(s.BoxShadow{Y: 4, Blur: 18, Color: p.Accent.Alpha(.16)})),
			ui.Animate(ui.Untrack(theme.TransitionCard))).Children(func() {
			ui.Icon(Search).Style(s.Size(21), s.TextColor(p.TextMuted))
			field := ui.TextInputBase(input).Search().AutoComplete(ui.AutoCompleteList).
				Placeholder("搜索视频、UP 主，或粘贴 B 站链接、BV 号").OnSubmit(submit)
			field.OnTextKey(func(k ui.TextKey) bool {
				if k.Mods == ui.Ctrl && k.Key == ui.KeyK {
					if quick != nil {
						quick()
					} else {
						field.SetTextSelection(0, utf8.RuneCountInString(input.Peek()))
					}
					return true
				}
				count := optionCount()
				if k.Mods != 0 || count == 0 {
					return false
				}
				switch k.Key {
				case ui.KeyEscape:
					dismiss()
				case ui.KeyDown:
					selected.Set((selected.Peek() + 1) % count)
				case ui.KeyUp:
					i := selected.Peek()
					if i <= 0 {
						i = count
					}
					selected.Set(i - 1)
				default:
					return false
				}
				return true
			})
			field.AutoFocus().Label("搜索视频或 UP 主").Style(s.Width(0), s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Overflow(s.Clip), s.FontSize(16), s.TextColor(p.Text), s.When(compact.Get, s.FontSize(15)))

			ui.Show(func() bool { return quick != nil && input.Get() == "" }, func() {
				ui.Text("Ctrl+K").Style(theme.Micro, s.TextColor(p.TextMuted), s.Padding(3, 7), s.Radius(theme.RadiusXS), s.BorderWidth(1), s.BorderColor(p.HairlineStrong))
			})
			ui.Show(func() bool { return input.Get() != "" }, func() {
				IconButton(X, "清除搜索", func() { input.Set(""); field.Focus() }, theme.HintMotion(), s.Size(28), s.Radius(theme.RadiusPill), s.TextColor(p.TextMuted))
			})
			if extra != nil {
				extra(func() { field.Focus() })
			}
			if openFile != nil {
				IconButton(FolderOpen, "打开本地视频…", openFile, s.Size(30), s.TextColor(p.TextMuted))
			}
			ui.ButtonBase().OnClick(submit).Style(s.Width(dim(92, 78)), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center),
				theme.TapMotion(), s.Cursor(s.CursorPointer), s.Radius(dim(12, 10)), s.Background(p.Accent), s.Hover(s.Background(p.AccentHover))).Children(func() {
				ui.Text(func() string {
					q := strings.TrimSpace(input.Get())
					if q != "" && !keyword(q) {
						return "打开"
					}
					return "搜索"
				}).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(p.OnAccent))
			})
		})
	})
}

func SearchSuggestions(p theme.Palette, list []string, selected *ui.Signal[int], choose func(string)) {
	ui.Column().Style(s.AlignSelf(s.Center), s.Width(s.Fill), s.MaxWidth(searchBarWidth), s.Background(p.Surface),
		s.Radius(theme.RadiusMD), s.BorderWidth(1), s.BorderColor(p.Hairline), s.Padding(6), s.MarginBottom(18)).Children(func() {
		for i, q := range list {
			active := func() bool { return selected.Get() == i }
			row := ui.ButtonBase().Label(q).OnClick(func() { choose(q) }).Style(s.Width(s.Fill), s.Height(38), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer),
				theme.HoverMotion(), s.Hover(s.Background(p.SurfaceHover)), s.When(active, s.Background(p.AccentSoft)))
			row.Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Gap(12), s.Padding(0, 12)).Children(func() {
					ui.Icon(Search).Style(s.Size(16), s.TextColor(p.TextMuted))
					ui.Text(q).Style(theme.Body, s.TextColor(p.Text), s.MaxLines(1), s.MinWidth(0), s.Grow(1))
					ui.Text("Enter").Style(theme.HoverMotion(), theme.Micro, s.TextColor(p.AccentText), s.Opacity(0), s.When(active, s.Opacity(1)))
				})
			})
			ui.Watch(active, func(on, _ bool) {
				if on {
					row.ScrollIntoView(ui.ScrollIntoViewOptions{})
				}
			})
		}
	})
}
