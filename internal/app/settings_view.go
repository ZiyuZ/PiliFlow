package app

import (
	"slices"

	"github.com/ZiyuZ/PiliFlow/internal/store"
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
		group("外观", func() {
			choice("主题", "影院始终使用深色背景", []string{"跟随系统", "浅色", "深色"}, []string{"system", "light", "dark"}, func(c *store.Config) *string { return &c.Appearance.Theme })
			toggle("减少动效", "减少位移和缩放，只保留短暂淡入淡出", func(c *store.Config) *bool { return &c.Appearance.ReduceMotion })
		})
		group("浏览与导航", func() {
			toggle("单击视频时在后台打开", "保留当前浏览位置，中键始终在后台打开", func(c *store.Config) *bool { return &c.Navigation.ClickOpensInBackground })
			toggle("播放时自动隐藏顶栏", "将鼠标移到窗口顶部即可显示标签页", func(c *store.Config) *bool { return &c.Navigation.AutoHideTitleBarInVideo })
			toggle("播放时自动隐藏侧栏", "将鼠标移到窗口左侧即可显示导航", func(c *store.Config) *bool { return &c.Navigation.AutoHideRailInVideo })
		})
		group("播放与抽屉", func() {
			choice("抽屉默认模式", "自适应会优先利用画面两侧的黑边", modeNames, modes, func(c *store.Config) *string { return &c.Player.DrawerMode })
			choice("黑边空间不足时", "挤压会保留完整画面，覆盖会保持画面大小", modeNames[1:], modes[1:], func(c *store.Config) *string { return &c.Player.AdaptiveFallback })
			choice("浮层材质", "用于播放控制栏、信息卡和覆盖式抽屉", materialNames, materials, func(c *store.Config) *string { return &c.Player.OverlayMaterial })
			choice("播完自动连播", "先播队列和后续标签，连播推荐会在末尾继续播放", []string{"连播队列", "连播推荐", "停止"}, []string{"queue", "related", "off"}, func(c *store.Config) *string { return &c.Player.AutoPlayNext })
			toggle("后台标签保持音频播放", "返回浏览页时停止渲染画面，仅继续播放声音", func(c *store.Config) *bool { return &c.Player.BackgroundAudioOnly })
		})
	})
}
