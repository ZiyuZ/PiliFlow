package app

import (
	"context"
	"fmt"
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
		d.appendSeasons(items, next)
		return nil
	}, nil)
}

func (d *feedData) appendSeasons(items []bili.SeasonBrief, next bool) {
	before := len(d.seasons)
	d.seasons = mergePage(d.seasons, items, func(v bili.SeasonBrief) (int64, bool) { return v.ID, v.ID > 0 })
	d.more = next && len(d.seasons) > before
	d.page++
}

func seasonVideo(it bili.SeasonBrief) tabs.VideoSnapshot {
	v := seasonSnapshot(it.ID, 0, it.Title)
	v.CoverURL = it.Cover
	return v
}

func (d *feedData) homeVideos(yield func(tabs.VideoSnapshot) bool) {
	for _, it := range d.seasons {
		if !yield(seasonVideo(it)) {
			return
		}
	}
	for _, it := range d.items {
		if !yield(snapshot(it)) {
			return
		}
	}
}

func (a *App) posterScores(it bili.SeasonBrief) func() string {
	sid := strconv.FormatInt(it.ID, 10)
	local := ""
	if it.Score > 0 {
		local = fmt.Sprintf("B 站 %.1f", it.Score)
	}
	return func() string {
		c := a.cfg.Get()
		if !c.Bangumi.Enabled || c.Player.Incognito {
			return local
		}
		score := a.bgm.scores.Get()[sid]
		if score <= 0 {
			return local
		}
		label := fmt.Sprintf("Bangumi %.1f", score)
		if local != "" {
			return local + "\n" + label
		}
		return label
	}
}

func (a *App) homeSeasonGrid(p theme.Palette, get func() *feedData, cols func() int, layout w.GridLayout) {
	layout.Estimate = 320
	rows := ui.NewMemoFunc(func() []bili.SeasonBrief {
		var items []bili.SeasonBrief
		if d := get(); d != nil {
			for _, it := range d.seasons {
				if !a.blocked(seasonVideo(it)) {
					items = append(items, it)
				}
			}
		}
		return items
	}, nil)
	w.VirtualGrid(layout, cols, rows.Get, func(it bili.SeasonBrief) int64 { return it.ID }, func(it bili.SeasonBrief) {
		meta := it.IndexShow
		if it.Followers != "" {
			if meta != "" {
				meta += "  ·  "
			}
			meta += it.Followers
		}
		c := w.Card{Title: it.Title, Author: meta, CoverURL: it.Cover, Duration: it.Badge, Poster: true, PosterScores: a.posterScores(it)}
		a.renderSectionCard(p, seasonVideo(it), c, tabs.SectionHome)
	})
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
		cols := func() int {
			width := size.Get().Width - 2*theme.PagePadX
			if kind == librarySubscriptions {
				return a.cardColumns(width)
			}
			return a.posterColumns(width)
		}
		a.gridViewport(func() {
			ui.DynamicOn(func() bool { return f.state.Get().hasItems() }, func(ready bool) {
				if !ready {
					ui.DynamicOn(f.state.Get, func(d *feedData) {
						switch {
						case d == nil || d.loading:
							if kind == librarySubscriptions {
								skeletonGrid(a.feedContent(), cols, 12, func() { w.VideoCardSkeleton(p) })
							} else {
								skeletonGrid(a.feedContent(), cols, 16, func() { w.PosterCardSkeleton(p) })
							}
						case d.errText != "":
							w.StateCard(p, w.Bookmark, "列表加载失败", d.errText, "重试", refresh)
						case kind == librarySubscriptions:
							w.StateCard(p, w.Bookmark, "暂无订阅", "已订阅的收藏夹和合集会显示在这里", "刷新", refresh)
						default:
							w.StateCard(p, w.Bookmark, "还没有追看的作品", "打开剧集后，可在「简介」中点击「追番」或「追剧」", "刷新", refresh)
						}
					})
					return
				}
				layout := a.feedLayout(p, scroll, f, more)
				layout.Estimate = 320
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
					v := seasonVideo(it)
					desc := it.Progress
					if desc == "" {
						desc = it.NewEP.IndexShow
					}
					if desc == "" {
						desc = it.NewEP.Desc
					}
					c := w.Card{Title: it.Title, Author: desc, CoverURL: it.Cover, Duration: it.Badge, Poster: true, PosterScores: a.posterScores(it)}
					a.renderSectionCard(p, v, c, "")
				})
			})
		})
	})
}
