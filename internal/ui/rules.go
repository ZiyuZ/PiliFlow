package ui

import (
	"slices"
	"strconv"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func RemovableChip(p theme.Palette, name, removeLabel string, activate, remove func()) {
	if activate == nil && remove != nil {
		ui.ButtonBase().Label(removeLabel).TooltipTruncated().Style(theme.TapMotion(), s.Gap(6), s.Padding(4, 8), s.Radius(theme.RadiusPill), s.Background(p.AccentSoft), s.TextColor(p.AccentText), s.Cursor(s.CursorPointer)).OnClick(remove).Children(func() {
			ui.Text(name).Style(theme.Caption, s.MaxLines(1), s.MaxWidth(240))
			ui.Icon(X).Style(s.Size(12))
		})
		return
	}
	ui.Row().Style(theme.HoverMotion(), s.Align(s.Center), s.Background(p.Surface), s.Hover(s.Background(p.SurfaceHover)), s.Radius(theme.RadiusPill), s.PaddingRight(5)).Children(func() {
		if activate != nil {
			ui.ButtonBase().Label(name).TooltipTruncated().OnClick(activate).Style(theme.HoverMotion(), s.Padding(7, 4, 7, 14), s.MaxWidth(204), s.Cursor(s.CursorPointer), s.TextColor(p.Text), s.Hover(s.TextColor(p.AccentText))).Children(func() { ui.Text(name).Style(theme.Body, s.MaxLines(1)) })
		} else {
			ui.Text(name).Style(theme.Body, theme.Tabular, s.Padding(6, 8))
		}
		if remove != nil {
			IconButton(X, removeLabel, remove, s.Size(26), s.Radius(13), s.TextColor(p.TextFaint), s.Hover(s.TextColor(p.Danger), s.Background(p.Hairline)))
		}
	})
}

// RuleEditor shares the same compact settings action for local rules and
// lists populated from a context menu. Changes take effect immediately.
type RuleEditor[T comparable] struct {
	Values                  func() []T
	Label                   func(T) string
	Regex                   func(T) bool
	Insert                  func(text string, regex bool) string
	Remove                  func(*T)
	Placeholder, Hint, Unit string
	Preview                 func(string) string
}

func (e RuleEditor[T]) Manage(p theme.Palette, title string) {
	items := ui.NewMemoFunc(e.Values, slices.Equal[[]T])
	count := func() string { return strconv.Itoa(len(items.Get())) + " " + e.Unit }
	open := ui.NewSignal(false)
	ui.Text(count).Style(theme.Caption, theme.Tabular, s.TextColor(p.TextMuted))
	ui.Button("管理").Label("管理" + title).OnClick(func() { open.Set(true) })
	DialogFrame(p, open, title, 490, 12, func(panel ui.Element, p theme.Palette) {
		panel.Style(s.MaxHeight(s.Percent(94)), s.Padding(18, 20))
		DialogTitle(title, "关闭"+title, func() { open.Set(false) }, nil)
		if e.Hint != "" {
			ui.Text(e.Hint).Style(theme.Caption, s.TextColor(p.TextMuted), s.Width(s.Fill))
		}
		scroll := ui.NewScrollState()
		if e.Insert != nil {
			e.input(p, title, scroll)
		}
		confirm := ui.NewSignal(false)
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(func() string { return "已添加 " + count() }).Style(theme.Body, s.FontWeight(500))
			ui.Spacer()
			ui.DynamicOn(confirm.Get, func(asking bool) {
				if asking {
					ui.Button("取消").OnClick(func() { confirm.Set(false) })
					ui.Button("确认清空").Style(s.TextColor(p.Danger)).OnClick(func() { confirm.Set(false); e.Remove(nil) })
				} else {
					ui.Button("清空").Label("清空" + title).Disabled(func() bool { return len(items.Get()) == 0 }).OnClick(func() { confirm.Set(true) })
				}
			})
		})
		ui.Watch(func() int { return len(items.Get()) }, func(_, _ int) { confirm.Set(false) })
		ui.DynamicOn(func() bool { return len(items.Get()) == 0 }, func(empty bool) {
			if empty {
				ui.Text("暂无记录").Style(theme.Caption, s.TextColor(p.TextMuted), s.Padding(14), s.AlignSelf(s.Center))
				return
			}
			// Reverse for display only. Config slices can also be in use by the player.
			rows := func() []T {
				v := slices.Clone(items.Get())
				slices.Reverse(v)
				return v
			}
			ui.List(rows, func(v T) T { return v }, func(v T, _ ui.ListRow) {
				label := e.Label(v)
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(4, 0), s.Gap(9), s.BorderWidth(1, 0, 0, 0), s.BorderColor(p.Hairline)).Children(func() {
					if e.Regex != nil {
						kind := "关键词"
						if e.Regex(v) {
							kind = "正则"
						}
						ui.Text(kind).Style(theme.Micro, s.Width(48), s.TextAlign(s.Center), s.TextColor(p.AccentText), s.Background(p.AccentSoft), s.Padding(3, 6), s.Radius(theme.RadiusSM))
					}
					ui.Text(label).TooltipTruncated().Style(theme.Body, s.Width(0), s.Grow(1), s.MaxLines(2))
					IconButton(X, "移除"+label, func() { e.Remove(&v) }, s.Size(28), s.TextColor(p.TextMuted), s.Hover(s.TextColor(p.Danger)))
				})
			}).EstimatedRowHeight(37).TrackScroll(scroll).Style(s.Width(s.Fill), s.MinHeight(0), s.Height(func() float32 { return float32(min(222, len(items.Get())*42)) }))
		})
	})
}

func (e RuleEditor[T]) input(p theme.Palette, title string, scroll *ui.ScrollState) {
	mode := ui.NewSignal(0)
	if e.Regex != nil {
		options := []string{"关键词", "正则表达式"}
		if e.Preview != nil {
			options = append(options, "预览过滤效果")
		}
		SegmentedAuto(p, mode, options).FillEqually().Style(s.Width(s.Fill))
	}
	input, sample := ui.NewSignal(""), ui.NewSignal("")
	ui.DynamicOn(mode.Get, func(kind int) {
		problem := ui.NewSignal("")
		if kind == 2 {
			ui.TextInput(sample).Label("预览评论过滤效果").Placeholder("输入评论，查看是否会被屏蔽").AutoFocus().Style(s.Width(s.Fill))
			ui.Text(func() string { return e.Preview(sample.Get()) }).Style(theme.Caption, s.TextColor(p.AccentText))
			return
		}
		placeholder := e.Placeholder
		if kind == 1 {
			placeholder = "输入正则表达式，无需在两端加斜杠"
		}
		add := func() {
			text := strings.TrimSpace(input.Peek())
			if text == "" {
				return
			}
			if msg := e.Insert(text, kind == 1); msg != "" {
				problem.Set(msg)
				return
			}
			input.Set("")
			scroll.ScrollTo(0, 0)
		}
		ui.Watch(input.Get, func(_, _ string) { problem.Set("") })
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.TextInput(input).Placeholder(placeholder).OnSubmit(add).Label(title+"输入").AutoFocus().Style(s.Width(0), s.Grow(1))
			ActionButton(ui.PrimaryButton(""), Plus, "添加").Label("添加" + title).Disabled(func() bool { return strings.TrimSpace(input.Get()) == "" }).OnClick(add)
		})
		ui.Show(func() bool { return problem.Get() != "" }, func() {
			ui.Text(problem.Get).Style(theme.Caption, s.Width(s.Fill), s.MaxLines(2), s.TextColor(p.Danger))
		})
	})
}
