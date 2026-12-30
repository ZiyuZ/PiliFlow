package app

import (
	"slices"

	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func visibleLabels(all, order, hidden []string) []string {
	out := make([]string, 0, len(all))
	for _, list := range [][]string{order, all} {
		for _, name := range list {
			if slices.Contains(all, name) && !slices.Contains(out, name) && !slices.Contains(hidden, name) {
				out = append(out, name)
			}
		}
	}
	return out
}

type layoutList struct {
	title, desc string
	labels      []string
	fields      func(*store.Config) (order, hidden *[]string)
}

func (a *App) layoutEditor(p theme.Palette, l layoutList) {
	open := ui.NewSignal(false)
	a.settingRow(l.title, l.desc, func() { ui.Button("自定义").Label("自定义" + l.title).OnClick(func() { open.Set(true) }) })
	w.DialogFrame(p, open, l.title, 420, 12, func(panel ui.Element, p theme.Palette) {
		panel.Style(s.MaxHeight(s.Percent(90)))
		w.DialogTitle(l.title, "关闭", func() { open.Set(false) }, func() {
			ui.Button("恢复默认").OnClick(func() {
				a.change(func(c *store.Config) {
					defaults := store.DefaultConfig()
					defaultOrder, defaultHidden := l.fields(&defaults)
					order, hidden := l.fields(c)
					if order != nil {
						*order = *defaultOrder
					}
					*hidden = *defaultHidden
				})
			})
		})
		ui.ScrollView().Style(s.Width(s.Fill), s.Height(len(l.labels)*40), s.Gap(4)).Children(func() {
			ui.Dynamic(func() {
				c := a.cfg.Get()
				order, hidden := l.fields(&c)
				rows := l.labels
				if order != nil {
					rows = visibleLabels(rows, *order, nil)
				}
				move := func(i, j int) {
					updated := slices.Clone(rows)
					updated[i], updated[j] = updated[j], updated[i]
					a.change(func(c *store.Config) { order, _ := l.fields(c); *order = updated })
				}
				for i, name := range rows {
					ui.Row().Style(theme.ReorderMotion(), s.Height(36), s.Align(s.Center), s.Gap(6), s.Padding(0, 8), s.Radius(theme.RadiusSM), s.Hover(s.Background(p.TabHoverBg))).Children(func() {
						on := ui.NewSignal(!slices.Contains(*hidden, name))
						ui.Checkbox(on, layoutLabel(name)).Disabled(func() bool { return order != nil && name == l.labels[0] }).OnChange(func() {
							a.change(func(c *store.Config) {
								_, h := l.fields(c)
								if on.Peek() {
									*h = slices.DeleteFunc(*h, func(v string) bool { return v == name })
								} else {
									*h = append(*h, name)
								}
							})
							if l.title == "首页分区" && !on.Peek() && categories[a.category.Peek()] == name {
								a.category.Set(0)
								a.recommendations = homeBatches{}
								a.reload(tabs.SectionHome)
							}
						})
						if order != nil {
							ui.Spacer()
							w.IconButton(w.ChevronUp, "上移"+name, func() { move(i, i-1) }, s.Size(30)).Disabled(func() bool { return i == 0 })
							w.IconButton(w.ChevronDown, "下移"+name, func() { move(i, i+1) }, s.Size(30)).Disabled(func() bool { return i == len(rows)-1 })
						}
					})
				}
			})
		})
	})
}

func (a *App) homeLayoutSettings(p theme.Palette) {
	a.layoutEditor(p, layoutList{"首页分区", "选择要显示的分区并调整顺序。「推荐」始终显示。", categories, func(c *store.Config) (*[]string, *[]string) {
		return &c.Navigation.HomeSections, &c.Navigation.HiddenSections
	}})
	a.layoutEditor(p, layoutList{"首页视频卡片", "选择封面和标题旁显示的信息", []string{"作者", "播放量", "发布日期", "时长", "观看进度"}, func(c *store.Config) (*[]string, *[]string) { return nil, &c.Navigation.HiddenCardFields }})
}

// Names in HiddenControls are persisted independently of the displayed text.
func layoutLabel(name string) string {
	switch name {
	case "循环模式":
		return "播放模式"
	case "播放诊断":
		return "播放信息"
	default:
		return name
	}
}

var controlLabels = []string{"下一个", "循环模式", "仅音频", "画中画", "截图", "画面变换", "弹幕开关", "发送弹幕", "倍速", "播放诊断"}

func (a *App) controlVisible(name string) bool {
	return !slices.Contains(a.cfg.Peek().Player.HiddenControls, name)
}

func (a *App) playerLayoutSettings(p theme.Palette) {
	_, labels := drawerTabs(media.Video{})
	a.layoutEditor(p, layoutList{"播放器抽屉页面", "选择右侧抽屉中显示的页面并调整顺序。「简介」始终显示。", labels, func(c *store.Config) (*[]string, *[]string) { return &c.Player.DrawerPages, &c.Player.HiddenDrawer }})
	a.layoutEditor(p, layoutList{"控制栏按钮", "选择常用按钮。也可右键点击画面，截图或查看播放信息。", controlLabels, func(c *store.Config) (*[]string, *[]string) { return nil, &c.Player.HiddenControls }})
}
