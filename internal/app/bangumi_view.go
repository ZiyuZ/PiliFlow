package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/bangumi"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func bangumiScore(sub bangumi.Subject) string {
	r := sub.Rating
	if r.Score <= 0 {
		return "Bangumi · 暂无评分"
	}
	text := fmt.Sprintf("Bangumi  %.1f 分", r.Score)
	if r.Rank > 0 {
		text += fmt.Sprintf("  ·  #%d", r.Rank)
	}
	return text
}

func (a *App) bangumiOverview(b *playback, p theme.Palette) {
	g := a.bgm
	sid := strconv.FormatInt(b.vod.season.info.ID, 10)
	ui.DynamicOn(g.view.Get, func(v *bangumiView) {
		if v == nil || v.key.season != sid {
			return
		}
		if v.loading {
			ui.Text("正在查询 Bangumi…").Style(theme.Caption, s.TextColor(p.TextMuted))
			return
		}
		details, match := ui.NewSignal(false), ui.NewSignal(false)
		sub := v.subject
		ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.Padding(10, 12), s.Background(p.SurfaceHover), s.Radius(theme.RadiusMD)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
				label := "匹配条目"
				if sub.ID != 0 {
					label = "更换"
					ui.ButtonBase().Label("Bangumi 评分分布").Tooltip("查看评分分布 · "+sub.Title()).OnClick(func() { details.Set(true) }).Style(theme.HoverMotion(), s.Cursor(s.CursorPointer), s.TextColor(p.Text), s.Hover(s.TextColor(p.AccentText))).Children(func() {
						ui.Text(bangumiScore(sub)).Style(theme.Body, s.FontWeight(600))
					})
				} else {
					title := "Bangumi · 请确认匹配结果"
					if v.err != nil {
						title = "Bangumi"
					} else if len(v.candidates) == 0 {
						title = "Bangumi · 未找到条目"
					}
					ui.Text(title).Style(theme.Body, s.TextColor(p.TextSecondary))
				}
				ui.Spacer()
				ui.Button(label).Label("匹配 Bangumi 条目").Disabled(v.saving).OnClick(func() { match.Set(true) })
			})
			if sub.ID > 0 && sub.Title() != v.key.title {
				ui.Text(sub.Title()).Style(theme.Caption, s.TextColor(p.TextMuted))
			}
			if v.err != nil {
				ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
					ui.Text(v.err.Error()).Style(theme.Caption, s.Width(0), s.Grow(1), s.TextColor(p.TextMuted))
					ui.Button("重试").OnClick(func() { g.retry.Set(g.retry.Peek() + 1) })
				})
			} else if sub.ID > 0 && v.key.account != nil {
				ui.Row().Style(s.Align(s.Center), s.Gap(4), s.Wrap(true)).Disabled(v.saving).Children(func() {
					for _, item := range []struct {
						name   string
						status int
					}{{"想看", bangumi.Want}, {"在看", bangumi.Watching}, {"看过", bangumi.Watched}} {
						w.FilterOption(p, item.name, func() bool { return v.status == item.status }, func() { a.setBangumiStatus(v, item.status) })
					}
					switch v.status {
					case 4:
						w.Badge(p, "已搁置")
					case 5:
						w.Badge(p, "已抛弃")
					}
				})
			}
		})
		w.DialogFrame(p, details, "Bangumi 评分详情", 390, 16, func(panel ui.Element, p theme.Palette) {
			panel.Style(s.TextColor(p.Text))
			w.DialogTitle("Bangumi 评分分布", "关闭评分分布", func() { details.Set(false) }, nil)
			ui.Text(sub.Title()).Style(theme.CardTitle)
			ui.Text(fmt.Sprintf("%s  ·  %d 人评分", bangumiScore(sub), sub.Rating.Total)).Style(theme.Body, s.TextColor(p.TextSecondary))
			ratingBars(p, sub)
			ui.Button("在 Bangumi 中查看").OnClick(func() {
				if mygo.Shell.OpenExternal(fmt.Sprintf("https://bgm.tv/subject/%d", sub.ID)) != nil {
					a.toast("无法打开浏览器")
				}
			})
		})
		a.bangumiPicker(p, match, v)
	})
}

func ratingBars(p theme.Palette, sub bangumi.Subject) {
	peak := 0
	for _, n := range sub.Rating.Count {
		peak = max(peak, n)
	}
	if peak == 0 {
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
		for score := 10; score >= 1; score-- {
			n := sub.Rating.Count[score]
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Text(strconv.Itoa(score)).Style(theme.Caption, theme.Tabular, s.Width(18), s.TextAlign(s.End))
				ui.Box().Style(s.Width(0), s.Grow(1), s.Height(8), s.Background(p.SurfaceActive), s.Radius(4)).Children(func() {
					ui.Box().Style(s.Width(s.Percent(100*float32(n)/float32(peak))), s.Height(s.Fill), s.Radius(4), s.Background(p.Accent))
				})
				ui.Text(strconv.Itoa(n)).Style(theme.Caption, theme.Tabular, s.TextColor(p.TextSecondary), s.Width(52))
			})
		}
	})
}

func (a *App) bangumiPicker(p theme.Palette, open *ui.Signal[bool], v *bangumiView) {
	w.DialogFrame(p, open, "Bangumi 条目匹配", 460, 16, func(panel ui.Element, p theme.Palette) {
		panel.Style(s.TextColor(p.Text), s.MaxHeight(s.Percent(90)))
		w.DialogTitle("匹配 Bangumi 条目", "关闭条目匹配", func() { open.Set(false) }, nil)
		ui.Text("仅用于本季 · "+v.key.title).Style(theme.Body, s.TextColor(p.TextSecondary))
		bind := func(id int64) {
			open.Set(false)
			a.bindBangumi(v.key.season, id)
		}
		if v.key.binding > 0 {
			ui.Button("恢复自动匹配").OnClick(func() { bind(0) })
		} else if len(v.candidates) > 0 {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Length(min(260, len(v.candidates)*54))), s.MinHeight(0)).Children(func() {
				for _, cand := range v.candidates {
					ui.ButtonBase().Label(cand.Title()).OnClick(func() { bind(cand.ID) }).Style(theme.HoverMotion(), s.Cursor(s.CursorPointer), s.Width(s.Fill), s.Height(54), s.Padding(5, 10), s.Radius(theme.RadiusSM), s.Hover(s.Background(p.TabHoverBg)), s.When(cand.ID == v.subject.ID, s.Background(p.AccentSoft))).Children(func() {
						ui.Column().Style(s.Gap(2), s.Width(s.Fill)).Children(func() {
							ui.Text(cand.Title()).Style(theme.Body, s.MaxLines(1))
							line := fmt.Sprintf("#%d  ·  %s", cand.ID, cand.Date)
							if cand.Eps > 0 {
								line += fmt.Sprintf("  ·  %d 集", cand.Eps)
							}
							ui.Text(line).Style(theme.Caption, s.TextColor(p.TextMuted))
						})
					})
				}
			})
		}
		input := ui.NewSignal("")
		parse := func() int64 {
			raw := strings.TrimSuffix(strings.TrimSpace(input.Get()), "/")
			n, _ := strconv.ParseInt(strings.TrimPrefix(raw, "https://bgm.tv/subject/"), 10, 64)
			return n
		}
		ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Width(s.Fill)).Children(func() {
			ui.TextInput(input).Label("Bangumi 条目编号").Placeholder("条目编号或 bgm.tv 条目链接").Style(s.Width(0), s.Grow(1))
			ui.PrimaryButton("指定条目").Disabled(func() bool { return parse() <= 0 }).OnClick(func() { bind(parse()) })
		})
	})
}
