package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) historyTabs(p theme.Palette, scroll *ui.ScrollState) {
	w.SegmentedControl(p, []string{"观看历史", "最近打开", "观看统计", "时间书签"}, a.historyKind.Get, func(kind int) {
		if kind != a.historyKind.Peek() {
			scroll.ScrollTo(0, 0)
			a.tabs.BrowseScroll[tabs.SectionHistory] = 0
			a.historyKind.Set(kind)
		}
	}, 342).Label("历史类型").Style(s.AlignSelf(s.Baseline))
}

func (a *App) openedPage(p theme.Palette, scroll *ui.ScrollState) {
	uid := a.auth.Peek().Account.UID
	private := func() bool { return a.cfg.Get().Player.Incognito }
	all := func() []store.OpenedVideo {
		if private() || a.auth.Get().Account.UID != uid {
			return nil
		}
		return a.opened.Get()[uid]
	}
	matches := ui.NewMemoFunc(func() []store.OpenedVideo {
		list := all()
		query := strings.ToLower(strings.TrimSpace(a.openedQuery.Get()))
		unseen := a.onlyUnwatched.Get()
		if query == "" && !unseen {
			return list
		}
		out := make([]store.OpenedVideo, 0, len(list))
		for _, e := range list {
			if unseen && e.Watched {
				continue
			}
			if query == "" || strings.Contains(strings.ToLower(e.Title+" "+e.Author+" "+e.BVID+" "+recentID(e.RecentVideo)), query) {
				out = append(out, e)
			}
		}
		return out
	}, nil)
	type filters struct {
		query  string
		unseen bool
	}
	ui.Watch(func() filters { return filters{a.openedQuery.Get(), a.onlyUnwatched.Get()} }, func(_, _ filters) {
		a.tabs.BrowseScroll[tabs.SectionHistory] = 0
		scroll.ScrollTo(0, 0)
	})
	reset := func() { a.openedQuery.Set(""); a.onlyUnwatched.Set(false) }
	page := ui.Column().Style(s.Size(s.Fill), s.PaddingTop(theme.PagePadY), s.Gap(18))
	size := page.Size()
	page.Children(func() {
		ui.Row().Style(a.feedContent(), s.Align(s.Center), s.Gap(14), s.Wrap(true)).Children(func() {
			ui.Text("历史").Style(theme.PageTitle, s.NoShrink(true), s.TextColor(p.Text), s.AlignSelf(s.Baseline))
			a.historyTabs(p, scroll)
			ui.Spacer()
			a.topButton(p, scroll)
			ui.Show(func() bool { return len(all()) > 0 }, func() {
				owner := "当前账号"
				if uid == "" {
					owner = "游客"
				}
				ui.Button("清空最近打开").OnClick(w.ConfirmDialog(p, "清空最近打开", "将清空"+owner+"在本机的全部打开记录，包括筛选后未显示的视频。观看历史不受影响。", func() {
					a.replaceOpened(uid, nil)
					reset()
				}))
			})
		})
		ui.Show(func() bool { return !private() }, func() {
			ui.Row().Style(a.feedContent(), s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.TextInput(a.openedQuery).Placeholder("搜索标题、UP 主或视频编号").Label("搜索最近打开").Style(s.Width(0), s.Grow(1), s.MinWidth(180), s.MaxWidth(300))
				ui.Show(func() bool { return a.openedQuery.Get() != "" }, func() {
					w.IconButton(w.X, "清除搜索内容", func() { a.openedQuery.Set("") }, s.Size(28))
				})
				ui.Checkbox(a.onlyUnwatched, "仅显示未观看")
				ui.Spacer()
				ui.DynamicOn(func() int { return len(matches.Get()) }, func(n int) {
					ui.Text(fmt.Sprintf("仅本机 · %d 条", n)).Style(theme.Caption, s.TextColor(p.TextMuted))
				})
			})
		})
		a.gridViewport(func() {
			type state int
			const (
				normal state = iota
				hidden
				empty
				filtered
			)
			ui.DynamicOn(func() state {
				if private() {
					return hidden
				}
				if len(all()) == 0 {
					return empty
				}
				if len(matches.Get()) == 0 {
					return filtered
				}
				return normal
			}, func(mode state) {
				if mode != normal {
					ui.Column().Style(s.Size(s.Fill), s.Justify(s.Center), s.Padding(24)).Children(func() {
						switch mode {
						case hidden:
							w.StateCard(p, w.Clock, "已开启无痕模式", "无痕模式下不会显示或新增打开记录。", "", nil)
						case empty:
							w.StateCard(p, w.Clock, "还没有打开记录", "即使还没开始播放，打开过的视频和番剧也会显示在这里。", "去首页", func() { a.jump(tabs.SectionHome) })
						case filtered:
							w.StateCard(p, w.Search, "没有符合条件的视频", "试试其他关键词，或取消筛选。", "重置筛选", reset)
						}
					})
					return
				}
				layout := w.GridLayout{AnimateMoves: true, Scroll: scroll, Estimate: 246, Content: a.feedContent()}
				cols := func() int { return a.cardColumns(size.Get().Width - 2*theme.PagePadX) }
				w.VirtualGrid(layout, cols, matches.Get, func(e store.OpenedVideo) string { return recentID(e.RecentVideo) }, func(e store.OpenedVideo) {
					a.openedCard(p, uid, e)
				})
			})
		})
	})
}

func (a *App) openedCard(p theme.Palette, uid string, e store.OpenedVideo) {
	v := recentSnapshot(e.RecentVideo)
	v.PositionSec = 0
	c := card(v)
	c.CoverURL = v.CoverURL
	if v.DurationSec <= 0 {
		c.Duration = ""
	}
	if c.Author == "" {
		c.Author = "哔哩哔哩"
		if v.IsPGC {
			c.Author = "番剧与影视"
		}
	}
	c.Date = time.Unix(e.OpenedAt, 0).Format("01-02 15:04")
	if !e.Watched {
		c.Date = "本机未看过 · " + c.Date
	}
	c.Progress = a.historyBar(v, 0, 0)
	if v.AuthorMID > 0 {
		c.OnAuthor = func() { a.openUser(v.AuthorMID, v.Author, "") }
	}
	action := a.bindCard(&c, v)
	w.ContextMenu(w.VideoCard(p, c, action.click).OnHover(action.hover), func(m *w.Menu) {
		action.menu("")(m)
		m.Separator()
		m.Danger("从最近打开中移除").OnClick(func() { a.deleteOpened(uid, v.ID) })
	})
}
