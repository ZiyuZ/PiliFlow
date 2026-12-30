package app

import (
	"fmt"
	"slices"

	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) queueView(id tabs.TabID, p theme.Palette) {
	continuous := id == a.continuousTab
	if continuous {
		ui.Text(fmt.Sprintf("连续观看 · %d 个视频", len(a.continuousVideos))).Style(theme.Caption, s.TextColor(p.Accent))
	} else {
		ui.Dynamic(func() {
			episodes := len(a.defaultEpisodes(id))
			n := len(a.queue.Get())
			if episodes == 0 && n == 0 {
				return
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(func() string {
					if episodes > 0 {
						return fmt.Sprintf("正片 · %d 集", episodes)
					}
					return fmt.Sprintf("%s · %d 个视频", a.queueSource.Get(), n)
				}).TooltipTruncated().Style(theme.Caption, s.MaxLines(1), s.MinWidth(0), s.Shrink(1), s.TextColor(p.AccentText), s.Background(p.AccentSoft), s.Padding(5, 8), s.Radius(theme.RadiusXS))
				if episodes == 0 {
					ui.Spacer()
					w.ActionButton(ui.ButtonBase(), w.Trash2, "清空队列").Style(theme.TapMotion(), s.NoShrink(true), s.Padding(5, 7), s.TextColor(p.TextSecondary), s.Hover(s.TextColor(p.Danger)), s.Cursor(s.CursorPointer)).OnClick(func() { a.setQueue("", nil) })
				}
			})
		})
		modes := []string{"default", "short", "long", "reverse"}
		drawerSelector(p, "队列排序", []string{"默认", "短片优先", "长片优先", "倒序"},
			func() int { return slices.Index(modes, a.queueSort.Get()) },
			func(i int) { a.sortQueue(modes[i]) }, nil)
	}
	// Keep each row mounted while its position changes. Only the inner
	// content depends on the current number and available queue actions.
	type entry struct {
		video                 media.Video
		index, current, total int
	}
	rows := func() []entry {
		q := a.continuousVideos
		if !continuous {
			q = a.queueForTab(id)
		}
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
					if i == current && a.tabs.PlayingID.Peek() != id {
						a.playTab(id, false)
					} else if i == current {
						a.userPlay()
					} else if continuous {
						a.replaceContinuous(v)
					} else if len(a.queue.Peek()) > 0 && len(a.defaultEpisodes(id)) == 0 {
						a.playQueued(v, true)
					} else {
						a.playTab(a.openVideoTab(v), false)
					}
				}).Style(s.Padding(7, 10), s.Gap(8), s.Cursor(s.CursorPointer)).Children(func() {
					w.CompactVideoRow(p, w.Card{Title: v.Title}, w.CompactRowOptions{QueueNumber: i + 1, Current: i == current, Meta: v.Author, Trailing: func() { w.Pill(durationLabel(v), p) }})
				})
				if !continuous && i > current {
					ui.Show(func() bool { return over.Get() || row.FocusWithin() }, func() {
						ui.Row().Style(theme.HintMotion(), s.Position(s.Absolute), s.Right(6), s.Bottom(4), s.Background(p.DrawerSurface), s.Radius(theme.RadiusXS)).Children(func() {
							if i > current+1 {
								w.IconButton(w.ArrowUpToLine, "设为下一条播放", func() { a.playNextInQueue(v.ID) }, s.Size(28))
								w.IconButton(w.ChevronUp, "上移", func() { a.moveQueueItem(i, -1) }, s.Size(28))
							}
							if i+1 < e.total {
								w.IconButton(w.ChevronDown, "下移", func() { a.moveQueueItem(i, 1) }, s.Size(28))
							}
							w.IconButton(w.X, "移出队列", func() { a.removeQueueItem(i) }, s.Size(28), s.Hover(s.TextColor(p.Danger)))
						})
					})
				}
			})
		})
	})
}
