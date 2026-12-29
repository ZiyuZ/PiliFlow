package app

import (
	"fmt"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"slices"
	"strconv"
	"strings"
)

func (a *App) videoRate(v tabs.VideoSnapshot) float64 {
	if v.IsLive {
		return 1
	}
	for _, rule := range a.cfg.Peek().Player.RateRules {
		if rule.Key == "" {
			continue
		}
		if rule.Author {
			if strings.EqualFold(rule.Key, v.Author) || v.AuthorMID > 0 && rule.Key == strconv.FormatInt(v.AuthorMID, 10) {
				return rule.Rate
			}
		} else if strings.Contains(strings.ToLower(v.Title), strings.ToLower(rule.Key)) {
			return rule.Rate
		}
	}
	return 0
}

func (a *App) toggleOriginalRate() {
	if a.ctrl.Source.Peek().Kind == player.KindLive {
		return
	}
	rate := a.ctrl.Rate.Peek()
	if rate != 1 {
		a.lastRate = rate
		rate = 1
	} else {
		rate = a.lastRate
		if rate == 0 {
			rate = a.cfg.Peek().Player.LongPressRate
		}
	}
	a.ctrl.SetRate(rate)
	a.toast("播放倍速 · " + rateLabel(rate))
}

func (a *App) speedMenu(m *w.Menu) {
	cur := a.ctrl.Rate.Get()
	rates := slices.Clone(a.cfg.Get().Player.PlaybackRates)
	for _, n := range []float64{1, cur} {
		if !slices.Contains(rates, n) {
			rates = append(rates, n)
		}
	}
	slices.Sort(rates)
	for _, n := range rates {
		m.Radio(rateLabel(n), n == cur).OnClick(func() {
			if cur != 1 {
				a.lastRate = cur
			}
			a.chooseRate(n)
		})
	}
}

func (a *App) rateRules(p theme.Palette) {
	open := ui.NewSignal(false)
	a.settingRow("倍速规则", "按 UP 主或标题自动选择倍速，优先使用首条匹配规则", func() {
		ui.Button("管理规则").OnClick(func() { open.Set(true) })
	})
	w.DialogFrame(p, open, "倍速规则", 480, 14, func(panel ui.Element, p theme.Palette) {
		panel.Style(s.MaxHeight(s.Percent(92)))
		w.DialogTitle("倍速规则", "关闭倍速规则", func() { open.Set(false) }, nil)
		ui.Text("多条规则同时匹配时，使用最靠上的一条。此时手动调整倍速只影响本次播放。").Style(theme.Caption, s.TextColor(p.TextMuted), s.Width(s.Fill))
		kind, key := ui.NewSignal(0), ui.NewSignal("")
		w.SegmentedControl(p, []string{"UP 主名称或 UID", "标题包含"}, kind.Get, kind.Set, 280)
		rates := slices.Clone(a.cfg.Peek().Player.PlaybackRates)
		if !slices.Contains(rates, 1) {
			rates = append(rates, 1)
			slices.Sort(rates)
		}
		var labels []string
		for _, v := range rates {
			labels = append(labels, rateLabel(v))
		}
		rate := ui.NewSignal(rateLabel(1))
		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.TextInput(key).Label("匹配内容").Placeholder("UP 主全名、UID 或标题关键词").Style(s.Width(0), s.Grow(1))
			w.Select(rate, labels).Label("指定倍速").Style(s.Width(92))
			ui.PrimaryButton("添加").Disabled(func() bool { return strings.TrimSpace(key.Get()) == "" }).OnClick(func() {
				rule := store.RateRule{Author: kind.Peek() == 0, Key: strings.TrimSpace(key.Peek()), Rate: rates[slices.Index(labels, rate.Peek())]}
				a.change(func(c *store.Config) {
					for i, r := range c.Player.RateRules {
						if r.Author == rule.Author && strings.EqualFold(r.Key, rule.Key) {
							c.Player.RateRules[i] = rule
							return
						}
					}
					c.Player.RateRules = append(c.Player.RateRules, rule)
				})
				key.Set("")
			})
		})
		ui.Dynamic(func() {
			rules := a.cfg.Get().Player.RateRules
			if len(rules) == 0 {
				ui.Text("例如，标题包含「访谈」时自动用 1.5 倍速播放。").Style(theme.Caption, s.TextColor(p.TextMuted))
				return
			}
			ui.ScrollView().Style(s.Width(s.Fill), s.MinHeight(0), s.Padding(0, 12, 0, 0), s.Height(min(240, len(rules)*40))).Children(func() {
				for i, r := range rules {
					label := "标题包含"
					if r.Author {
						label = "UP 主"
					}
					ui.Row().Style(s.Width(s.Fill), s.Height(40), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Text(fmt.Sprintf("%s · %s", label, r.Key)).TooltipTruncated().Style(theme.Body, s.Width(0), s.Grow(1), s.MaxLines(1))
						ui.Text(rateLabel(r.Rate)).Style(theme.Body, s.TextColor(p.AccentText))
						move := func(j int) { a.change(func(c *store.Config) { v := c.Player.RateRules; v[i], v[j] = v[j], v[i] }) }
						w.IconButton(w.ChevronUp, "提高优先级", func() { move(i - 1) }, s.Size(26)).Disabled(i == 0)
						w.IconButton(w.ChevronDown, "降低优先级", func() { move(i + 1) }, s.Size(26)).Disabled(i == len(rules)-1)
						w.IconButton(w.X, "删除规则", func() {
							a.change(func(c *store.Config) { c.Player.RateRules = slices.Delete(c.Player.RateRules, i, i+1) })
						}, s.Size(26))
					})
				}
			})
		})
	})
}
