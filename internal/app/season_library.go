package app

import (
	"context"
	"strconv"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const librarySubscriptions = 3

func (a *App) libraryTabs(p theme.Palette, scroll *ui.ScrollState) {
	w.SegmentedControl(p, []string{"收藏夹", "追番", "追剧", "订阅"}, a.libraryKind.Get, func(i int) {
		if i != a.libraryKind.Peek() {
			scroll.ScrollTo(0, 0)
			a.tabs.BrowseScroll[tabs.SectionFavorites] = 0
			a.libraryKind.Set(i)
		}
	}, 282).Label("收藏类型").Style(s.AlignSelf(s.Baseline))
}
func (a *App) loadLibrary(kind int, more bool) {
	if a.bili == nil || !a.auth.Peek().IsSignedIn() || a.libraryKind.Peek() != kind {
		return
	}
	f := a.libraryFeed
	base := feedData{}
	if more {
		d := f.state.Peek()
		if d == nil || d.loading || d.loadingMore || !d.more {
			return
		}
		base = *d
		base.loadingMore = true
	}
	mid, _ := strconv.ParseInt(a.auth.Peek().Account.UID, 10, 64)
	client := a.bili
	a.request(f, base, func(ctx context.Context, d *feedData) error {
		if kind == librarySubscriptions {
			rows, next, err := client.Subscriptions(ctx, mid, d.page+1)
			if err != nil {
				return err
			}
			d.appendSubscriptions(rows, next)
			return nil
		}
		items, next, err := client.FollowedSeasons(ctx, mid, kind, d.page+1)
		if err != nil {
			return err
		}
		seen := make(map[int64]bool, len(d.seasons))
		for _, v := range d.seasons {
			seen[v.ID] = true
		}
		d.seasons = d.seasons[:len(d.seasons):len(d.seasons)]
		for _, v := range items {
			if v.ID > 0 && !seen[v.ID] {
				d.seasons = append(d.seasons, v)
				seen[v.ID] = true
			}
		}
		d.more = next && len(d.seasons) > len(base.seasons)
		d.page++
		return nil
	}, nil)
}
func (a *App) seasonLibrary(p theme.Palette, scroll *ui.ScrollState, kind int) {
	f := a.libraryFeed
	refresh := func() { scroll.ScrollTo(0, 0); a.loadLibrary(kind, false) }
	more := func() { a.loadLibrary(kind, true) }
	ui.OnCleanup(f.reset)
	ui.OnCleanup(ui.Current().After(0, refresh))
	watchScrollBottom(scroll, f, more)
	page := ui.Column().Style(s.Size(s.Fill), s.PaddingTop(theme.PagePadY), s.Gap(18))
	size := page.Size()
	page.Children(func() {
		ui.Row().Style(a.feedContent(), s.Align(s.Center), s.Gap(14)).Children(func() {
			ui.Text("收藏").Style(theme.PageTitle, s.NoShrink(true), s.AlignSelf(s.Baseline))
			a.libraryTabs(p, scroll)
			ui.Spacer()
			a.topButton(p, scroll)
			w.IconButton(w.RefreshCw, "刷新列表", refresh)
		})
		a.gridViewport(func() {
			ui.DynamicOn(func() bool { return f.state.Get().hasItems() }, func(ready bool) {
				if !ready {
					ui.DynamicOn(f.state.Get, func(d *feedData) {
						switch {
						case d == nil || d.loading:
							ui.Column().Style(a.feedContent()).Children(func() {
								for range 3 {
									w.CompactRowSkeleton(p)
								}
							})
						case d.errText != "":
							w.StateCard(p, w.Bookmark, "列表加载失败", d.errText, "重试", refresh)
						case kind == librarySubscriptions:
							w.StateCard(p, w.Bookmark, "暂无订阅", "已订阅的收藏夹和合集会显示在这里", "刷新", refresh)
						default:
							w.StateCard(p, w.Bookmark, "还没有追看的作品", "打开剧集后，可在简介中添加追番或追剧", "刷新", refresh)
						}
					})
					return
				}
				layout := a.feedLayout(p, scroll, f, more)
				cols := func() int { return a.cardColumns(size.Get().Width - 2*theme.PagePadX) }
				if kind == librarySubscriptions {
					a.subscriptionGrid(p, f, layout, cols)
					return
				}
				w.VirtualGrid(layout, cols, func() []bili.SeasonBrief {
					if d := f.state.Get(); d != nil {
						return d.seasons
					}
					return nil
				}, func(it bili.SeasonBrief) int64 { return it.ID }, func(it bili.SeasonBrief) {
					v := seasonSnapshot(it.ID, 0, it.Title)
					v.CoverURL = it.Cover
					desc := it.Progress
					if desc == "" {
						desc = it.NewEP.IndexShow
					}
					if desc == "" {
						desc = it.NewEP.Desc
					}
					c := w.Card{Title: it.Title, Author: desc, CoverURL: it.Cover, Duration: it.Badge}
					action := a.bindCard(&c, v)
					w.VideoCard(p, c, func(bg bool) { action.open(!bg) })
				})
			})
		})
	})
}
