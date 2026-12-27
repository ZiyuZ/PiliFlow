package app

import (
	"math"
	"regexp"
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

var modes = []string{"adaptive", "squeeze", "overlay"}
var modeNames = []string{"自适应", "挤压", "覆盖"}

var settingsPages = []section{
	{"外观", w.Sun}, {"浏览与标签", w.Compass}, {"播放与画质", w.Play}, {"交互与快捷键", w.Zap}, {"弹幕", w.MessageSquare}, {"内容屏蔽", w.Shield}, {"账号与隐私", w.User}, {"第三方服务", w.Plug}, {"数据与诊断", w.Database}, {"关于", w.Info},
}

func (a *App) settings(p theme.Palette) {
	pages := settingsPages
	panel := ui.Row().Style(s.Size(s.Fill))
	size := panel.Size()
	compact := func() bool { return size.Get().Width < 770 }
	panel.Children(func() {
		ui.Column().Style(s.Width(204), s.NoShrink(true), s.When(compact, s.Width(166)), s.Height(s.Fill), s.Background(p.RailBg), s.BorderWidth(0, 1, 0, 0), s.BorderColor(p.Hairline), s.Padding(20, 12), s.Gap(4)).Children(func() {
			ui.Text("设置").Style(theme.PageTitle, s.TextColor(p.Text), s.Padding(0, 12, 16))
			a.settingsSearch(p, func() {
				for i, item := range pages {
					ui.ButtonBase().Label(item.title).OnClick(func() { a.settingsPage.Set(i); a.scroll[tabs.SectionSettings].ScrollTo(0, 0) }).Style(theme.HoverMotion(), s.Width(s.Fill), s.Height(38), s.Padding(0, 12), s.Gap(10), s.Justify(s.Start), s.Radius(theme.RadiusSM), s.TextColor(p.TextSecondary), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.TabHoverBg)), s.When(func() bool { return a.settingsPage.Get() == i }, s.Background(p.AccentSoft), s.TextColor(p.AccentText))).Children(func() {
						if i == len(pages)-1 {
							a.updateDot(p, 15, 14)
						}
						ui.Icon(item.icon).Style(s.Size(17))
						ui.Text(item.title).Style(theme.Body, s.FontWeight(500))
					})
				}
			})
		})
		ui.ScrollView().TrackScroll(a.scroll[tabs.SectionSettings]).Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.Padding(24, 32), s.When(compact, s.Padding(20, 16))).Children(func() {
			a.settingsContent(p, pages)
		})
	})
}

// A dependent setting takes no space when hidden. Animate only changes
// made on this page, so opening Settings never shifts the initial layout.
func conditionalSettings(visible func() bool, rows func()) {
	initial := ui.Untrack(visible)
	ui.Show(visible, func() {
		first := initial
		initial = false
		if theme.ReduceMotion.Peek() {
			rows()
			return
		}
		chunk := ui.Column().Style(s.Width(s.Fill), s.Exit(s.Collapse(true), s.Opacity(0)), ui.Animate(ui.Untrack(theme.TransitionSettings)))
		if !first {
			chunk.Style(s.Enter(s.Collapse(true), s.Opacity(0)))
		}
		chunk.Children(rows)
	})
}

func (a *App) settingsContent(p theme.Palette, pages []section) {

	group := func(name string, rows func()) { el := w.SettingsGroup(p, name, rows); a.markSetting(el, name, true) }
	toggle := a.settingsToggle
	segments := func(names, values []string, field func(*store.Config) *string, disabled bool, override string) {
		slot := 74
		for _, name := range names {
			width := 24
			for _, r := range name {
				if r < 128 {
					width += 8
				} else {
					width += 14
				}
			}
			slot = max(slot, width)
		}
		width := min(420, max(206, len(names)*slot+6))
		w.SegmentedControl(p, names, func() int {
			c := a.cfg.Get()
			value := *field(&c)
			if disabled {
				value = override
			}
			return max(0, slices.Index(values, value))
		}, func(i int) {
			if !disabled {
				a.change(func(c *store.Config) { *field(c) = values[i] })
			}
		}, float32(width))
	}
	choice := func(title, desc string, names, values []string, field func(*store.Config) *string) {
		a.settingRow(title, desc, func() { segments(names, values, field, false, "") })
	}
	managed := func(title, desc string, control func(bool)) {
		ui.DynamicOn(func() bool { return a.cfg.Get().Appearance.LiteMode }, func(disabled bool) {
			a.settingRow(title, desc, func() {
				if disabled {
					w.Badge(p, "已由性能模式接管")
				}
				ui.Row().Disabled(disabled).Children(func() { control(disabled) })
			})
		})
	}
	ui.DynamicOn(a.settingsPage.Get, func(page int) {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(680), s.Gap(14), s.AlignSelf(s.Center), theme.PaneMotion()).Children(func() {
			ui.Text(pages[page].title).Style(s.FontSize(20), s.FontWeight(700), s.TextColor(p.Text))
			switch page {
			case 0:
				group("", func() {
					choice("主题", "影院始终使用深色背景", []string{"跟随系统", "浅色", "深色"}, []string{"system", "light", "dark"}, func(c *store.Config) *string { return &c.Appearance.Theme })
					a.accentSettings(p)
					toggle("性能模式", "关闭玻璃模糊、复杂过渡动效与高开销画面缩放，降低显卡占用", func(c *store.Config) *bool { return &c.Appearance.LiteMode })
					managed("减少动效", "减少位移和缩放，只保留短暂淡入淡出", func(disabled bool) {
						on := ui.NewSignal(disabled || a.cfg.Peek().Appearance.ReduceMotion)
						ui.Watch(func() bool { return a.cfg.Get().Appearance.ReduceMotion }, func(v, _ bool) { on.Set(disabled || v) })
						ui.Switch(on, "").Label("减少动效").OnChange(func() {
							if !disabled {
								a.change(func(c *store.Config) { c.Appearance.ReduceMotion = on.Peek() })
							}
						})
					})
				})
				group("界面材质", func() {
					managed("材质", "应用于右键菜单、下拉列表、弹窗和播放器浮层", func(disabled bool) {
						segments([]string{"玻璃", "磨砂", "纯净"}, []string{"liquid", "frosted", "plain"}, func(c *store.Config) *string { return &c.Player.OverlayMaterial }, disabled, "plain")
					})
					conditionalSettings(theme.Liquid, func() {
						intSlider(a, p, "效果强度", "调整通透感和边缘折射，玻璃配色独立于主题", w.SliderInputOptions{Min: 0, Max: 100, Step: 1, Unit: "%"}, func(c *store.Config) *int { return &c.Player.GlassStrength })
					})
					a.glassPreview(p)
				})
				group("播放器外观", func() {
					a.playerLayoutSettings(p)
					conditionalSettings(func() bool { return !a.cfg.Get().Appearance.LiteMode }, func() {
						toggle("视频环境光", "用视频画面柔化播放器黑边", func(c *store.Config) *bool { return &c.Appearance.AmbientLight })
					})
					choice("抽屉默认模式", "自适应会优先利用画面两侧的黑边", modeNames, modes, func(c *store.Config) *string { return &c.Player.DrawerMode })
					conditionalSettings(func() bool { return a.cfg.Get().Player.DrawerMode == "adaptive" }, func() {
						choice("黑边空间不足时", "挤压会保留完整画面，覆盖会保持画面大小", modeNames[1:], modes[1:], func(c *store.Config) *string { return &c.Player.AdaptiveFallback })
					})
					conditionalSettings(func() bool { return !theme.Liquid() }, func() {
						choice("抽屉外观主题", "独立调整播放器右侧抽屉的配色", []string{"深色", "浅色", "跟随应用"}, []string{"dark", "light", "system"}, func(c *store.Config) *string { return &c.Player.DrawerTheme })
						floatSlider(a, p, "抽屉背景不透明度", "调到 100% 时使用纯色背景", w.SliderInputOptions{Min: 50, Max: 100, Step: 5, Unit: "%"}, 100, func(c *store.Config) *float64 { return &c.Player.DrawerOpacity })
					})
					toggle("鼠标移至右边缘自动呼出抽屉", "移开后自动收起，按 D 可固定", func(c *store.Config) *bool { return &c.Player.DrawerHoverReveal })
					floatSlider(a, p, "控制栏自动隐藏", "播放时鼠标停止移动后的等待时间，设为 0 表示不自动隐藏", w.SliderInputOptions{Max: 15, Step: .5, Decimals: 1, Unit: "秒", ZeroLabel: "不自动隐藏"}, 1, func(c *store.Config) *float64 { return &c.Player.ControlsHideSec })
				})
				group("页面与排版", func() {
					a.homeLayoutSettings(p)
					a.railSettings(p)
					a.settingRow("界面缩放", "调整整个应用的显示比例", func() {
						w.SegmentedControl(p, []string{"85%", "90%", "100%", "110%", "125%", "150%"}, func() int { return scaleIndex(a.cfg.Get().Appearance.UIScale) }, func(i int) { a.setScale(scales[i]) }, 330)
					})
					choice("内容宽度", "控制信息流左右留白，内容始终居中", []string{"铺满", "标准", "窄版", "自定义"}, []string{"full", "standard", "narrow", "custom"}, func(c *store.Config) *string { return &c.Appearance.ContentWidth })
					conditionalSettings(func() bool { return a.cfg.Get().Appearance.ContentWidth == "custom" }, func() {
						intSlider(a, p, "内容最大宽度", "窗口较窄时自动缩小", w.SliderInputOptions{Min: store.MinContentWidth, Max: store.MaxContentWidth, Step: 20, Unit: "px"}, func(c *store.Config) *int { return &c.Appearance.ContentWidthPx })
					})
					choice("视频封面大小", "调整首页、分区、搜索与收藏等列表的封面密度", []string{"紧凑", "标准", "大封面", "自定义"}, []string{"compact", "normal", "large", "custom"}, func(c *store.Config) *string { return &c.Appearance.CardSize })
					conditionalSettings(func() bool { return a.cfg.Get().Appearance.CardSize == "custom" }, func() {
						intSlider(a, p, "封面目标宽度", "按可用宽度自动排成整列，实际宽度略有浮动", w.SliderInputOptions{Min: store.MinCardWidth, Max: store.MaxCardWidth, Step: 10, Unit: "px"}, func(c *store.Config) *int { return &c.Appearance.CardWidthPx })
					})
					choice("动态布局", "控制动态页面的分栏方式", []string{"自动瀑布流", "双列", "单列"}, []string{"auto", "two", "single"}, func(c *store.Config) *string { return &c.Appearance.DynamicLayout })
					choice("动态卡片样式", "三段通栏让视频封面顶到卡片左右边缘", []string{"三段通栏", "内嵌卡片"}, []string{"flush", "inset"}, func(c *store.Config) *string { return &c.Appearance.DynamicCardStyle })
				})
			case 1:
				group("", func() {
					restore := ui.NewSignal(a.cfg.Peek().Navigation.StartupPage == "restore")
					ui.Watch(func() bool { return a.cfg.Get().Navigation.StartupPage == "restore" }, func(v, _ bool) { restore.Set(v) })
					a.settingRow("启动时恢复上次会话", "恢复标签页和观看进度，视频保持暂停。无痕模式不保存标签页。", func() {
						ui.Switch(restore, "").Label("启动时恢复上次会话").OnChange(func() {
							a.change(func(c *store.Config) {
								c.Navigation.StartupPage = "home"
								if restore.Peek() {
									c.Navigation.StartupPage = "restore"
								}
							})
						})
					})
					conditionalSettings(func() bool { return !restore.Get() }, func() {
						settingSelect(a, "启动默认页", "", []string{"首页", "热榜", "动态"}, []string{"home", "hot", "dynamic"}, func(c *store.Config) *string { return &c.Navigation.StartupPage })
					})
					toggle("折叠连续动态", "同一 UP 主在半小时内连续发布的动态只展开第一条，保留阅读分界", func(c *store.Config) *bool { return &c.Navigation.FoldPosts })
					toggle("隐藏已看完的视频", "在首页、动态、投稿和收藏中隐藏已有完整观看进度的视频", func(c *store.Config) *bool { return &c.Navigation.HideCompleted })
					toggle("折叠已屏蔽评论", "保留一行提示，点击可临时展开，关闭时直接隐藏", func(c *store.Config) *bool { return &c.Navigation.FoldFiltered })
					toggle("评论树状显示", "按回复关系排列楼中楼，视频和动态评论均生效", func(c *store.Config) *bool { return &c.Navigation.ThreadedReplies })
					toggle("首页连续观看入口", "在推荐页显示连续观看，用一个标签顺序播放当前推荐", func(c *store.Config) *bool { return &c.Navigation.ContinuousHome })
					toggle("动态视频悬停预览", "停留半秒后静音分段预览", func(c *store.Config) *bool { return &c.Navigation.DynamicPreview })
					toggle("直播悬停预览", "停留半秒后静音预览直播，最多 15 秒", func(c *store.Config) *bool { return &c.Navigation.LivePreview })
					toggle("首页封面悬停预览", "悬停半秒后静音预览，横移鼠标定位片段，移开即停", func(c *store.Config) *bool { return &c.Navigation.HomeCoverPreview })
				})
				group("点击打开新标签行为", func() {
					behavior := func(title string, backgroundFirst bool, field func(*store.Config) *bool) {
						names := []string{"前台打开", "后台打开"}
						if backgroundFirst {
							slices.Reverse(names)
						}
						a.settingRow(title, "", func() {
							w.SegmentedControl(p, names, func() int {
								c := a.cfg.Get()
								if *field(&c) == backgroundFirst {
									return 0
								}
								return 1
							}, func(i int) { a.change(func(c *store.Config) { *field(c) = (i == 0) == backgroundFirst }) }, 206)
						})
					}
					behavior("浏览页点击视频", true, func(c *store.Config) *bool { return &c.Navigation.ClickOpensInBackground })
					behavior("点击 UP 主空间", false, func(c *store.Config) *bool { return &c.Navigation.OpenUserInBackground })
					behavior("点击推荐 / 合集视频", false, func(c *store.Config) *bool { return &c.Navigation.OpenRelatedInBackground })
					choice("后台打开反馈", "视频封面上显示打开结果，无封面时在点击处提示", []string{"自动", "带文字", "仅标签栏"}, []string{"auto", "text", "tabs"}, func(c *store.Config) *string { return &c.Navigation.BackgroundFeedback })
				})
				group("标签页与窗口", func() {
					choice("新标签插入位置", "", []string{"标签栏末尾", "当前标签右侧"}, []string{"end", "right"}, func(c *store.Config) *string { return &c.Navigation.NewTabPosition })
					choice("关闭标签后焦点落到", "", []string{"右侧标签", "左侧标签", "上次活跃"}, []string{"right", "left", "recent"}, func(c *store.Config) *string { return &c.Navigation.CloseFocus })
					toggle("播放时自动隐藏顶栏", "将鼠标移到窗口顶部即可显示标签页", func(c *store.Config) *bool { return &c.Navigation.AutoHideTitleBarInVideo })
					toggle("播放时自动隐藏侧栏", "将鼠标移到窗口左侧即可显示导航", func(c *store.Config) *bool { return &c.Navigation.AutoHideRailInVideo })
					choice("关闭窗口行为", "托盘不可用时直接退出", []string{"直接退出", "最小化到托盘"}, []string{"quit", "tray"}, func(c *store.Config) *string { return &c.Navigation.CloseBehavior })
				})

			case 2:
				group("播放结束后", func() {
					toggle("播完退出全屏", "没有下一项且未单曲循环时退出全屏", func(c *store.Config) *bool { return &c.Player.ExitFullscreen })
					intSlider(a, p, "后台音量", "切到其他页面或最小化后，保留原音量的百分比，画中画除外", w.SliderInputOptions{Min: 0, Max: 100, Step: 5, Unit: "%"}, func(c *store.Config) *int { return &c.Player.BackgroundVolume })
					choice("自动播放下一个视频", "顺序连播会依次播放队列和右侧标签。推荐连播还会在末尾继续播放相关视频。", []string{"关闭", "顺序连播", "推荐连播"}, []string{"off", "queue", "related"}, func(c *store.Config) *string { return &c.Player.AutoPlayNext })
					toggle("播完移出稍后再看", "播放结束时，将已加载的稍后再看列表中的当前视频从 B 站移除", func(c *store.Config) *bool { return &c.Player.AutoRemoveLater })
					toggle("连播时关闭上一页", "关闭后无法后退查看上一条视频的评论", func(c *store.Config) *bool { return &c.Navigation.AutoCloseQueuedTab })
				})
				group("视频源与解码", func() {
					settingSelect(a, "默认清晰度", "选择 B 站视频源的优先清晰度", []string{"最高画质", "4K", "1080P60", "1080P 高码", "1080P", "720P"}, []int{0, 120, 116, 112, 80, 64}, func(c *store.Config) *int { return &c.Player.PreferredQuality })
					choice("偏好视频编码", "视频源可用时优先选择此编码", []string{"自动", "HEVC", "AVC", "AV1"}, []string{"auto", "hevc", "avc", "av1"}, func(c *store.Config) *string { return &c.Player.PreferredCodec })
					choice("硬件解码", "自动模式优先使用显卡解码", []string{"自动", "关闭（软解）"}, []string{"auto", "no"}, func(c *store.Config) *string { return &c.Player.HardwareDecode })
					managed("标签页保活数量", "切换视频时保留近期播放实例，后台闲置 3 分钟后释放", func(disabled bool) {
						w.SegmentedControl(p, []string{"1", "2", "3", "4", "5"}, func() int { return effectiveKeepAlive(a.cfg.Get()) - 1 }, func(i int) {
							if !disabled {
								a.change(func(c *store.Config) { c.Player.KeepAliveTabs = i + 1 })
							}
						}, 210)
					})
					managed("画面渲染质量", "调整本地画面缩放和去色带效果，不改变视频源清晰度", func(disabled bool) {
						segments([]string{"性能", "均衡", "高质"}, []string{"lite", "standard", "high"}, func(c *store.Config) *string { return &c.Player.RenderQuality }, disabled, "lite")
					})
				})
				group("播放倍速", func() {
					toggle("记忆播放倍速", "下次打开视频或重启时沿用上次选择的倍速", func(c *store.Config) *bool { return &c.Player.RememberRate })
					a.settingRow("长按临时倍速", "松开后恢复原倍速", func() {
						ui.Dynamic(func() {
							cfg := a.cfg.Get().Player
							labels := make([]string, len(cfg.PlaybackRates))
							for i, r := range cfg.PlaybackRates {
								labels[i] = rateLabel(r)
							}
							selected := ui.NewSignal(rateLabel(cfg.LongPressRate))
							w.Select(selected, labels).Label("长按临时倍速").Style(s.Width(122)).OnChange(func() {
								rates := a.cfg.Peek().Player.PlaybackRates
								if i := slices.IndexFunc(rates, func(r float64) bool { return rateLabel(r) == selected.Peek() }); i >= 0 {
									a.change(func(c *store.Config) { c.Player.LongPressRate = rates[i] })
								}
							})
						})
					})
					a.rateEditor(p)
					a.rateRules(p)
				})
				group("音轨与进度条", func() {
					choice("偏好音轨", "下次加载时生效，缺少所选音轨时优先使用标准音轨", []string{"标准", "杜比", "Hi-Res 无损"}, []string{"standard", "dolby", "flac"}, func(c *store.Config) *string { return &c.Player.PreferredAudio })
					toggle("进度条缩略图", "悬停时预览对应画面", func(c *store.Config) *bool { return &c.Player.TimelineShots })
					toggle("高能进度条", "在进度条上方显示视频热度曲线", func(c *store.Config) *bool { return &c.Player.TimelineHeat })
				})

				group("画面调节与均衡器", func() {
					toggle("自动响度均衡", "减小不同视频间的音量差异，会增加音频处理开销", func(c *store.Config) *bool { return &c.Player.NormalizeAudio })
					for i, name := range []string{"亮度", "对比度", "饱和度", "锐化", "低音 · 120 Hz", "中音 · 1 kHz", "高音 · 8 kHz"} {
						opts := w.SliderInputOptions{Min: -100, Max: 100, Step: 1}
						if i == 3 {
							opts.Min = 0
						}
						if i >= 4 {
							opts.Min = -12
							opts.Max = 12
							opts.Unit = " dB"
						}
						intSlider(a, p, name, "", opts, func(c *store.Config) *int { return &c.Player.Tuning[i] })
					}
					a.settingRow("恢复原始画面和声音", "", func() {
						ui.Button("重置").OnClick(func() {
							a.change(func(c *store.Config) { c.Player.Tuning = [7]int{}; c.Player.NormalizeAudio = false })
						})
					})
				})
				group("播放策略", func() {

					settingSelect(a, "画面比例", "", aspectNames, aspectModes, func(c *store.Config) *string { return &c.Player.AspectMode })

					toggle("自动续播上次观看进度", "自动跳转到云端或本地上次观看位置", func(c *store.Config) *bool { return &c.Player.AutoResume })
					toggle("后台标签保持音频播放", "返回浏览页时继续播放声音，暂停视频解码", func(c *store.Config) *bool { return &c.Player.BackgroundAudioOnly })
				})
				group("字幕", func() {
					choice("自动字幕偏好", "", []string{"关闭", "优先人工字幕", "自动含 AI"}, []string{"off", "prefer_human", "auto"}, func(c *store.Config) *string { return &c.Player.SubtitlePref })
					intSlider(a, p, "字幕字号", "", w.SliderInputOptions{Min: 12, Max: 36, Step: 1, Unit: "px"}, func(c *store.Config) *int { return &c.Player.SubtitleFontSize })
					floatSlider(a, p, "字幕背景不透明度", "", w.SliderInputOptions{Max: 100, Step: 1, Unit: "%"}, 100, func(c *store.Config) *float64 { return &c.Player.SubtitleBgOpacity })
					intSlider(a, p, "字幕底边距", "", w.SliderInputOptions{Min: 12, Max: 160, Step: 1, Unit: "px"}, func(c *store.Config) *int { return &c.Player.SubtitleBottomPx })
				})
			case 3:

				group("画面手势与步进", func() {
					intSlider(a, p, "快进 / 快退步进", "用于方向键和分区双击", w.SliderInputOptions{Min: 1, Max: 60, Step: 1, Unit: "秒"}, func(c *store.Config) *int { return &c.Player.SeekStepSec })
					intSlider(a, p, "滚轮音量步进", "用于滚轮和上下方向键", w.SliderInputOptions{Min: 1, Max: 20, Step: 1, Unit: "%"}, func(c *store.Config) *int { return &c.Player.VolumeStepPct })
					toggle("单击画面切换播放/暂停", "仅在视频画面上生效", func(c *store.Config) *bool { return &c.Player.ClickTogglePlay })
					toggle("分区双击（左退 / 中全屏 / 右进）", "按画面宽度三等分", func(c *store.Config) *bool { return &c.Player.DoubleClickZones })
					toggle("画布拖动（左右进退 / 右侧调音量）", "松开后跳转至预览位置", func(c *store.Config) *bool { return &c.Player.DragGestures })
					toggle("画面滚轮调节音量", "按所选音量步进调节", func(c *store.Config) *bool { return &c.Player.WheelVolume })
				})
				group("自定义播放快捷键", a.shortcutSettings)
				group("全局快捷键速查", func() { globalShortcuts(p) })
			case 4:
				group("显示", func() {
					a.settingRow("弹幕预设", "一次调整字号、透明度、区域和密度，可继续微调", func() {
						ui.Row().Style(s.Gap(6)).Children(func() {
							for _, label := range []string{"清爽", "标准", "热闹"} {
								ui.Button(label).OnClick(func() {
									a.change(func(c *store.Config) {
										d := &c.Player
										switch label {
										case "清爽":
											d.DanmakuFontSize, d.DanmakuOpacity, d.DanmakuArea, d.DanmakuDensity = 19, .76, .30, 24
										case "热闹":
											d.DanmakuFontSize, d.DanmakuOpacity, d.DanmakuArea, d.DanmakuDensity = 24, 1, .85, 0
										default:
											ref := store.DefaultConfig().Player
											d.DanmakuFontSize, d.DanmakuOpacity, d.DanmakuArea, d.DanmakuDensity = ref.DanmakuFontSize, ref.DanmakuOpacity, ref.DanmakuArea, ref.DanmakuDensity
										}
									})
								})
							}
						})
					})
					toggle("开启弹幕", "在视频上显示弹幕", func(c *store.Config) *bool { return &c.Player.DanmakuEnabled })
					floatSlider(a, p, "弹幕不透明度", "调整弹幕文字的可见度", w.SliderInputOptions{Min: 10, Max: 100, Step: 1, Unit: "%"}, 100, func(c *store.Config) *float64 { return &c.Player.DanmakuOpacity })
					intSlider(a, p, "字号", "弹幕文字大小", w.SliderInputOptions{Min: 12, Max: 48, Step: 1, Unit: "px"}, func(c *store.Config) *int { return &c.Player.DanmakuFontSize })
					toggle("粗体", "加粗弹幕文字", func(c *store.Config) *bool { return &c.Player.DanmakuBold })
					choice("文字效果", "增强同时使用细描边和柔影，可右键播放画面切换对比", danmakuEffectNames, danmakuEffects, func(c *store.Config) *string { return &c.Player.DanmakuEffect })
					floatSlider(a, p, "滚动速度", "窗口和全屏保持相同速度，长短弹幕同速滚动", w.SliderInputOptions{Min: .5, Max: 2.5, Step: .1, Decimals: 2, Unit: "×"}, 1, func(c *store.Config) *float64 { return &c.Player.DanmakuSpeedScale })
					floatSlider(a, p, "显示区域", "占视频画面高度的比例", w.SliderInputOptions{Min: 10, Max: 100, Step: 5, Unit: "%"}, 100, func(c *store.Config) *float64 { return &c.Player.DanmakuArea })
					a.settingRow("同屏密度上限", "0 表示不限，开启后最少 10 条", func() {
						w.SliderInput(p, w.SliderInputOptions{Label: "同屏密度上限", Min: 0, Max: 100, Step: 5, Unit: "条", ZeroLabel: "不限", Value: func() float64 { return float64(a.cfg.Get().Player.DanmakuDensity) }, OnChange: func(v float64) {
							a.change(func(c *store.Config) {
								if v > 0 && v < 10 {
									if c.Player.DanmakuDensity == 0 {
										v = 10
									} else {
										v = 0
									}
								}
								c.Player.DanmakuDensity = int(v)
							})
						}})
					})
				})
				group("智能合并与空降（Pakku 引擎）", func() {
					toggle("合并重复弹幕", "将相近时间内的重复或近似弹幕合并为 ×N", func(c *store.Config) *bool { return &c.Player.DanmakuMerge })
					conditionalSettings(func() bool { return a.cfg.Get().Player.DanmakuMerge }, func() {
						intSlider(a, p, "合并时间窗口", "在此时间范围内合并相似弹幕", w.SliderInputOptions{Min: 5, Max: 120, Step: 5, Unit: "秒"}, func(c *store.Config) *int { return &c.Player.DanmakuMergeWindowSec })
						toggle("合并弹幕按热度适度放大", "重复次数越多，字号越大", func(c *store.Config) *bool { return &c.Player.DanmakuEnlargeMerged })
					})
					toggle("弹幕语义空降提示", "本地分析弹幕与高赞评论中的空降坐标，无需外部服务", func(c *store.Config) *bool { return &c.Player.DanmakuAirdrop })
				})
				group("屏蔽规则", func() {
					toggle("避让字幕", "为画面底部和已开启的字幕预留空间", func(c *store.Config) *bool { return &c.Player.DanmakuAvoidSubs })
					toggle("使用云端屏蔽规则", "登录后读取哔哩哔哩账号的弹幕规则，与本地规则一起使用", func(c *store.Config) *bool { return &c.Player.DanmakuCloud })
					conditionalSettings(func() bool { return a.cfg.Get().Player.DanmakuCloud && a.auth.Get().IsSignedIn() }, func() {
						ui.Button("刷新云端屏蔽规则").OnClick(a.refreshCloudRules)
					})
					toggle("屏蔽顶部弹幕", "隐藏顶部固定弹幕", func(c *store.Config) *bool { return &c.Player.DanmakuBlockTop })
					toggle("屏蔽底部弹幕", "隐藏底部固定弹幕", func(c *store.Config) *bool { return &c.Player.DanmakuBlockBottom })
					toggle("屏蔽滚动弹幕", "隐藏横向移动的弹幕", func(c *store.Config) *bool { return &c.Player.DanmakuBlockScroll })
					a.danmakuRuleEditor(p, "关键词屏蔽", false)
					a.danmakuRuleEditor(p, "正则屏蔽", true)
					a.settingRow("已屏蔽发送者", "按发送者哈希屏蔽弹幕", func() {
						count := func() int { return len(a.cfg.Get().Player.DanmakuBlockUsers) }
						ui.Text(func() string { return strconv.Itoa(count()) + " 人" }).Style(theme.Caption, s.TextColor(p.TextMuted))
						ui.Button("清空").Disabled(func() bool { return count() == 0 }).OnClick(func() { a.change(func(c *store.Config) { c.Player.DanmakuBlockUsers = nil }) })
					})
				})
			case 5:
				a.filterSettings(p, group)
			case 6:
				group("", func() { a.accountSettings(p) })
				group("隐私与历史", func() {
					toggle("无痕模式", "不记录观看与搜索历史，不上报播放进度", func(c *store.Config) *bool { return &c.Player.Incognito })
					conditionalSettings(func() bool { return !a.cfg.Get().Player.Incognito }, func() {
						toggle("上报观看历史", "关闭后不向 B 站上报播放进度", func(c *store.Config) *bool { return &c.Player.ReportHistory })
					})
				})
			case 7:
				group("社区空降助手", func() { a.communitySettings(p) })
				group("Bangumi 番组计划", func() { a.bangumiSettings(p) })
			case 8:
				a.dataSettings(p, group)
			case 9:
				a.aboutPage(p, group)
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
		ui.Text("常用倍速档位").Style(theme.Body, s.FontWeight(500))
		ui.Row().Style(s.Wrap(true), s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Dynamic(func() {
				cfg := a.cfg.Get().Player
				for _, r := range cfg.PlaybackRates {
					var remove func()
					if r != 1 {
						remove = func() { a.change(func(c *store.Config) { removeRate(c, r) }) }
					}
					w.RemovableChip(p, rateLabel(r), "移除"+rateLabel(r), nil, remove)
				}
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			ui.TextInput(input).Placeholder("输入倍速，如 2.25").OnSubmit(add).Label("新增倍速档位").Style(s.Width(144))
			w.ActionButton(ui.Button(""), w.Plus, "添加").OnClick(add)
			ui.Spacer()
			w.ActionButton(ui.Button(""), w.RotateCcw, "恢复默认").OnClick(func() {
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
	best, distance := 1.0, math.Inf(1)
	for _, v := range rates {
		if d := math.Abs(v - r); v > 1 && d < distance {
			best, distance = v, d
		}
	}
	c.Player.LongPressRate = best
}

func settingSelect[T comparable](a *App, title, desc string, names []string, values []T, field func(*store.Config) *T) {
	a.settingRow(title, desc, func() {
		cfg := a.cfg.Peek()
		selected := ui.NewSignal(names[max(0, slices.Index(values, *field(&cfg)))])
		ui.Watch(func() T { c := a.cfg.Get(); return *field(&c) }, func(v, _ T) { selected.Set(names[max(0, slices.Index(values, v))]) })
		w.Select(selected, names).Label(title).Style(s.Width(158)).OnChange(func() {
			if i := slices.Index(names, selected.Peek()); i >= 0 {
				a.change(func(c *store.Config) { *field(c) = values[i] })
			}
		})
	})
}

func intSlider(a *App, p theme.Palette, title, desc string, opts w.SliderInputOptions, field func(*store.Config) *int) {
	opts.Label = title
	opts.Value = func() float64 { c := a.cfg.Get(); return float64(*field(&c)) }
	opts.OnChange = func(v float64) { a.change(func(c *store.Config) { *field(c) = int(math.Round(v)) }) }
	a.settingRow(title, desc, func() { w.SliderInput(p, opts) })
}

func floatSlider(a *App, p theme.Palette, title, desc string, opts w.SliderInputOptions, factor float64, field func(*store.Config) *float64) {
	opts.Label = title
	opts.Value = func() float64 { c := a.cfg.Get(); return *field(&c) * factor }
	opts.OnChange = func(v float64) { a.change(func(c *store.Config) { *field(c) = v / factor }) }
	a.settingRow(title, desc, func() { w.SliderInput(p, opts) })
}

func (a *App) accentSettings(p theme.Palette) {
	ui.Column().Style(s.Padding(10, 16), s.Gap(10), s.Width(s.Fill)).Children(func() {
		ui.Text("主题强调色").Style(theme.Body, s.FontWeight(500))
		ui.Row().Style(s.Width(s.Fill), s.Gap(7), s.Wrap(true)).Children(func() {
			for _, opt := range []struct{ key, name string }{{"pink", "珊瑚粉"}, {"blue", "冰川蓝"}, {"green", "翠绿"}, {"amber", "琥珀金"}, {"system", "跟随系统"}} {
				dot := theme.AccentColorFor(opt.key, p.Dark, theme.SystemAccent.Peek())
				ui.ButtonBase().Label("强调色 · "+opt.name).OnClick(func() { a.change(func(c *store.Config) { c.Appearance.AccentColor = opt.key }) }).Style(
					theme.TapMotion(), s.Height(32), s.Padding(0, 11), s.Gap(6), s.Radius(theme.RadiusPill), s.BorderWidth(1), s.BorderColor(p.Hairline), s.TextColor(p.TextSecondary), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.TabHoverBg)),
					s.When(func() bool { return theme.AccentChoice.Get() == opt.key }, s.BorderColor(p.Accent), s.Background(p.AccentSoft), s.TextColor(p.AccentText))).Children(func() {
					ui.Box().Style(s.Size(15), s.Radius(theme.RadiusPill), s.Background(dot), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Show(func() bool { return theme.AccentChoice.Get() == opt.key }, func() { ui.Icon(w.Check).Style(s.Size(12), s.TextColor(p.OnAccent)) })
					})
					ui.Text(opt.name).Style(theme.Caption, s.FontWeight(500))
				})
			}
		})
	})
}

func (a *App) blockSender(hash string) {
	if hash == "" || slices.Contains(a.cfg.Peek().Player.DanmakuBlockUsers, hash) {
		return
	}
	a.change(func(c *store.Config) {
		c.Player.DanmakuBlockUsers = append(slices.Clip(c.Player.DanmakuBlockUsers), hash)
	})
	if a.toast != nil {
		a.toast("已屏蔽该发送者的弹幕")
	}
}

func danmakuRules(c *store.Config, regex bool) *[]string {
	if regex {
		return &c.Player.DanmakuBlockRegex
	}
	return &c.Player.DanmakuBlockKeywords
}

func (a *App) addDanmakuRule(value string, regex bool) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	if regex {
		if _, err := regexp.Compile(value); err != nil {
			return err
		}
	}
	a.change(func(c *store.Config) {
		rules := danmakuRules(c, regex)
		if !slices.Contains(*rules, value) {
			*rules = append(slices.Clip(*rules), value)
		}
	})
	return nil
}

func (a *App) danmakuRuleEditor(p theme.Palette, title string, regex bool) {
	w.TagRuleEditor(p, title, "", func() []string { cfg := a.cfg.Get(); return *danmakuRules(&cfg, regex) }, func(v string) string { return v }, func(v string) string {
		if err := a.addDanmakuRule(v, regex); err != nil {
			return "正则表达式无效 · " + err.Error()
		}
		return ""
	}, func(value *string) {
		a.change(func(c *store.Config) {
			rules := danmakuRules(c, regex)
			if value == nil {
				*rules = nil
				return
			}
			*rules = slices.DeleteFunc(slices.Clone(*rules), func(v string) bool { return v == *value })
		})
	})
}

func (a *App) settingsToggle(title, desc string, field func(*store.Config) *bool) {
	a.settingRow(title, desc, func() {
		cfg := a.cfg.Peek()
		on := ui.NewSignal(*field(&cfg))
		ui.Watch(func() bool { c := a.cfg.Get(); return *field(&c) }, func(v, _ bool) { on.Set(v) })
		ui.Switch(on, "").Label(title).OnChange(func() { a.change(func(c *store.Config) { *field(c) = on.Peek() }) })
	})
}
