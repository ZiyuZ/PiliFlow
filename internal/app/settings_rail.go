package app

import (
	"slices"

	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var messageKinds = [4]string{"回复我的", "@我的", "收到的赞", "系统通知"}

func (a *App) railSettings(p theme.Palette) {
	open := ui.NewSignal(false)
	a.settingRow("侧边栏", "调整页面顺序，选择要显示的页面和数字角标", func() {
		ui.Button("自定义").Label("自定义侧边栏").OnClick(func() { open.Set(true) })
	})
	w.DialogFrame(p, open, "侧边栏设置", 510, 10, func(panel ui.Element, p theme.Palette) {
		panel.Style(s.MaxHeight(s.Percent(92)))
		w.DialogTitle("自定义侧边栏", "关闭侧边栏设置", func() { open.Set(false) }, func() {
			ui.Button("恢复默认").Label("恢复默认侧边栏").OnClick(func() {
				a.change(func(c *store.Config) {
					nav, defaults := &c.Navigation, store.DefaultConfig().Navigation
					nav.RailOrder, nav.HiddenRailItems = nil, nil
					nav.OmitMessages = [4]bool{}
					for _, field := range railBadges {
						*field(nav) = *field(&defaults)
					}
				})
			})
		})
		ui.Text("拖动页面或点击箭头排序。隐藏的页面仍可按 Ctrl+K 搜索并打开。").Style(theme.Caption, s.TextColor(p.TextMuted), s.Width(s.Fill))
		a.railEditor(p)
		conditionalSettings(func() bool { return a.cfg.Get().Navigation.ShowMessageBadge }, func() {
			ui.Text("计入消息角标").Style(theme.Caption, s.TextColor(p.TextMuted))
			ui.Row().Style(s.Wrap(true), s.Gap(12), s.PaddingTop(6)).Children(func() {
				for i, name := range messageKinds {
					enabled := func() bool { return !a.cfg.Get().Navigation.OmitMessages[i] }
					on := ui.NewSignal(ui.Untrack(enabled))
					ui.Watch(enabled, func(v, _ bool) { on.Set(v) })
					ui.Checkbox(on, name).OnChange(func() { a.change(func(c *store.Config) { c.Navigation.OmitMessages[i] = !on.Peek() }) })
				}
			})
		})
	})
}

func (a *App) railEditor(p theme.Palette) {
	const rowHeight = 46
	order := ui.NewMemoFunc(func() []tabs.BrowseSection {
		return railOrder(a.cfg.Get().Navigation)
	}, slices.Equal[[]tabs.BrowseSection])
	move := func(rows []int, to int) {
		items := ui.MoveItems(order.Peek(), rows, to)
		a.change(func(c *store.Config) {
			c.Navigation.RailOrder = make([]string, len(items))
			for i, sec := range items {
				c.Navigation.RailOrder[i] = string(sec)
			}
		})
	}
	row := s.Of(s.Width(s.Fill), s.Align(s.Center), s.Padding(0, 8), s.Gap(8))
	column := func(width float32, content func()) {
		ui.Row().Style(s.Width(width), s.Align(s.Center), s.Justify(s.Center)).Children(content)
	}
	ui.Row().Style(row, s.TextColor(p.TextMuted), s.Height(26)).Children(func() {
		ui.Text("页面").Style(theme.Caption, s.Grow(1))
		column(60, func() { ui.Text("排序").Style(theme.Caption) })
		column(76, func() { ui.Text("数字角标").Style(theme.Caption) })
		column(52, func() { ui.Text("显示").Style(theme.Caption) })
	})
	list := ui.List(order, func(sec tabs.BrowseSection) tabs.BrowseSection { return sec }, func(sec tabs.BrowseSection, r ui.ListRow) {
		info := sections[sec]
		visible := func() bool { return railVisible(a.cfg.Get().Navigation, sec) }
		ui.Row().Style(row, theme.HoverMotion(), s.Height(rowHeight), s.Radius(theme.RadiusSM), s.Cursor(s.CursorGrab), s.Hover(s.Background(p.TabHoverBg))).Children(func() {
			ui.Icon(w.GripVertical).Label("拖动"+info.title).Style(s.Size(16), s.TextColor(p.TextMuted))
			ui.Row().Style(theme.HoverMotion(), s.Grow(1), s.Align(s.Center), s.Gap(10), s.When(func() bool { return !visible() }, s.Opacity(.5))).Children(func() {
				ui.Icon(info.icon).Style(s.Size(18), s.TextColor(p.TextSecondary))
				ui.Text(info.title).Style(theme.Body, s.TextColor(p.Text))
			})
			column(60, func() {
				w.IconButton(w.ChevronUp, "上移"+info.title, func() {
					i := r.Index()
					move([]int{i}, i-1)
				}, s.Size(30)).Disabled(func() bool { return r.Index() == 0 })
				w.IconButton(w.ChevronDown, "下移"+info.title, func() {
					i := r.Index()
					move([]int{i}, i+2)
				}, s.Size(30)).Disabled(func() bool { return r.Index() == len(defaultRail)-1 })
			})
			column(76, func() {
				if field := railBadges[sec]; field != nil {
					read := func() bool { nav := a.cfg.Get().Navigation; return *field(&nav) }
					on := ui.NewSignal(ui.Untrack(read))
					ui.Watch(read, func(value, _ bool) { on.Set(value) })
					ui.Checkbox(on, "").Label(info.title + "数字角标").Disabled(func() bool { return !visible() }).OnChange(func() {
						a.change(func(c *store.Config) { *field(&c.Navigation) = on.Peek() })
					})
				}
			})
			column(52, func() {
				on := ui.NewSignal(ui.Untrack(visible))
				ui.Watch(visible, func(value, _ bool) { on.Set(value) })
				sw := ui.Switch(on, "").Label("显示" + info.title)
				if sec == tabs.SectionHome {
					sw.Disabled(true).Tooltip("首页始终显示")
					return
				}
				sw.OnChange(func() {
					a.change(func(c *store.Config) {
						hidden := c.Navigation.HiddenRailItems
						if on.Peek() {
							hidden = slices.DeleteFunc(hidden, func(key string) bool { return key == string(sec) })
						} else {
							hidden = append(hidden, string(sec))
						}
						c.Navigation.HiddenRailItems = hidden
					})
				})
			})
		})
	})
	list.RowHeight(rowHeight).Reorder(move).Style(s.Width(s.Fill), s.Height(float32(len(defaultRail)*rowHeight)), s.MinHeight(0), s.Shrink(1))
	if !theme.ReduceMotion.Peek() {
		list.MoveAnimation(ui.Untrack(theme.TransitionTab).Animation)
	}
}
