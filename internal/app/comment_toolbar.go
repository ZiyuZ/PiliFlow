package app

import (
	"fmt"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a commentThread) toolbar(p theme.Palette, closeDialog func()) {
	b := a.state
	title := "评论"
	if closeDialog != nil {
		title = "动态评论"
	}
	read := func() { b.mode.Set(commentRead) }
	top := func() { b.scroll.ScrollTo(0, 0) }
	var beforeSearch float32
	ui.Watch(b.search.Get, func(q, old string) {
		if q == old {
			return
		}
		if old == "" && q != "" {
			beforeSearch = ui.Untrack(b.scroll.Y)
		}
		if q == "" {
			b.scroll.ScrollTo(0, beforeSearch)
		} else {
			top()
		}
	})
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(4)).Children(func() {
		ui.Box().Style(s.Width(0), s.Grow(1), s.MinWidth(0)).Children(func() {
			w.SearchToolbar(func() bool { return b.mode.Get() == commentSearch }, b.search, "搜索已加载的评论", read, func() {
				ui.Row().Style(s.Align(s.Center), s.Width(s.Fill), s.Gap(4)).Children(func() {
					ui.Text(title).Style(theme.SectionTitle, s.TextColor(p.Text), s.MaxLines(1))
					ui.Text(func() string {
						if list := b.comments.Get(); list != nil {
							return fmt.Sprint(list.total)
						}
						return ""
					}).Style(theme.Caption, theme.Tabular, s.TextColor(p.TextMuted), s.MaxLines(1), s.MinWidth(0)).TooltipTruncated()
					ui.Spacer()
					w.SegmentedControl(p, []string{"最热", "最新"}, func() int {
						if list := b.comments.Get(); list != nil {
							return list.order
						}
						return 0
					}, func(i int) {
						if list := b.comments.Peek(); list != nil && list.order != i {
							top()
							b.localOrder.Set("默认顺序")
							a.load(commentList{order: i, total: list.total})
						}
					}, 108).Label("评论排序")
					w.IconButton(w.Search, "搜索已加载的评论", func() { b.mode.Set(commentSearch) }, s.Size(28))
					a.filterMenu(p, top)
					ui.DynamicOn(func() string {
						if b.mode.Get() == commentWrite {
							return "收起评论框"
						}
						if strings.TrimSpace(b.comment.Get()) != "" || b.replying.Get() != nil {
							return "继续编辑草稿"
						}
						return "写评论"
					}, func(label string) {
						w.IconButton(w.Pencil, label, func() {
							if b.mode.Peek() == commentWrite {
								read()
								return
							}
							if a.requireLogin() {
								b.mode.Set(commentWrite)
							}
						}, s.Size(28), s.When(label != "写评论", s.Background(p.AccentSoft), s.TextColor(p.AccentText)))
					})
				})
			})
		})
		if closeDialog != nil {
			w.IconButton(w.X, "关闭动态评论", closeDialog, s.Size(28))
		}
	})
	ui.Dynamic(func() {
		order, filter := b.localOrder.Get(), b.filter.Get()
		if order == "默认顺序" && filter == "全部" {
			return
		}
		ui.Row().Style(s.Gap(6), s.NoShrink(true), theme.FadeMotion()).Children(func() {
			if order != "默认顺序" {
				w.RemovableChip(p, order, "恢复默认顺序", nil, func() { b.localOrder.Set("默认顺序"); top() })
			}
			if filter != "全部" {
				w.RemovableChip(p, filter, "取消评论筛选", nil, func() { b.filter.Set("全部"); top() })
			}
		})
	})
}

func (a commentThread) filterMenu(p theme.Palette, top func()) {
	b := a.state
	w.MenuButton(ui.ButtonBase().Label("评论排序与筛选").Tooltip("对已加载的评论排序与筛选"), func(m *w.Menu) {
		options := func(sig *ui.Signal[string], labels []string) {
			for _, label := range labels {
				m.Radio(label, sig.Get() == label).OnClick(func() { sig.Set(label); top() })
			}
		}
		options(b.localOrder, []string{"默认顺序", "点赞最多", "回复最多", "最早发布"})
		modes := []string{"全部"}
		if b.upMID > 0 {
			modes = append(modes, "只看 UP 主")
		}
		if a.seek != nil {
			modes = append(modes, "带时间点")
		}
		if len(modes) > 1 {
			m.Separator()
			options(b.filter, modes)
		}
	}).Style(theme.HoverMotion(), s.Size(28), s.Align(s.Center), s.Justify(s.Center), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.TextColor(p.Text), s.Hover(s.Background(p.SurfaceHover)), s.Focused(s.Background(p.SurfaceHover)), s.When(func() bool { return b.localOrder.Get() != "默认顺序" || b.filter.Get() != "全部" }, s.TextColor(p.AccentText))).Children(func() { ui.Icon(w.Filter).Style(s.Size(17)) })
}
