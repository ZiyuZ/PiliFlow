package app

import (
	"fmt"
	"slices"

	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) queueView(id tabs.TabID, p theme.Palette) {
	button := func(text, label string, fn func()) {
		ui.ButtonBase().Label(label).Tooltip(label).OnClick(fn).Style(theme.TapMotion(), s.Padding(5, 7), s.Radius(theme.RadiusXS), s.Cursor(s.CursorPointer), s.TextColor(p.TextSecondary), s.Hover(s.Background(p.OverlayHover), s.TextColor(p.Accent))).Children(func() { ui.Text(text).Style(theme.Caption) })
	}
	ui.Dynamic(func() {
		episodes := len(a.defaultEpisodes(id))
		n := len(a.queue.Get())
		if episodes == 0 && n == 0 {
			return
		}
		ui.Row().Children(func() {
			ui.Text(func() string {
				if episodes > 0 {
					return fmt.Sprintf("正片 · %d 集", episodes)
				}
				return fmt.Sprintf("%s · %d 个视频", a.queueSource.Get(), n)
			}).Style(theme.Caption, s.TextColor(p.Accent), s.Background(p.AccentSoft), s.Padding(5, 8), s.Radius(theme.RadiusXS))
			if episodes == 0 {
				ui.Spacer()
				w.ActionButton(ui.ButtonBase(), w.Trash2, "清空队列").Style(theme.TapMotion(), s.Padding(5, 7), s.TextColor(p.TextSecondary), s.Hover(s.TextColor(p.Danger)), s.Cursor(s.CursorPointer)).OnClick(func() { a.setQueue("", nil) })
			}
		})
	})
	modes := []string{"default", "short", "long"}
	drawerSelector(p, "队列排序", []string{"默认", "短片优先", "长片优先"},
		func() int { return slices.Index(modes, a.queueSort.Get()) },
		func(i int) { a.sortQueue(modes[i]) }, nil)
	// Keep each row mounted while its position changes. Only the inner
	// content depends on the current number and available queue actions.
	type entry struct {
		video                 tabs.VideoSnapshot
		index, current, total int
	}
	rows := func() []entry {
		q := a.queueVideos()
		current := queueIndex(q, a.video(id).ID)
		items := make([]entry, len(q))
		for i, v := range q {
			items[i] = entry{v, i, current, len(q)}
		}
		return items
	}
	ui.ForStore(rows, func(e entry) string { return e.video.ID }, func(item *ui.Store[entry]) {
		over := ui.NewSignal(false)
		row := ui.Box().OnHover(over.Set)
		row.Style(theme.ReorderMotion(), s.Radius(theme.RadiusSM), s.Hover(s.Background(p.OverlayHover)), s.When(func() bool {
			e := item.Get()
			return e.index == e.current
		}, s.Background(p.AccentSoft))).Children(func() {
			ui.DynamicOn(item.Get, func(e entry) {
				v, i, current := e.video, e.index, e.current
				ui.ButtonBase().Label("播放队列中的"+v.Title).OnClick(func() {
					if i == current {
						a.userPlay()
					} else if len(a.queue.Peek()) > 0 && len(a.defaultEpisodes(id)) == 0 {
						a.playQueued(v, true)
					} else {
						a.playTab(a.openVideoTab(v), false)
					}
				}).Style(s.Padding(7, 10), s.Gap(8), s.Cursor(s.CursorPointer)).Children(func() {
					w.CompactVideoRow(p, w.Card{Title: v.Title}, w.CompactRowOptions{QueueNumber: i + 1, Current: i == current, Meta: v.Author, Trailing: func() { w.Pill(durationLabel(v), p) }})
				})
				if i > current {
					ui.Show(func() bool { return over.Get() || row.FocusWithin() }, func() {
						ui.Row().Style(theme.HintMotion(), s.Position(s.Absolute), s.Right(6), s.Bottom(4), s.Background(p.DrawerSurface), s.Radius(theme.RadiusXS)).Children(func() {
							button("下一播", "下一播", func() { a.playNextInQueue(v.ID) })
							if i > current+1 {
								button("↑", "上移", func() { a.moveQueueItem(i, -1) })
							}
							if i+1 < e.total {
								button("↓", "下移", func() { a.moveQueueItem(i, 1) })
							}
							button("×", "移除", func() { a.removeQueueItem(i) })
						})
					})
				}
			})
		})
	})
}
