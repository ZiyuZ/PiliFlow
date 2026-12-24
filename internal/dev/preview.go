//go:build !release

package dev

import (
	"fmt"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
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

	bg := func() s.Color { return p().Bg }
	mainText := func() s.Attr { return s.TextColor(func() s.Color { return p().Text }) }
	mutedText := func() s.Attr { return s.TextColor(func() s.Color { return p().TextMuted }) }
	subdued := func() s.Attr {
		return s.Of(s.FontSize(12), s.FontWeight(600), s.TextColor(func() s.Color { return p().TextMuted }))
	}
	panel := func() s.Attr {
		return s.Dynamic(func() s.Attr {
			pal := p()
			return s.Of(
				s.Padding(18), s.Gap(14), s.Radius(theme.RadiusLG),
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
		s.Background(func() s.Color { return bg() }),
	).Children(func() {
		ui.Column().Style(
			s.Width(s.Fill), s.MaxWidth(1120), s.AlignSelf(s.Center),
			s.Padding(theme.PagePadY, theme.PagePadX), s.Gap(28),
		).Children(func() {
			// Header
			ui.Column().Style(s.Gap(6)).Children(func() {
				ui.Text("组件与动效预览").Style(theme.PageTitle, mainText())
				ui.Text("Design tokens, typography, palette, spring motion & drawer geometry · F12 打开 MyGo Inspector").
					Style(theme.Caption, mutedText())
			})

			// Theme mode + ReduceMotion + live token readout
			section(p, "主题与动效偏好", "实时驱动 theme.Appearance / theme.ReduceMotion / theme.Current", panel, func() {
				modeIdx := ui.NewSignal(int(theme.Appearance.Peek()))
				ui.Watch(theme.Appearance.Get, func(m theme.Mode, _ theme.Mode) {
					modeIdx.Set(int(m))
				})
				ui.Watch(modeIdx.Get, func(i int, _ int) {
					if i < 0 || i > int(theme.ModeDark) {
						return
					}
					theme.Appearance.Set(theme.Mode(i))
				})

				ui.Row().Style(s.Wrap(true), s.GapX(28), s.GapY(14), s.Align(s.Center)).Children(func() {
					ui.Column().Style(s.Gap(7)).Children(func() {
						ui.Text("主题模式").Style(subdued())
						ui.Segmented(modeIdx, "跟随系统", "浅色", "深色").Label("主题模式").Style(s.Width(260))
					})
					ui.Column().Style(s.Gap(7)).Children(func() {
						ui.Text("动态效果").Style(subdued())
						ui.Switch(theme.ReduceMotion, "减少动态效果 (ReduceMotion)")
					})
				})
				ui.Text(func() string {
					t := theme.Current.Get()
					return fmt.Sprintf("corner_scale ×%.2f  ·  animation_speed ×%.2f  ·  drawer_width %.0f  ·  overlay_opacity %.2f",
						t.CornerScale, t.AnimationSpeed, t.DrawerWidth, t.OverlayOpacity)
				}).Style(theme.Micro, mutedText())
				ui.Text("编辑 .local/dev-tokens.toml 即可热重载以上令牌。").
					Style(theme.Caption, mutedText())
			})

			// Palette swatches
			section(p, "调色板", "由当前主题模式与 token 覆盖实时解析", panel, func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.Text(func() string {
						if p().Dark {
							return "当前：深色"
						}
						return "当前：浅色"
					}).Style(badgeStyle(p, false))
					ui.Text(func() string {
						if theme.Appearance.Get() == theme.ModeSystem {
							return "跟随系统"
						}
						return "手动模式"
					}).Style(badgeStyle(p, true))
				})
				for gi, group := range paletteGroups {
					if gi > 0 {
						ui.Divider().Style(divider())
					}
					ui.Column().Style(s.Gap(10)).Children(func() {
						ui.Text(group.title).Style(subdued())
						ui.Column().Style(
							s.Columns(s.Repeat(4, s.Fr(1))), s.GapX(10), s.GapY(12),
						).Children(func() {
							for _, item := range group.items {
								item := item
								ui.Column().Style(s.Gap(5)).Children(func() {
									ui.Box().Style(
										s.Width(s.Fill), s.Height(44), s.Radius(theme.RadiusSM),
										s.BorderWidth(1),
										s.BorderColor(func() s.Color { return p().HairlineStrong }),
										s.Background(func() s.Color { return item.pick(p()) }),
									)
									ui.Text(item.name).Style(s.FontSize(12), s.FontWeight(500), mainText())
									ui.Text(func() string { return colorHex(item.pick(p())) }).
										Style(theme.Micro, mutedText())
								})
							}
						})
					})
				}
			})

			// Typography & corner radius ruler
			section(p, "字体层级与圆角阶梯", "设计 Token 的实际渲染标尺", panel, func() {
				ui.Column().Style(s.Gap(12)).Children(func() {
					ui.Text("Typography").Style(subdued())
					typeRows := []struct {
						label, sample string
						style         s.Attr
						muted         bool
						maxW          float32
					}{
						{"页面标题 · 24 / 700 / -0.4", "PiliFlow 组件与动效预览", theme.PageTitle, false, 0},
						{"区块标题 · 17 / 600", "继续观看", theme.SectionTitle, false, 0},
						{"视频卡片标题 · 13.5 / 600", "这是一个最多两行、超出省略的视频卡片标题示例，用来检查字重与行高。", theme.CardTitle, false, 430},
						{"正文 · 13 / 400", "跨页面通用正文与设置项说明文字。", theme.Body, false, 0},
						{"辅助信息 · 12 / 400", "UP 主 · 播放量 · 更新时间", theme.Caption, true, 0},
						{"微标 · 11 / 500", "04:32 · 1080P", theme.Micro, false, 0},
					}
					for _, row := range typeRows {
						ui.Row().Style(s.Align(s.Center), s.Gap(16)).Children(func() {
							ui.Text(row.label).Style(theme.Micro, mutedText(), s.Width(190), s.NoShrink(true))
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
				})

				ui.Divider().Style(divider())

				ui.Column().Style(s.Gap(12)).Children(func() {
					ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Text("Corner radius").Style(subdued())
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
							{"RadiusPill · 999", theme.RadiusPill},
						} {
							r := r
							ui.Column().Style(s.Gap(6), s.Width(104)).Children(func() {
								ui.Box().Style(
									s.Width(104), s.Height(56),
									s.Background(func() s.Color { return p().SurfaceElevated }),
									s.BorderWidth(1),
									s.BorderColor(func() s.Color { return p().HairlineStrong }),
									s.Radius(func() float32 {
										if r.base >= theme.RadiusPill {
											return theme.RadiusPill
										}
										return r.base * theme.Current.Get().CornerScale
									}),
								)
								ui.Text(r.name).Style(theme.Micro, mainText())
								ui.Text("radius token").Style(theme.Caption, mutedText())
							})
						}
					})
				})
			})

			// Motion playground
			section(p, "动效实验场", "悬停 / 按压、分段滑块、卡片微浮", panel, func() {
				ui.Column().Style(s.Gap(12)).Children(func() {
					ui.Text("弹簧悬停 / 按压按钮").Style(subdued())
					lastAction := ui.NewSignal("悬停或点击按钮体验 MotionHover / MotionPress")
					ui.Row().Style(s.Wrap(true), s.Gap(12), s.Align(s.Center)).Children(func() {
						ui.Button("主要操作").Style(springButtonStyle(p, true)).
							OnClick(func() { lastAction.Set("已触发：主要操作") })
						ui.Button("次要操作").Style(springButtonStyle(p, false)).
							OnClick(func() { lastAction.Set("已触发：次要操作") })
						ui.Button("+").Label("图标按钮").Tooltip("图标按钮 · 按压缩放 0.90").
							Style(iconButtonStyle(p)).
							OnClick(func() { lastAction.Set("已触发：图标按钮") })
					})
					ui.Text(lastAction).Style(theme.Caption, mutedText())
				})

				ui.Divider().Style(divider())

				ui.Column().Style(s.Gap(12)).Children(func() {
					ui.Text("分段胶囊 · MotionTab Spring(260ms, bounce 0.08)").Style(subdued())
					ui.Row().Style(s.Wrap(true), s.Gap(18), s.Align(s.Center)).Children(func() {
						segmentedPill(p)
					})
				})

				ui.Divider().Style(divider())

				ui.Column().Style(s.Gap(12)).Children(func() {
					ui.Text("卡片悬停微浮 · MotionCard Spring(240ms, bounce 0.08)").Style(subdued())
					hoverCards(p)
				})
			})

			// Drawer geometry sandbox
			section(p, "抽屉几何沙盒", "16:9 / 9:16 · 自适应 / 挤压 / 覆盖 · 实时几何", panel, func() {
				drawerSandbox(p)
			})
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

func badgeStyle(p func() theme.Palette, subtle bool) s.Attr {
	return s.Dynamic(func() s.Attr {
		pal := p()
		if subtle {
			return s.Of(
				s.Padding(3, 9), s.Radius(theme.RadiusPill),
				s.Background(pal.SurfaceHover), s.TextColor(pal.TextMuted),
				s.FontSize(11), s.FontWeight(500),
			)
		}
		return s.Of(
			s.Padding(3, 9), s.Radius(theme.RadiusPill),
			s.Background(pal.AccentSoft), s.TextColor(pal.AccentText),
			s.FontSize(11), s.FontWeight(500),
		)
	})
}

type paletteSwatch struct {
	name string
	pick func(theme.Palette) s.Color
}

type paletteGroup struct {
	title string
	items []paletteSwatch
}

var paletteGroups = []paletteGroup{
	{
		title: "Window surfaces",
		items: []paletteSwatch{
			{"Bg", func(p theme.Palette) s.Color { return p.Bg }},
			{"Surface", func(p theme.Palette) s.Color { return p.Surface }},
			{"SurfaceElevated", func(p theme.Palette) s.Color { return p.SurfaceElevated }},
			{"SurfaceHover", func(p theme.Palette) s.Color { return p.SurfaceHover }},
			{"SurfaceActive", func(p theme.Palette) s.Color { return p.SurfaceActive }},
			{"RailBg", func(p theme.Palette) s.Color { return p.RailBg }},
			{"TitleBarBg", func(p theme.Palette) s.Color { return p.TitleBarBg }},
			{"TabActiveBg", func(p theme.Palette) s.Color { return p.TabActiveBg }},
			{"TabHoverBg", func(p theme.Palette) s.Color { return p.TabHoverBg }},
			{"Hairline", func(p theme.Palette) s.Color { return p.Hairline }},
			{"HairlineStrong", func(p theme.Palette) s.Color { return p.HairlineStrong }},
		},
	},
	{
		title: "Text hierarchy",
		items: []paletteSwatch{
			{"Text", func(p theme.Palette) s.Color { return p.Text }},
			{"TextSecondary", func(p theme.Palette) s.Color { return p.TextSecondary }},
			{"TextMuted", func(p theme.Palette) s.Color { return p.TextMuted }},
			{"TextFaint", func(p theme.Palette) s.Color { return p.TextFaint }},
		},
	},
	{
		title: "Brand Accent",
		items: []paletteSwatch{
			{"Accent", func(p theme.Palette) s.Color { return p.Accent }},
			{"AccentHover", func(p theme.Palette) s.Color { return p.AccentHover }},
			{"AccentSoft", func(p theme.Palette) s.Color { return p.AccentSoft }},
			{"AccentText", func(p theme.Palette) s.Color { return p.AccentText }},
			{"OnAccent", func(p theme.Palette) s.Color { return p.OnAccent }},
			{"Danger", func(p theme.Palette) s.Color { return p.Danger }},
			{"DangerHover", func(p theme.Palette) s.Color { return p.DangerHover }},
		},
	},
	{
		title: "Cinema OnDark surfaces",
		items: []paletteSwatch{
			{"CinemaBg", func(p theme.Palette) s.Color { return p.CinemaBg }},
			{"OverlaySurface", func(p theme.Palette) s.Color { return p.OverlaySurface }},
			{"OverlayBorder", func(p theme.Palette) s.Color { return p.OverlayBorder }},
			{"OverlayText", func(p theme.Palette) s.Color { return p.OverlayText }},
			{"OverlayMuted", func(p theme.Palette) s.Color { return p.OverlayMuted }},
			{"OverlayHover", func(p theme.Palette) s.Color { return p.OverlayHover }},
			{"DrawerSurface", func(p theme.Palette) s.Color { return p.DrawerSurface }},
			{"DrawerBorder", func(p theme.Palette) s.Color { return p.DrawerBorder }},
			{"BadgeBg", func(p theme.Palette) s.Color { return p.BadgeBg }},
		},
	},
}

func colorHex(c s.Color) string {
	if c.A == 255 {
		return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
	}
	return fmt.Sprintf("#%02X%02X%02X%02X", c.R, c.G, c.B, c.A)
}

func springButtonStyle(p func() theme.Palette, primary bool) s.Attr {
	return s.Dynamic(func() s.Attr {
		pal := p()
		tr := *theme.TransitionPress()
		tr.Colors = true
		base, hover, pressed, fg, border := pal.Accent, pal.AccentHover, pal.AccentHover, pal.OnAccent, pal.Accent
		borderW := 0
		if !primary {
			base, hover, pressed, fg, border = pal.SurfaceElevated, pal.SurfaceHover, pal.SurfaceActive, pal.Text, pal.HairlineStrong
			borderW = 1
		}
		return s.Of(
			s.Padding(9, 18), s.Radius(theme.RadiusSM),
			s.Background(base), s.BorderWidth(borderW), s.BorderColor(border),
			s.TextColor(fg), s.Hover(s.Background(hover)),
			s.Pressed(s.Background(pressed), s.Scale(0.96)),
			s.Cursor(s.CursorPointer), ui.Animate(&tr),
		)
	})
}

func iconButtonStyle(p func() theme.Palette) s.Attr {
	return s.Dynamic(func() s.Attr {
		pal := p()
		tr := *theme.TransitionPress()
		tr.Colors = true
		return s.Of(
			s.Width(36), s.Height(36), s.Padding(0), s.Radius(theme.RadiusPill),
			s.Background(pal.SurfaceElevated), s.BorderWidth(1), s.BorderColor(pal.HairlineStrong),
			s.TextColor(pal.Accent), s.FontSize(18), s.FontWeight(600),
			s.Hover(s.Background(pal.AccentSoft)), s.Pressed(s.Scale(0.90), s.Background(pal.AccentSoft)),
			s.Cursor(s.CursorPointer), ui.Animate(&tr),
		)
	})
}

func segmentedPill(p func() theme.Palette) {
	labels := []string{"简介", "选集", "推荐"}
	const segW float32 = 84
	const segH float32 = 32
	selected := ui.NewSignal(0)

	ui.Column().Style(s.Gap(8)).Children(func() {
		ui.Box().Style(s.Dynamic(func() s.Attr {
			pal := p()
			return s.Of(
				s.Width(float32(len(labels))*segW+8), s.Height(segH+8),
				s.Padding(4), s.Radius(theme.RadiusPill),
				s.Background(pal.RailBg), s.BorderWidth(1), s.BorderColor(pal.Hairline),
				s.Position(s.Relative),
			)
		})).Children(func() {
			ui.Box().Style(s.Dynamic(func() s.Attr {
				pal := p()
				tr := *theme.TransitionTab()
				return s.Of(
					s.Position(s.Absolute), s.Left(4), s.Top(4),
					s.Width(segW), s.Height(segH), s.Radius(theme.RadiusPill),
					s.Background(pal.Accent),
					s.X(float32(selected.Get())*segW),
					ui.Animate(&tr),
				)
			}))
			ui.Row().Style(s.Width(float32(len(labels))*segW), s.Height(segH), s.Gap(0)).Children(func() {
				for i, label := range labels {
					i, label := i, label
					ui.Button("").Label(label).Style(s.Dynamic(func() s.Attr {
						return s.Of(
							s.Width(segW), s.Height(segH), s.Padding(0), s.Radius(theme.RadiusPill),
							s.Background(s.Transparent), s.BorderWidth(0),
							s.Hover(s.Background(s.Transparent)), s.Pressed(s.Background(s.Transparent)),
							ui.Animate(theme.TransitionHover()),
						)
					})).Children(func() {
						ui.Text(label).Style(s.Dynamic(func() s.Attr {
							pal := p()
							fg, weight := pal.TextMuted, 500
							if selected.Get() == i {
								fg, weight = pal.OnAccent, 600
							}
							return s.Of(s.FontSize(13), s.FontWeight(weight), s.TextColor(fg))
						}))
					}).OnClick(func() { selected.Set(i) })
				}
			})
		})
		ui.Text(func() string {
			return fmt.Sprintf("当前分段：%s · 点击或方向键切换", labels[selected.Get()])
		}).Style(theme.Caption, s.TextColor(func() s.Color { return p().TextMuted }))
	})
}

func hoverCards(p func() theme.Palette) {
	selected := ui.NewSignal(-1)
	titles := []string{
		"PiliFlow 设计与动效测试封面标题示例",
		"两行省略、时长角标与悬停微浮",
	}
	ui.Row().Style(s.Wrap(true), s.Gap(16), s.Align(s.Start)).Children(func() {
		for i, title := range titles {
			i, title := i, title
			ui.Button("").Label(title).Style(s.Dynamic(func() s.Attr {
				pal := p()
				tr := *theme.TransitionCard()
				border := pal.Hairline
				if selected.Get() == i {
					border = pal.Accent
				}
				return s.Of(
					s.Direction(s.Vertical), s.Align(s.Stretch), s.Justify(s.Start),
					s.Width(218), s.Padding(10), s.Gap(8), s.Radius(theme.RadiusMD),
					s.Background(pal.SurfaceElevated), s.BorderWidth(1), s.BorderColor(border),
					s.Hover(s.Background(pal.SurfaceElevated), s.Y(-2), s.Scale(1.02),
						s.Shadow(s.BoxShadow{Y: 10, Blur: 26, Color: s.RGBA(0, 0, 0, .26)})),
					s.Pressed(s.Background(pal.SurfaceElevated), s.Scale(0.98)),
					s.Cursor(s.CursorPointer), ui.Animate(&tr),
				)
			})).OnClick(func() { selected.Set(i) }).Children(func() {
				ui.Box().Style(
					s.Width(s.Fill), s.AspectRatio(16.0/9.0), s.Radius(theme.RadiusSM),
					s.Overflow(s.Clip), s.Align(s.Center), s.Justify(s.Center),
					s.Dynamic(func() s.Attr {
						pal := p()
						return ui.GradientFill(ui.LinearGradient{
							Angle: 135,
							Stops: []ui.GradientStop{
								{Color: pal.Accent, At: 0},
								{Color: pal.AccentHover, At: 1},
							},
						})
					}),
				).Children(func() {
					ui.Text("▶").Style(s.FontSize(22), s.TextColor(func() s.Color { return p().OnAccent }))
					ui.Text("04:32").Style(
						s.Position(s.Absolute), s.Right(6), s.Bottom(6),
						s.Padding(1, 6), s.Radius(theme.RadiusXS),
						s.Background(func() s.Color { return p().BadgeBg }),
						s.FontSize(11), s.FontWeight(500),
						s.TextColor(func() s.Color { return p().OverlayText }),
					)
				})
				ui.Text(title).Style(theme.CardTitle, s.TextColor(func() s.Color { return p().Text }))
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text("PiliFlow Dev").Style(theme.Caption, s.TextColor(func() s.Color { return p().TextMuted }))
					ui.Text("·").Style(theme.Caption, s.TextColor(func() s.Color { return p().TextFaint }))
					ui.Text("1.2 万播放").Style(theme.Caption, s.TextColor(func() s.Color { return p().TextMuted }))
				})
			})
		}
	})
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
			// Video surface
			ui.Box().Style(s.Dynamic(func() s.Attr {
				pal := p()
				geo := layout()
				tr := *theme.TransitionDrawer()
				tr.Size = true
				tr.Colors = true
				return s.Of(
					s.Position(s.Absolute), s.Left(0), s.Top(0),
					s.Width(geo.videoW), s.Height(geo.videoH),
					s.X(geo.videoX), s.Y(geo.videoY),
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

			// Right drawer
			ui.Box().Style(s.Dynamic(func() s.Attr {
				pal := p()
				geo := layout()
				tr := *theme.TransitionDrawer()
				return s.Of(
					s.Position(s.Absolute), s.Left(0), s.Top(0),
					s.Width(geo.drawerW), s.Height(stageH),
					s.X(geo.drawerX), s.Y(0), s.ZIndex(2),
					s.Padding(12), s.Gap(9),
					s.Background(pal.DrawerSurface),
					s.BorderWidth(1), s.BorderColor(pal.DrawerBorder),
					s.Shadow(s.BoxShadow{X: -10, Blur: 28, Color: s.RGBA(0, 0, 0, .38)}),
					ui.Animate(&tr),
				)
			})).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Text("选集").Style(s.FontSize(13), s.FontWeight(700), s.TextColor(func() s.Color { return p().OverlayText }))
					ui.Text("×").Style(s.FontSize(14), s.TextColor(func() s.Color { return p().OverlayMuted }))
				})
				ui.Row().Style(s.Gap(5)).Children(func() {
					for i, label := range []string{"简介", "选集", "推荐"} {
						i, label := i, label
						ui.Box().Style(s.Dynamic(func() s.Attr {
							pal := p()
							bg, fg := pal.OverlayHover, pal.OverlayMuted
							if i == 1 {
								bg, fg = pal.Accent, pal.OnAccent
							}
							return s.Of(
								s.Padding(3, 8), s.Radius(theme.RadiusPill),
								s.Background(bg), s.FontSize(11), s.FontWeight(600), s.TextColor(fg),
							)
						})).Children(func() { ui.Text(label) })
					}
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
						ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
							ui.Box().Style(
								s.Width(s.Fill), s.Height(5), s.Radius(theme.RadiusPill),
								s.Background(func() s.Color { return p().OverlayText.Alpha(0.55) }),
							)
							ui.Box().Style(
								s.Width(s.Fill), s.Height(5), s.Radius(theme.RadiusPill),
								s.Background(func() s.Color { return p().OverlayMuted.Alpha(0.45) }),
							)
						})
					})
				}
			})

			// Top-left viewport badge
			ui.Text(func() string {
				geo := layout()
				return fmt.Sprintf("viewport %.0f×%.0f · drawer %.0f", stageW, stageH, geo.drawerW)
			}).Style(
				s.Position(s.Absolute), s.Left(12), s.Top(12), s.ZIndex(3),
				s.Padding(2, 8), s.Radius(theme.RadiusPill),
				s.Background(func() s.Color { return p().BadgeBg }),
				s.FontSize(10.5), s.FontWeight(500),
				s.TextColor(func() s.Color { return p().OverlayText }),
			)
		})

		// Controls + live readout
		ui.Column().Style(s.Width(300), s.Gap(14)).Children(func() {
			ui.Column().Style(s.Gap(7)).Children(func() {
				ui.Text("画面比例").Style(s.FontSize(12), s.FontWeight(600), s.TextColor(func() s.Color { return p().TextMuted }))
				ui.Segmented(aspectIdx, "16:9", "9:16").FillEqually().Label("画面比例").Style(s.Width(200))
			})
			ui.Column().Style(s.Gap(7)).Children(func() {
				ui.Text("抽屉模式").Style(s.FontSize(12), s.FontWeight(600), s.TextColor(func() s.Color { return p().TextMuted }))
				ui.Segmented(modeIdx, "自适应", "挤压", "覆盖").FillEqually().Label("抽屉模式").Style(s.Width(260))
			})
			ui.Switch(open, "抽屉展开")
			ui.Column().Style(
				s.Gap(4), s.Padding(12), s.Radius(theme.RadiusMD),
				s.Background(func() s.Color { return p().SurfaceElevated }),
				s.BorderWidth(1), s.BorderColor(func() s.Color { return p().Hairline }),
			).Children(func() {
				ui.Text(func() string {
					geo := layout()
					return fmt.Sprintf("resolved  %s", geo.resolved)
				}).Style(theme.Micro, s.TextColor(func() s.Color { return p().Accent }))
				ui.Text(func() string {
					geo := layout()
					return fmt.Sprintf("video     x %.1f  y %.1f  %.1f×%.1f", geo.videoX, geo.videoY, geo.videoW, geo.videoH)
				}).Style(theme.Micro, s.TextColor(func() s.Color { return p().Text }))
				ui.Text(func() string {
					geo := layout()
					return fmt.Sprintf("drawer    x %.1f  w %.1f", geo.drawerX, geo.drawerW)
				}).Style(theme.Micro, s.TextColor(func() s.Color { return p().Text }))
				ui.Text(func() string {
					geo := layout()
					return fmt.Sprintf("spareX    %.1f  (threshold %.1f)", geo.spareX, geo.drawerW*0.85)
				}).Style(theme.Micro, s.TextColor(func() s.Color { return p().TextMuted }))
			})
			ui.Text(func() string {
				return resolvedLabel(layout())
			}).Style(theme.Caption, s.TextColor(func() s.Color { return p().TextMuted }))
		})
	})
}
