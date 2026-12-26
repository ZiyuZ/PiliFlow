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
		ui.ButtonBase().Label(label).Tooltip(label).OnClick(fn).Style(s.Padding(5, 7), s.Radius(theme.RadiusXS), s.Cursor(s.CursorPointer), s.TextColor(p.TextSecondary), s.Hover(s.Background(p.OverlayHover), s.TextColor(p.Accent))).Children(func() { ui.Text(text).Style(theme.Caption) })
	}
	ui.Row().Children(func() {
		ui.Text(func() string {
			if len(a.queue.Get()) == 0 {
				return "已打开视频标签"
			}
			return fmt.Sprintf("%s · %d 个视频", a.queueSource.Get(), len(a.queue.Get()))
		}).Style(theme.Caption, s.TextColor(p.Accent), s.Background(p.AccentSoft), s.Padding(5, 8), s.Radius(theme.RadiusXS))
		ui.Spacer()
		ui.Show(func() bool { return len(a.queue.Get()) > 0 }, func() {
			w.ActionButton(ui.ButtonBase(), w.Trash2, "清空队列").Style(s.Padding(5, 7), s.TextColor(p.TextSecondary), s.Hover(s.TextColor(p.Danger)), s.Cursor(s.CursorPointer)).OnClick(func() { a.setQueue("", nil) })
		})
	})
	modes := []string{"default", "short", "long"}
	w.SegmentedControl(p, []string{"默认", "短片优先", "长片优先"}, func() int { return slices.Index(modes, a.queueSort.Get()) }, func(i int) { a.sortQueue(modes[i]) }, theme.DrawerWidth-60).Label("队列排序")
	ui.Dynamic(func() {
		q := a.queueVideos()
		current := queueIndex(q, a.video(id).ID)
		for i, v := range q {
			over := ui.NewSignal(false)
			row := ui.Box().OnHover(over.Set)
			row.Style(s.Radius(theme.RadiusSM), s.Hover(s.Background(p.OverlayHover)), s.When(i == current, s.Background(p.AccentSoft))).Children(func() {
				ui.ButtonBase().Label("播放队列中的"+v.Title).OnClick(func() {
					if i == current {
						a.userPlay()
					} else if len(a.queue.Peek()) > 0 {
						a.playQueued(v, true)
					} else {
						a.playTab(a.tabs.OpenVideo(v, false), false)
					}
				}).Style(s.Padding(7, 10), s.Gap(8), s.Cursor(s.CursorPointer)).Children(func() {
					if i == current {
						ui.Icon(w.Play).Style(s.Size(16), s.TextColor(p.Accent))
					} else {
						ui.Text(fmt.Sprint(i+1)).Style(theme.Caption, theme.Tabular, s.Width(16), s.TextAlign(s.Center), s.TextColor(p.TextMuted))
					}
					ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
						ui.Text(v.Title).Style(theme.Body, s.MaxLines(1), s.TextColor(p.Text), s.When(i == current, s.TextColor(p.AccentText)))
						ui.Text(v.Author).Style(theme.Caption, s.MaxLines(1), s.TextColor(p.TextMuted))
					})
					w.Pill(durationLabel(v), p)
				})
				if i > current {
					ui.Show(func() bool { return over.Get() || row.FocusWithin() }, func() {
						ui.Row().Style(s.Position(s.Absolute), s.Right(6), s.Bottom(4), s.Background(p.DrawerSurface), s.Radius(theme.RadiusXS)).Children(func() {
							button("下一播", "下一播", func() { a.playNextInQueue(v.ID) })
							if i > current+1 {
								button("↑", "上移", func() { a.moveQueueItem(i, -1) })
							}
							if i+1 < len(q) {
								button("↓", "下移", func() { a.moveQueueItem(i, 1) })
							}
							button("×", "移除", func() { a.removeQueueItem(i) })
						})
					})
				}
			})
		}
	})
}
