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
	group := func(name string, rows func()) {
		ui.Text(name).Style(theme.SectionTitle, s.TextColor(p.Text))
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
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(860), s.Gap(14), s.AlignSelf(s.Center)).Children(func() {
		w.SegmentedAuto(p, a.settingsPage, []string{"外观", "浏览与导航", "播放与抽屉", "交互与倍速"}).Label("设置分类").OnChange(func() { a.scroll[tabs.SectionSettings].ScrollTo(0, 0) })
		ui.DynamicOn(a.settingsPage.Get, func(page int) {
			switch page {
			case 0:
				group("外观", func() {
					choice("主题", "影院始终使用深色背景", []string{"跟随系统", "浅色", "深色"}, []string{"system", "light", "dark"}, func(c *store.Config) *string { return &c.Appearance.Theme })
					toggle("减少动效", "减少位移和缩放，只保留短暂淡入淡出", func(c *store.Config) *bool { return &c.Appearance.ReduceMotion })
				})
			case 1:
				group("浏览与导航", func() {
					toggle("单击视频时在后台打开", "保留当前浏览位置，中键始终在后台打开", func(c *store.Config) *bool { return &c.Navigation.ClickOpensInBackground })
					toggle("播放时自动隐藏顶栏", "将鼠标移到窗口顶部即可显示标签页", func(c *store.Config) *bool { return &c.Navigation.AutoHideTitleBarInVideo })
					toggle("播放时自动隐藏侧栏", "将鼠标移到窗口左侧即可显示导航", func(c *store.Config) *bool { return &c.Navigation.AutoHideRailInVideo })
				})
			case 2:
				group("播放与抽屉", func() {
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
					w.SettingsRow("长按临时倍速", "长按 350 毫秒，松开恢复", func() {
						rates := []float64{1.5, 2, 2.5, 3}
						w.SegmentedControl(p, []string{"1.5×", "2.0×", "2.5×", "3.0×"}, func() int { return slices.Index(rates, a.cfg.Get().Player.LongPressRate) }, func(i int) { a.change(func(c *store.Config) { c.Player.LongPressRate = rates[i] }) }, 280)
					})
				})
				group("常用倍速档位", func() { a.rateEditor(p) })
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
		if err != nil || math.IsNaN(r) || math.IsInf(r, 0) {
			errText.Set("请填写有效数字")
			return
		}
		r = min(5, max(.25, r))
		a.change(func(c *store.Config) {
			c.Player.PlaybackRates = store.NormalizeRates(append(slices.Clone(c.Player.PlaybackRates), r))
		})
		input.Set("")
		errText.Set("")
	}
	ui.Column().Style(s.Padding(16), s.Gap(12), s.Width(s.Fill)).Children(func() {
		ui.Row().Style(s.Wrap(true), s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.Dynamic(func() {
				enabled := a.cfg.Get().Player.PlaybackRates
				for _, r := range store.NormalizeRates(append([]float64{.5, .75, 1, 1.25, 1.5, 1.75, 2, 2.5, 3}, enabled...)) {
					on := slices.Contains(enabled, r)
					btn := ui.Button(rateLabel(r)).Disabled(r == 1).Style(s.Radius(theme.RadiusPill))
					if on {
						btn.Style(s.Background(p.AccentSoft), s.TextColor(p.AccentText))
					}
					btn.OnClick(func() {
						a.change(func(c *store.Config) {
							rates := slices.Clone(c.Player.PlaybackRates)
							if i := slices.Index(rates, r); i >= 0 {
								rates = slices.Delete(rates, i, i+1)
							} else {
								rates = append(rates, r)
							}
							c.Player.PlaybackRates = store.NormalizeRates(rates)
						})
					})
				}
			})
		})
		ui.Row().Style(s.Gap(10)).Children(func() {
			ui.TextInput(input).Placeholder("0.25 – 5.0").OnSubmit(add).Style(s.Width(132))
			ui.Button("添加").OnClick(add)
			ui.Text("点击可切换档位或移除自定义倍速").Style(theme.Caption, s.TextColor(p.TextMuted))
			ui.Text(errText.Get).Style(theme.Caption, s.TextColor(p.AccentText))
		})
	})
}
