//go:build !release

package dev

import (
	"fmt"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// PreviewView is PiliFlow's development-only component and motion playground.
// Mount it as the content of tabs.SectionDevPreview. The palette provider is
// read inside style bindings, so theme switches and token hot reloads repaint
// live. MyGo's built-in F12 Inspector complements this page.
func PreviewView(p func() theme.Palette) {
	if p == nil {
		p = func() theme.Palette { return theme.Resolve(false) }
	}
	pal := p()

	mainText := func() s.Attr { return s.TextColor(func() s.Color { return p().Text }) }
	mutedText := func() s.Attr { return s.TextColor(func() s.Color { return p().TextMuted }) }
	subdued := func() s.Attr {
		return s.Of(theme.Caption, s.FontWeight(600), s.TextColor(func() s.Color { return p().TextMuted }))
	}
	panel := func() s.Attr {
		return s.Dynamic(func() s.Attr {
			pal := p()
			return s.Of(
				s.Padding(20), s.Gap(14), s.Radius(theme.RadiusLG),
				s.Background(pal.Surface), s.BorderWidth(1), s.BorderColor(pal.Hairline),
				theme.CardShadow,
			)
		})
	}
	divider := func() s.Attr {
		return s.Background(func() s.Color { return p().Hairline })
	}

	ui.ScrollView().Style(
		s.Width(s.Fill), s.Height(s.Fill),
		s.Background(func() s.Color { return p().Bg }),
	).Children(func() {
		ui.Column().Style(
			s.Width(s.Fill), s.MaxWidth(960), s.AlignSelf(s.Center),
			s.Padding(theme.PagePadY+8, theme.PagePadX, 36), s.Gap(22),
		).Children(func() {
			// 1. Top bar: title, theme mode, reduce motion, live token readout.
			ui.Column().Style(s.Gap(6)).Children(func() {
				ui.Text("组件与动效预览").Style(theme.PageTitle, mainText())
				ui.Text("PiliFlow 当前设计系统 · 原生控件 · 三档浮层玻璃 · 抽屉几何 · F12 打开 MyGo Inspector").
					Style(theme.Caption, mutedText())
			})

			ui.Column().Style(panel()).Children(func() {
				ui.Row().Style(s.Wrap(true), s.Gap(22), s.Align(s.Center)).Children(func() {
					ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
						ui.Text("主题模式").Style(subdued())
						w.SegmentedControl(pal, []string{"浅色", "深色", "跟随系统"},
							func() int {
								switch theme.Appearance.Get() {
								case theme.ModeLight:
									return 0
								case theme.ModeDark:
									return 1
								default:
									return 2
								}
							},
							func(i int) {
								switch i {
								case 0:
									theme.Appearance.Set(theme.ModeLight)
								case 1:
									theme.Appearance.Set(theme.ModeDark)
								default:
									theme.Appearance.Set(theme.ModeSystem)
								}
							},
							246,
						).Label("主题模式")
					})
					ui.Switch(theme.ReduceMotion, "减少动效").Style(theme.Body, mainText())
				})
				ui.Text(func() string {
					t := theme.Current.Get()
					mode := "跟随系统"
					switch theme.Appearance.Get() {
					case theme.ModeLight:
						mode = "浅色"
					case theme.ModeDark:
						mode = "深色"
					}
					return fmt.Sprintf("当前 %s  ·  corner_scale ×%.2f  ·  animation_speed ×%.2f  ·  drawer_width %.0f  ·  overlay_opacity %.2f",
						mode, t.CornerScale, t.AnimationSpeed, t.DrawerWidth, t.OverlayOpacity)
				}).Style(theme.Micro, mutedText())
			})

			// 2. Typography hierarchy.
			section(p, "排版与字体层级", "Segoe UI Variable Text / Microsoft YaHei UI · 数字等宽特性 tnum", panel, func() {
				ui.Column().Style(s.Gap(11)).Children(func() {
					typeRows := []struct {
						label, sample string
						style         s.Attr
						muted         bool
						maxW          float32
					}{
						{"页面标题 · PageTitle", "PiliFlow 组件与动效预览", theme.PageTitle, false, 0},
						{"区块标题 · SectionTitle", "继续观看与发现", theme.SectionTitle, false, 0},
						{"卡片标题 · CardTitle", "这是一个最多两行、超出省略的视频卡片标题示例，用来检查字重、行高与省略。", theme.CardTitle, false, 430},
						{"正文 · Body", "跨页面通用正文与设置项说明文字，支持中英文混排。", theme.Body, false, 0},
						{"辅助信息 · Caption", "UP 主 · 播放量 · 更新时间 · 12 分钟前", theme.Caption, true, 0},
						{"微标 · Micro", "04:32 · 1080P · 60 fps", theme.Micro, false, 0},
					}
					for _, row := range typeRows {
						row := row
						ui.Row().Style(s.Align(s.Center), s.Gap(16)).Children(func() {
							ui.Text(row.label).Style(theme.Micro, mutedText(), s.Width(180), s.NoShrink(true))
							attrs := []s.Attr{row.style}
							if row.muted {
								attrs = append(attrs, mutedText())
							} else {
								attrs = append(attrs, mainText())
							}
							if row.maxW > 0 {
								attrs = append(attrs, s.MaxWidth(row.maxW))
							}
							ui.Text(row.sample).Style(attrs...)
						})
					}
					ui.Divider().Style(divider())
					ui.Row().Style(s.Wrap(true), s.Gap(18), s.Align(s.Center)).Children(func() {
						ui.Text("等宽数字 · Mono / Tabular").Style(theme.Micro, mutedText(), s.Width(180), s.NoShrink(true))
						ui.Text("04:12 / 12:30 · 60.00 fps").Style(theme.Mono, mainText())
						ui.Text("04:12 / 12:30 · 60.00 fps").Style(theme.Body, theme.Tabular, mutedText())
					})
				})
			})

			// 3. Core native controls.
			section(p, "核心原生控件一览", "真实 PiliFlow 组件与 MyGo 1.0 原生控件", panel, func() {
				// Buttons & icon button group
				ui.Column().Style(s.Gap(12)).Children(func() {
					ui.Text("按钮与图标按钮").Style(subdued())
					lastAction := ui.NewSignal("点击任意按钮体验悬停与按压动效")
					buttonBase := s.Of(theme.Body, s.FontWeight(500), s.Padding(8, 16), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer))
					ui.Row().Style(s.Wrap(true), s.Gap(12), s.Align(s.Center)).Children(func() {
						ui.PrimaryButton("主要操作").OnClick(func() { lastAction.Set("已触发：主要操作") }).
							Style(buttonBase, s.BorderWidth(0), s.Background(pal.Accent), s.TextColor(pal.OnAccent), s.Hover(s.Background(pal.AccentHover)))
						ui.Button("次要操作").OnClick(func() { lastAction.Set("已触发：次要操作") }).
							Style(buttonBase, s.Background(pal.Surface), s.BorderWidth(1), s.BorderColor(pal.HairlineStrong), s.TextColor(pal.Text), s.Hover(s.Background(pal.SurfaceHover)))
						ui.Button("禁用按钮").Disabled(true).
							Style(buttonBase, s.Background(pal.SurfaceHover), s.BorderWidth(1), s.BorderColor(pal.Hairline), s.TextColor(pal.TextMuted), s.Disabled(s.Opacity(.55)))
						ui.Spacer()
						ui.Row().Style(s.Padding(4), s.Gap(2), s.Radius(theme.RadiusMD), s.Background(pal.RailBg), s.BorderWidth(1), s.BorderColor(pal.Hairline)).Children(func() {
							w.IconButton(w.Play, "播放", func() { lastAction.Set("已触发：播放") })
							w.IconButton(w.Pause, "暂停", func() { lastAction.Set("已触发：暂停") })
							w.IconButton(w.SkipForward, "下一集", func() { lastAction.Set("已触发：下一集") })
							w.IconButton(w.Settings, "设置", func() { lastAction.Set("已触发：设置") })
						})
					})
					ui.Text(lastAction).Style(theme.Caption, mutedText())
				})

				ui.Divider().Style(divider())

				// Native segmented control
				ui.Column().Style(s.Gap(12)).Children(func() {
					ui.Text("分段选择 · ui.Segmented 原生驱动（外 8px / 内 6px 圆角）").Style(subdued())
					seg := ui.NewSignal(0)
					labels := []string{"简介", "评论", "选集", "推荐"}
					ui.Row().Style(s.Wrap(true), s.Gap(16), s.Align(s.Center)).Children(func() {
						w.SegmentedControl(pal, labels, seg.Get, seg.Set, 300).Label("分段示例")
						ui.Text(func() string {
							return "当前分段：" + labels[seg.Get()]
						}).Style(theme.Caption, mutedText())
					})
				})

				ui.Divider().Style(divider())

				// Settings rows: Switch, TextInput, SegmentedControl
				ui.Column().Style(s.Gap(12)).Children(func() {
					ui.Text("设置行 · SettingsRow / Switch / TextInput").Style(subdued())
					autoNext := ui.NewSignal(true)
					query := ui.NewSignal("")
					sortIdx := ui.NewSignal(0)
					ui.Column().Style(
						s.Width(s.Fill), s.Radius(theme.RadiusMD),
						s.Background(pal.Surface), s.BorderWidth(1), s.BorderColor(pal.Hairline),
					).Children(func() {
						w.SettingsRow("自动连播", "播放结束后自动播放队列中的下一个视频", func() {
							ui.Switch(autoNext, "").Label("自动连播")
						})
						ui.Divider().Style(divider())
						w.SettingsRow("搜索视频", "输入关键词筛选当前列表", func() {
							ui.TextInput(query).Placeholder("搜索视频、UP 主…").Label("搜索视频").Style(s.Width(220))
						})
						ui.Divider().Style(divider())
						w.SettingsRow("排序方式", "控制列表中视频的排列顺序", func() {
							w.SegmentedControl(pal, []string{"最新", "最热"}, sortIdx.Get, sortIdx.Set, 150).Label("排序方式")
						})
					})
				})

				ui.Divider().Style(divider())

				// Real VideoCard with hover spring & cover art
				ui.Column().Style(s.Gap(12)).Children(func() {
					ui.Text("VideoCard · 悬停上浮弹簧与封面质感").Style(subdued())
					status := ui.NewSignal("单击卡片或中键后台打开")
					cards := []w.Card{
						{
							Title:    "PiliFlow 设计与动效预览示例封面",
							Author:   "PiliFlow Dev",
							Views:    "1.2万",
							Date:     "今天",
							Duration: "04:12",
							Caption:  "M5",
							Art:      demoCover(0),
						},
						{
							Title:    "两行标题省略、时长角标与悬停微浮效果",
							Author:   "PiliFlow Design",
							Views:    "8.6万",
							Date:     "12 分钟前",
							Duration: "12:30",
							Caption:  "GLASS",
							Art:      demoCover(1),
						},
						{
							Title:    "MyGo 1.0 原生组件与影院玻璃材质",
							Author:   "PiliFlow UI",
							Views:    "3.4万",
							Date:     "昨天",
							Duration: "08:06",
							Caption:  "01",
							Art:      demoCover(2),
						},
					}
					ui.Row().Style(s.Wrap(true), s.Gap(18), s.Align(s.Start)).Children(func() {
						for _, c := range cards {
							c := c
							ui.Box().Style(s.Width(226), s.NoShrink(true)).Children(func() {
								w.VideoCard(pal, c, func(background bool) {
									if background {
										status.Set("中键后台打开：" + c.Title)
									} else {
										status.Set("单击打开：" + c.Title)
									}
								})
							})
						}
					})
					ui.Text(status).Style(theme.Caption, mutedText())
				})
			})

			// 4. Three overlay glass materials, live from plugins/glass.
			section(p, "三档浮层玻璃材质", "实时 plugins/glass：通透度、边缘折射与文字清晰度对比", panel, func() {
				stage := ui.Box().Style(
					s.Position(s.Relative), s.Width(s.Fill), s.Radius(theme.RadiusLG), s.Overflow(s.Clip),
					s.BorderWidth(1), s.BorderColor(pal.HairlineStrong),
					ui.GradientFill(ui.LinearGradient{
						Angle: 125,
						Stops: []ui.GradientStop{
							{Color: s.Hex("#10233F"), At: 0},
							{Color: s.Hex("#3A1E4D"), At: .48},
							{Color: s.Hex("#0D3A44"), At: 1},
						},
					}),
				)
				stage.Children(func() {
					// Simulated colorful cinema frame behind the glass panes.
					ui.Box().Style(s.Position(s.Absolute), s.Left(-46), s.Top(-64), s.Size(250), s.Radius(theme.RadiusPill), s.Background(s.Hex("#FB7299").Alpha(.58)))
					ui.Box().Style(s.Position(s.Absolute), s.Right(-36), s.Top(16), s.Size(210), s.Radius(theme.RadiusPill), s.Background(s.Hex("#4DD6E8").Alpha(.52)))
					ui.Box().Style(s.Position(s.Absolute), s.Left(260), s.Bottom(-96), s.Size(290), s.Radius(theme.RadiusPill), s.Background(s.Hex("#FFC857").Alpha(.50)))
					ui.Box().Style(s.Position(s.Absolute), s.Left(430), s.Top(10), s.Size(120), s.Height(64), s.Radius(theme.RadiusMD), s.Background(s.Hex("#7C6CFF").Alpha(.55)))
					ui.Text("CINEMA FRAME · LIVE GLASS").Style(
						theme.Mono, s.Position(s.Absolute), s.Left(20), s.Top(16),
						s.TextColor(s.RGBA(255, 255, 255, .76)),
					)
					ui.Row().Style(s.Wrap(true), s.Gap(14), s.Padding(46, 18, 18, 18), s.Align(s.Stretch)).Children(func() {
						glassPreviewCard(pal, "玻璃",
							"glass.Glass · Clarity 0.45 · Tint rgba(14,16,24,0.38)",
							glass.Glass{Clarity: 0.45, Tint: s.RGBA(14, 16, 24, 0.38)},
							s.Color{})
						glassPreviewCard(pal, "磨砂",
							"glass.Blur · Radius 16 + DrawerOverlaySurface",
							previewFrosted{surface: pal.DrawerOverlaySurface},
							s.Color{})
						glassPreviewCard(pal, "纯净",
							"DrawerOverlaySurface · 无模糊、无边缘折射",
							nil,
							pal.DrawerOverlaySurface)
					})
				})
			})

			// 5. Compact palette & radius ruler.
			section(p, "色彩与圆角标尺", "当前主题的关键表面色与 4 档圆角 Token", panel, func() {
				ui.Column().Style(s.Gap(12)).Children(func() {
					ui.Text("关键色板").Style(subdued())
					swatches := []struct {
						name string
						c    s.Color
					}{
						{"Bg", pal.Bg},
						{"Surface", pal.Surface},
						{"Rail", pal.RailBg},
						{"Accent", pal.Accent},
						{"OnDark Cinema", theme.OnDark.CinemaBg},
					}
					ui.Row().Style(s.Wrap(true), s.Gap(10)).Children(func() {
						for _, sw := range swatches {
							sw := sw
							ui.Column().Style(
								s.Width(142), s.Padding(10), s.Gap(6), s.Radius(theme.RadiusMD),
								s.Background(pal.Surface), s.BorderWidth(1), s.BorderColor(pal.Hairline),
							).Children(func() {
								ui.Box().Style(
									s.Width(s.Fill), s.Height(42), s.Radius(theme.RadiusSM),
									s.Background(sw.c), s.BorderWidth(1), s.BorderColor(pal.HairlineStrong),
								)
								ui.Text(sw.name).Style(theme.Body, s.FontWeight(500), s.TextColor(pal.Text))
								ui.Text(colorHex(sw.c)).Style(theme.Micro, s.TextColor(pal.TextMuted))
							})
						}
					})
				})

				ui.Divider().Style(divider())

				ui.Column().Style(s.Gap(12)).Children(func() {
					ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Text("圆角阶梯").Style(subdued())
						ui.Text(func() string {
							return fmt.Sprintf("CornerScale ×%.2f", theme.Current.Get().CornerScale)
						}).Style(theme.Micro, mutedText())
					})
					ui.Row().Style(s.Wrap(true), s.Gap(16)).Children(func() {
						for _, r := range []struct {
							name string
							base float32
						}{
							{"RadiusXS · 6", theme.RadiusXS},
							{"RadiusSM · 8", theme.RadiusSM},
							{"RadiusMD · 14", theme.RadiusMD},
							{"RadiusLG · 20", theme.RadiusLG},
						} {
							r := r
							ui.Column().Style(s.Gap(6), s.Width(120)).Children(func() {
								ui.Box().Style(
									s.Width(120), s.Height(64),
									s.Background(pal.SurfaceElevated),
									s.BorderWidth(1.5), s.BorderColor(pal.Accent.Alpha(.5)),
									s.Radius(func() float32 { return r.base * theme.Current.Get().CornerScale }),
								)
								ui.Text(r.name).Style(theme.Micro, mainText())
								ui.Text(func() string {
									return fmt.Sprintf("effective %.1f", r.base*theme.Current.Get().CornerScale)
								}).Style(theme.Caption, mutedText())
							})
						}
					})
				})
			})

			// 6. Drawer geometry sandbox.
			section(p, "右侧抽屉几何沙盒", "16:9 / 9:16 · 自适应 / 挤压 / 覆盖 · s.Pose 弹簧过渡", panel, func() {
				drawerSandbox(p)
			})
		})
	})
}

// previewFrosted paints a blur followed by a translucent surface tint, matching
// the app's frosted overlay material.
type previewFrosted struct {
	surface s.Color
}

func (m previewFrosted) PaintMaterial(p *ui.Painter, r ui.Rect, radii [4]float32) {
	glass.Blur{Radius: 16}.PaintMaterial(p, r, radii)
	p.FillRadii(r, radii, m.surface)
}

func glassPreviewCard(pal theme.Palette, name, desc string, mat ui.Material, bg s.Color) {
	el := ui.Column().Style(
		s.Padding(16), s.Gap(8), s.Height(190), s.Grow(1), s.MinWidth(210),
		s.Radius(theme.RadiusLG), s.BorderWidth(1), s.BorderColor(pal.DrawerOverlayBorder),
	)
	if mat != nil {
		el = el.Material(mat)
	}
	if bg.A != 0 {
		el = el.Style(s.Background(bg))
	}
	el.Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Size(10), s.Radius(theme.RadiusPill), s.Background(pal.Accent))
			ui.Text(name).Style(theme.CardTitle, s.TextColor(pal.OverlayText))
		})
		ui.Text(desc).Style(theme.Caption, s.TextColor(pal.OverlayMuted), s.MaxLines(2))
		ui.Spacer()
		ui.Text("04:12 / 12:30").Style(theme.Mono, s.TextColor(pal.OverlayText))
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Grow(1), s.Height(4), s.Radius(2), s.Background(pal.OverlayText.Alpha(.25))).Children(func() {
				ui.Box().Style(s.Width(72), s.Height(4), s.Radius(2), s.Background(pal.OverlayText))
			})
			ui.Text("60.00 fps").Style(theme.Mono, s.TextColor(pal.OverlayMuted))
		})
	})
}

func section(p func() theme.Palette, title, subtitle string, panel func() s.Attr, body func()) {
	ui.Column().Style(s.Gap(12)).Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Text(title).Style(theme.SectionTitle, s.TextColor(func() s.Color { return p().Text }))
			if subtitle != "" {
				ui.Text(subtitle).Style(theme.Caption, s.TextColor(func() s.Color { return p().TextMuted }))
			}
		})
		ui.Column().Style(panel()).Children(body)
	})
}

func colorHex(c s.Color) string {
	if c.A == 255 {
		return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
	}
	return fmt.Sprintf("#%02X%02X%02X%02X", c.R, c.G, c.B, c.A)
}

// miniDrawerGeometry is the resolved layout of the drawer sandbox, in DIPs of
// the miniature stage.
type miniDrawerGeometry struct {
	videoX, videoY, videoW, videoH float32
	drawerX, drawerW               float32
	spareX                         float32
	videoAspect                    float32
	resolved                       string
}

func fitAspect(availW, availH, aspect float32) (w, h float32) {
	if availW <= 0 || availH <= 0 || aspect <= 0 {
		return 0, 0
	}
	if availW/availH > aspect {
		h = availH
		w = h * aspect
	} else {
		w = availW
		h = w / aspect
	}
	return w, h
}

func solveMiniDrawer(stageW, stageH, aspect, drawerW float32, open bool, mode int) miniDrawerGeometry {
	fullW, fullH := fitAspect(stageW, stageH, aspect)
	g := miniDrawerGeometry{
		videoX: (stageW - fullW) / 2, videoY: (stageH - fullH) / 2,
		videoW: fullW, videoH: fullH,
		drawerW: drawerW, spareX: stageW - fullW,
		videoAspect: aspect, resolved: "overlay",
	}
	g.drawerX = stageW
	if !open {
		g.resolved = "closed"
		return g
	}
	place := func(availW float32, label string) {
		w, h := fitAspect(availW, stageH, aspect)
		g.videoW, g.videoH = w, h
		g.videoX, g.videoY = (availW-w)/2, (stageH-h)/2
		g.resolved = label
		g.drawerX = stageW - drawerW
	}
	switch mode {
	case 1: // squeeze
		place(stageW-drawerW, "squeeze")
	case 2: // overlay
		g.resolved = "overlay"
		g.drawerX = stageW - drawerW
	default: // adaptive
		if g.spareX >= drawerW*0.85 {
			reserve := min(drawerW, g.spareX)
			place(stageW-reserve, "adaptive-spare")
		} else {
			place(stageW-drawerW, "adaptive-squeeze")
		}
	}
	return g
}

func drawerSandbox(p func() theme.Palette) {
	pal := p()
	const (
		stageW   float32 = 560
		stageH   float32 = 315
		simW     float32 = 1280 // 560 / 0.4375 mirrors a 1280x720 viewport
		simScale         = stageW / simW
	)
	aspectIdx := ui.NewSignal(0)
	modeIdx := ui.NewSignal(0)
	open := ui.NewSignal(true)
	aspect := func() float32 {
		if aspectIdx.Get() == 1 {
			return 9.0 / 16.0
		}
		return 16.0 / 9.0
	}
	drawerW := func() float32 {
		return float32(theme.Current.Get().DrawerWidth) * simScale
	}
	layout := func() miniDrawerGeometry {
		return solveMiniDrawer(stageW, stageH, aspect(), drawerW(), open.Get(), modeIdx.Get())
	}
	aspectLabel := func() string {
		if aspectIdx.Get() == 1 {
			return "9:16 竖屏"
		}
		return "16:9 横屏"
	}
	resolvedLabel := func(geo miniDrawerGeometry) string {
		switch geo.resolved {
		case "adaptive-spare":
			return "自适应 · 利用黑边（视频不缩放、不遮挡）"
		case "adaptive-squeeze":
			return "自适应 · 黑边不足，降级挤压式"
		case "squeeze":
			return "挤压式 · 视频画布收缩并居中"
		case "overlay":
			return "覆盖式 · 视频保持满画布"
		default:
			return "抽屉已收起"
		}
	}

	ui.Row().Style(s.Wrap(true), s.Gap(22), s.Align(s.Start)).Children(func() {
		// Mini cinema stage
		ui.Box().Style(s.Dynamic(func() s.Attr {
			pal := p()
			return s.Of(
				s.Width(stageW), s.Height(stageH), s.Radius(theme.RadiusLG),
				s.Background(pal.CinemaBg), s.Overflow(s.Clip),
				s.BorderWidth(1), s.BorderColor(pal.HairlineStrong),
				s.Position(s.Relative),
			)
		})).Children(func() {
			// Video surface: pose + size spring synced through TransitionDrawer.
			ui.Box().Style(s.Dynamic(func() s.Attr {
				pal := p()
				geo := layout()
				tr := *theme.TransitionDrawer()
				tr.Size = true
				tr.Colors = true
				return s.Of(
					s.Position(s.Absolute), s.Left(0), s.Top(0),
					s.Width(geo.videoW), s.Height(geo.videoH),
					s.Pose(s.Transform{X: geo.videoX, Y: geo.videoY}),
					s.Align(s.Center), s.Justify(s.Center),
					s.Radius(theme.RadiusMD), s.Overflow(s.Clip),
					s.BorderWidth(1), s.BorderColor(pal.Accent.Alpha(0.38)),
					ui.GradientFill(ui.LinearGradient{
						Angle: 135,
						Stops: []ui.GradientStop{
							{Color: pal.Accent.Alpha(0.55), At: 0},
							{Color: pal.CinemaBg, At: 1},
						},
					}),
					ui.Animate(&tr),
				)
			})).Children(func() {
				ui.Text(func() string {
					geo := layout()
					return fmt.Sprintf("%s\n%.0f × %.0f", aspectLabel(), geo.videoW, geo.videoH)
				}).Style(
					s.FontSize(12), s.FontWeight(600), s.TextAlign(s.Center),
					s.TextColor(func() s.Color { return p().OverlayText }),
				)
			})

			// Right drawer: slides with pose spring.
			ui.Box().Style(s.Dynamic(func() s.Attr {
				pal := p()
				geo := layout()
				tr := *theme.TransitionDrawer()
				return s.Of(
					s.Position(s.Absolute), s.Left(0), s.Top(0),
					s.Width(geo.drawerW), s.Height(stageH),
					s.Pose(s.Transform{X: geo.drawerX}),
					s.ZIndex(2),
					s.Padding(12), s.Gap(9),
					s.Radius(theme.RadiusLG), s.Overflow(s.Clip),
					s.Background(pal.DrawerSurface),
					s.BorderWidth(1), s.BorderColor(pal.DrawerBorder),
					s.Shadow(s.BoxShadow{X: -10, Blur: 28, Color: s.RGBA(0, 0, 0, .38)}),
					ui.Animate(&tr),
				)
			})).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Text("选集").Style(s.FontSize(13), s.FontWeight(700), s.TextColor(func() s.Color { return p().OverlayText }))
					w.IconButton(w.X, "关闭抽屉", func() { open.Set(false) }, s.Size(24), s.TextColor(pal.OverlayText), s.Hover(s.Background(pal.OverlayHover)))
				})
				for i := range 4 {
					i := i
					ui.Row().Style(s.Dynamic(func() s.Attr {
						pal := p()
						bg := s.Transparent
						if i == 1 {
							bg = pal.AccentSoft
						}
						return s.Of(
							s.Padding(6, 7), s.Gap(7), s.Radius(theme.RadiusSM),
							s.Align(s.Center), s.Background(bg),
						)
					})).Children(func() {
						ui.Box().Style(s.Dynamic(func() s.Attr {
							pal := p()
							block := pal.OverlayHover
							if i == 1 {
								block = pal.Accent.Alpha(0.7)
							}
							return s.Of(
								s.Width(30), s.Height(20), s.Radius(theme.RadiusXS),
								s.Background(block),
							)
						}))
						ui.Column().Style(s.Gap(4), s.Grow(1)).Children(func() {
							ui.Box().Style(
								s.Width(s.Fill), s.Height(5), s.Radius(2),
								s.Background(func() s.Color { return p().OverlayText.Alpha(0.55) }),
							)
							ui.Box().Style(
								s.Width(s.Fill), s.Height(5), s.Radius(2),
								s.Background(func() s.Color { return p().OverlayMuted.Alpha(0.45) }),
							)
						})
					})
				}
			})

			// Top-left viewport label.
			ui.Text(func() string {
				geo := layout()
				return fmt.Sprintf("viewport %.0f×%.0f · drawer %.0f", stageW, stageH, geo.drawerW)
			}).Style(
				s.Position(s.Absolute), s.Left(12), s.Top(12), s.ZIndex(3),
				s.Padding(3, 8), s.Radius(theme.RadiusXS),
				s.Background(func() s.Color { return p().BadgeBg }),
				s.FontSize(10.5), s.FontWeight(500),
				s.TextColor(func() s.Color { return p().OverlayText }),
			)
		})

		// Controls + live readout
		ui.Column().Style(s.Width(300), s.Gap(14)).Children(func() {
			ui.Column().Style(s.Gap(7)).Children(func() {
				ui.Text("画面比例").Style(s.FontSize(12), s.FontWeight(600), s.TextColor(func() s.Color { return p().TextMuted }))
				w.SegmentedControl(pal, []string{"16:9", "9:16"}, aspectIdx.Get, aspectIdx.Set, 200).Label("画面比例")
			})
			ui.Column().Style(s.Gap(7)).Children(func() {
				ui.Text("抽屉模式").Style(s.FontSize(12), s.FontWeight(600), s.TextColor(func() s.Color { return p().TextMuted }))
				w.SegmentedControl(pal, []string{"自适应", "挤压", "覆盖"}, modeIdx.Get, modeIdx.Set, 280).Label("抽屉模式")
			})
			ui.Switch(open, "抽屉展开").Style(theme.Body, s.TextColor(func() s.Color { return p().Text }))
			ui.Column().Style(
				s.Gap(4), s.Padding(12), s.Radius(theme.RadiusMD),
				s.Background(func() s.Color { return p().SurfaceElevated }),
				s.BorderWidth(1), s.BorderColor(func() s.Color { return p().Hairline }),
			).Children(func() {
				ui.Text(func() string {
					geo := layout()
					return fmt.Sprintf("resolved  %s", geo.resolved)
				}).Style(theme.Mono, s.TextColor(func() s.Color { return p().Accent }))
				ui.Text(func() string {
					geo := layout()
					return fmt.Sprintf("video     x %.1f  y %.1f  %.1f×%.1f", geo.videoX, geo.videoY, geo.videoW, geo.videoH)
				}).Style(theme.Mono, s.TextColor(func() s.Color { return p().Text }))
				ui.Text(func() string {
					geo := layout()
					return fmt.Sprintf("drawer    x %.1f  w %.1f", geo.drawerX, geo.drawerW)
				}).Style(theme.Mono, s.TextColor(func() s.Color { return p().Text }))
				ui.Text(func() string {
					geo := layout()
					return fmt.Sprintf("spareX    %.1f  (threshold %.1f)", geo.spareX, geo.drawerW*0.85)
				}).Style(theme.Mono, s.TextColor(func() s.Color { return p().TextMuted }))
			})
			ui.Text(func() string {
				return resolvedLabel(layout())
			}).Style(theme.Caption, s.TextColor(func() s.Color { return p().TextMuted }))
		})
	})
}
