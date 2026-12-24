package app

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var materials = []string{"liquid", "frosted", "plain"}
var materialNames = []string{"液态玻璃", "毛玻璃", "纯净"}
var modes = []string{"adaptive", "squeeze", "overlay"}
var modeNames = []string{"自适应", "挤压", "覆盖"}

func (a *App) settings(p theme.Palette) {
	pages := []section{{"外观", w.Sun}, {"浏览与导航", w.Compass}, {"播放与抽屉", w.Play}, {"交互与倍速", w.Zap}, {"账号", w.User}}
	ui.Row().Style(s.Size(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(204), s.Height(s.Fill), s.Background(p.RailBg), s.BorderWidth(0, 1, 0, 0), s.BorderColor(p.Hairline), s.Padding(20, 12), s.Gap(4)).Children(func() {
			ui.Text("设置").Style(theme.PageTitle, s.TextColor(p.Text), s.Padding(0, 12, 16))
			for i, item := range pages {
				ui.ButtonBase().Label(item.title).OnClick(func() { a.settingsPage.Set(i); a.scroll[tabs.SectionSettings].ScrollTo(0, 0) }).Style(s.Width(s.Fill), s.Height(38), s.Padding(0, 12), s.Gap(10), s.Justify(s.Start), s.Radius(theme.RadiusSM), s.TextColor(p.TextSecondary), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.TabHoverBg)), s.When(func() bool { return a.settingsPage.Get() == i }, s.Background(p.AccentSoft), s.TextColor(p.AccentText))).Children(func() {
					ui.Icon(item.icon).Style(s.Size(17))
					ui.Text(item.title).Style(theme.Body, s.FontWeight(500))
				})
			}
		})
		ui.ScrollView().TrackScroll(a.scroll[tabs.SectionSettings]).Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.Padding(24, 32)).Children(func() {
			a.settingsContent(p, pages)
		})
	})
}

func (a *App) settingsContent(p theme.Palette, pages []section) {
	group := func(name string, rows func()) {
		if name != "" {
			ui.Text(name).Style(theme.SectionTitle, s.TextColor(p.Text))
		}
		ui.Column().Style(s.Width(s.Fill), s.Background(p.Surface), s.Radius(theme.RadiusMD), s.BorderWidth(1), s.BorderColor(p.Hairline)).Children(rows)
	}
	toggle := func(title, desc string, field func(*store.Config) *bool) {
		w.SettingsRow(title, desc, func() {
			cfg := a.cfg.Peek()
			on := ui.NewSignal(*field(&cfg))
			ui.Switch(on, "").Label(title).OnChange(func() { a.change(func(c *store.Config) { *field(c) = on.Peek() }) })
		})
	}
	choice := func(title, desc string, names, values []string, field func(*store.Config) *string) {
		w.SettingsRow(title, desc, func() {
			w.SegmentedControl(p, names, func() int { c := a.cfg.Get(); return max(0, slices.Index(values, *field(&c))) }, func(i int) { a.change(func(c *store.Config) { *field(c) = values[i] }) }, float32(len(names)*76+6))
		})
	}
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(680), s.Gap(14), s.AlignSelf(s.Center)).Children(func() {
		ui.DynamicOn(a.settingsPage.Get, func(page int) {
			ui.Text(pages[page].title).Style(s.FontSize(20), s.FontWeight(700), s.TextColor(p.Text))
			switch page {
			case 0:
				group("", func() {
					choice("主题", "影院始终使用深色背景", []string{"跟随系统", "浅色", "深色"}, []string{"system", "light", "dark"}, func(c *store.Config) *string { return &c.Appearance.Theme })
					toggle("减少动效", "减少位移和缩放，只保留短暂淡入淡出", func(c *store.Config) *bool { return &c.Appearance.ReduceMotion })
				})
			case 1:
				group("", func() {
					toggle("单击视频时在后台打开", "保留当前浏览位置，中键始终在后台打开", func(c *store.Config) *bool { return &c.Navigation.ClickOpensInBackground })
					toggle("播放时自动隐藏顶栏", "将鼠标移到窗口顶部即可显示标签页", func(c *store.Config) *bool { return &c.Navigation.AutoHideTitleBarInVideo })
					toggle("播放时自动隐藏侧栏", "将鼠标移到窗口左侧即可显示导航", func(c *store.Config) *bool { return &c.Navigation.AutoHideRailInVideo })
				})
			case 2:
				group("", func() {
					toggle("开启弹幕", "在视频上显示弹幕", func(c *store.Config) *bool { return &c.Player.DanmakuEnabled })
					w.SettingsRow("弹幕不透明度", "调整弹幕文字的可见度", func() {
						levels := []float64{.6, .85, 1}
						w.SegmentedControl(p, []string{"60%", "85%", "100%"}, func() int { return max(0, slices.Index(levels, a.cfg.Get().Player.DanmakuOpacity)) }, func(i int) { a.change(func(c *store.Config) { c.Player.DanmakuOpacity = levels[i] }) }, 210)
					})
					choice("抽屉默认模式", "自适应会优先利用画面两侧的黑边", modeNames, modes, func(c *store.Config) *string { return &c.Player.DrawerMode })
					choice("黑边空间不足时", "挤压会保留完整画面，覆盖会保持画面大小", modeNames[1:], modes[1:], func(c *store.Config) *string { return &c.Player.AdaptiveFallback })
					choice("浮层材质", "用于播放控制栏、信息卡和覆盖式抽屉", materialNames, materials, func(c *store.Config) *string { return &c.Player.OverlayMaterial })
					choice("播完自动连播", "先播队列和后续标签，连播推荐会在末尾继续播放", []string{"连播队列", "连播推荐", "停止"}, []string{"queue", "related", "off"}, func(c *store.Config) *string { return &c.Player.AutoPlayNext })
					toggle("后台标签保持音频播放", "返回浏览页时停止渲染画面，仅继续播放声音", func(c *store.Config) *bool { return &c.Player.BackgroundAudioOnly })
				})

			case 3:
				group("画面手势", func() {
					toggle("单击画面切换播放/暂停", "仅在视频画面上生效", func(c *store.Config) *bool { return &c.Player.ClickTogglePlay })
					toggle("分区双击（左退10s / 中全屏 / 右进10s）", "按画面宽度三等分", func(c *store.Config) *bool { return &c.Player.DoubleClickZones })
					toggle("画布拖动（左右进退 / 右侧调音量）", "松开后跳转至预览位置", func(c *store.Config) *bool { return &c.Player.DragGestures })
					toggle("画面滚轮调节音量", "每次调节 5%", func(c *store.Config) *bool { return &c.Player.WheelVolume })
				})
				group("播放倍速", func() { a.rateEditor(p) })
			case 4:
				group("", func() { a.accountSettings(p) })
			}
		})
	})
}

func rateLabel(r float64) string {
	v := strconv.FormatFloat(r, 'f', -1, 64)
	if !strings.Contains(v, ".") {
		v += ".0"
	}
	return v + "×"
}

func (a *App) rateEditor(p theme.Palette) {
	input := ui.NewSignal("")
	errText := ui.NewSignal("")
	add := func() {
		r, err := strconv.ParseFloat(strings.TrimSpace(input.Peek()), 64)
		if err != nil || math.IsNaN(r) || r < .25 || r > 5 {
			errText.Set("请输入 0.25 至 5.0 之间的倍速")
			return
		}

		a.change(func(c *store.Config) {
			c.Player.PlaybackRates = store.NormalizeRates(append(slices.Clone(c.Player.PlaybackRates), r))
		})
		input.Set("")
		errText.Set("")
	}
	ui.Column().Style(s.Padding(16), s.Gap(12), s.Width(s.Fill)).Children(func() {
		ui.Row().Style(s.Width(s.Fill)).Children(func() {
			ui.Text("已启用倍速").Style(theme.Body, s.FontWeight(500))
			ui.Spacer()
			ui.Text(func() string { return "长按临时倍速：" + rateLabel(a.cfg.Get().Player.LongPressRate) }).Style(theme.Caption, s.TextColor(p.AccentText), s.Background(p.AccentSoft), s.Radius(theme.RadiusSM), s.Padding(4, 8))
		})
		ui.Row().Style(s.Wrap(true), s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Dynamic(func() {
				cfg := a.cfg.Get().Player
				for _, r := range cfg.PlaybackRates {
					active := cfg.LongPressRate == r
					chip := ui.Row().Style(s.Height(32), s.Padding(0, 8), s.Gap(4), s.Radius(theme.RadiusSM), s.BorderWidth(1), s.BorderColor(p.Hairline), s.TextColor(p.Text))
					if active {
						chip.Style(s.Background(p.AccentSoft), s.BorderColor(p.Accent), s.TextColor(p.AccentText))
					}
					chip.Children(func() {
						ui.ButtonBase().Label(rateLabel(r)).Disabled(r == 1).OnClick(func() { a.change(func(c *store.Config) { c.Player.LongPressRate = r }) }).Style(s.Height(s.Fill), s.Gap(4), s.Cursor(s.CursorPointer), s.Hover(s.TextColor(p.AccentText))).Children(func() {
							if active {
								ui.Icon(w.Zap).Style(s.Size(13))
							}
							ui.Text(rateLabel(r)).Style(theme.Body, theme.Tabular)
						})
						if r != 1 {
							ui.ButtonBase().Label("移除"+rateLabel(r)).OnClick(func() { a.change(func(c *store.Config) { removeRate(c, r) }) }).Style(s.Size(18), s.Radius(theme.RadiusXS), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.Hairline), s.TextColor(p.Danger))).Children(func() { ui.Icon(w.X).Style(s.Size(12)) })
						}
					})
				}
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			ui.TextInput(input).Placeholder("输入倍速，如 2.25").OnSubmit(add).Style(s.Width(168))
			ui.Button("添加").OnClick(add)
			ui.Spacer()
			ui.Button("恢复默认").OnClick(func() {
				a.change(func(c *store.Config) {
					d := store.DefaultConfig().Player
					c.Player.PlaybackRates = d.PlaybackRates
					c.Player.LongPressRate = d.LongPressRate
				})
				input.Set("")
				errText.Set("")
			})
		})
		ui.DynamicOn(errText.Get, func(msg string) {
			if msg != "" {
				ui.Text(msg).Style(theme.Caption, s.TextColor(p.Danger))
			}
		})
		ui.Text("点击倍速标签可将其设为长按倍速 · 点击 × 移除档位（1.0× 为基准不可删除）").Style(theme.Caption, s.TextColor(p.TextMuted))
	})
}

func removeRate(c *store.Config, r float64) {
	rates := slices.Clone(c.Player.PlaybackRates)
	i := slices.Index(rates, r)
	if i < 0 || r == 1 {
		return
	}
	rates = slices.Delete(rates, i, i+1)
	c.Player.PlaybackRates = rates
	if c.Player.LongPressRate != r {
		return
	}
	best, distance := 2.0, math.Inf(1)
	for _, v := range rates {
		if d := math.Abs(v - r); v > 1 && d < distance {
			best, distance = v, d
		}
	}
	c.Player.LongPressRate = best
}
