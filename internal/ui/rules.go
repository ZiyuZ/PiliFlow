package ui

import (
	"slices"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func RemovableChip(p theme.Palette, name, removeLabel string, activate, remove func()) {
	if activate == nil && remove != nil {
		ui.ButtonBase().Label(removeLabel).Tooltip(name).Style(theme.TapMotion(), s.Gap(6), s.Padding(4, 8), s.Radius(theme.RadiusPill), s.Background(p.AccentSoft), s.TextColor(p.AccentText), s.Cursor(s.CursorPointer)).OnClick(remove).Children(func() {
			ui.Text(name).Style(theme.Caption, s.MaxLines(1), s.MaxWidth(240))
			ui.Icon(X).Style(s.Size(12))
		})
		return
	}
	ui.Row().Style(theme.HoverMotion(), s.Align(s.Center), s.Background(p.Surface), s.Hover(s.Background(p.SurfaceHover)), s.Radius(theme.RadiusPill), s.PaddingRight(5)).Children(func() {
		if activate != nil {
			ui.ButtonBase().Label(name).Tooltip(name).OnClick(activate).Style(theme.HoverMotion(), s.Padding(7, 4, 7, 14), s.MaxWidth(204), s.Cursor(s.CursorPointer), s.TextColor(p.Text), s.Hover(s.TextColor(p.AccentText))).Children(func() { ui.Text(name).Style(theme.Body, s.MaxLines(1)) })
		} else {
			ui.Text(name).Style(theme.Body, theme.Tabular, s.Padding(6, 8))
		}
		if remove != nil {
			IconButton(X, removeLabel, remove, s.Size(26), s.Radius(13), s.TextColor(p.TextFaint), s.Hover(s.TextColor(p.Danger), s.Background(p.Hairline)))
		}
	})
}

// TagRuleEditor also supports read-only sources with removal, such as blocked authors.
func TagRuleEditor[T comparable](p theme.Palette, title, desc string, values func() []T, label func(T) string, insert func(string) string, remove func(*T)) {
	items := ui.NewMemoFunc(values, slices.Equal[[]T])
	input, problem := ui.NewSignal(""), ui.NewSignal("")
	add := func() {
		v := strings.TrimSpace(input.Peek())
		if v == "" || insert == nil {
			return
		}
		msg := insert(v)
		problem.Set(msg)
		if msg == "" {
			input.Set("")
		}
	}
	ui.Column().Style(s.Width(s.Fill), s.Padding(10, 16), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(title).Style(theme.Body, s.FontWeight(500))
			if insert != nil {
				ui.TextInput(input).Placeholder("输入后按回车添加").OnSubmit(add).Label(title+"输入").Style(s.Width(0), s.Grow(1))
				ui.Button("添加").Label("添加" + title).Disabled(func() bool { return strings.TrimSpace(input.Get()) == "" }).OnClick(add)
			} else {
				ui.Spacer()
			}
			ui.Button("清空").Label("清空" + title).Disabled(func() bool { return len(items.Get()) == 0 }).OnClick(func() { remove(nil) })
		})
		if desc != "" {
			ui.Text(desc).Style(theme.Caption, s.TextColor(p.TextMuted))
		}
		ui.Show(func() bool { return problem.Get() != "" }, func() { ui.Text(problem.Get).Style(theme.Caption, s.TextColor(p.Danger)) })
		ui.Dynamic(func() {
			list := items.Get()
			if len(list) == 0 {
				return
			}
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
				for _, v := range list {
					name := label(v)
					RemovableChip(p, name, "移除"+name, nil, func() { remove(&v) })
				}
			})
		})
	})
}
