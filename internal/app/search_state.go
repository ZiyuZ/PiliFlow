package app

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/filter"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func keyword(q string) bool {
	q = strings.Trim(strings.TrimSpace(q), "\"")
	if q == "" || strings.Contains(q, "://") || targetPrefix.MatchString(q) || localSearchPath(q) {
		return false
	}
	_, link := bili.ParseLink(q)
	return !link
}

func (a *App) resetAccountSearches() {
	a.quick.Set(false)
	for _, tab := range a.searches {
		tab.reset()
		tab.restoreQuery = ""
		tab.input.Set("")
	}
}

func (a *App) visibleQueries() []string {
	auth := a.auth.Get()
	if auth.IsBooting() || auth.Account.UID != a.historyUID || a.cfg.Get().Player.Incognito {
		return nil
	}
	return a.searchHistory.Get()
}

func (a *App) recordQuery(q string) {
	if a.cfg.Peek().Player.Incognito || a.auth.Peek().IsBooting() {
		return
	}
	a.searchHistory.Set(store.PushSearchHistory(a.searchHistory.Peek(), q, 20))
}

func (a *App) forgetQuery(q string) {
	a.searchHistory.Set(store.RemoveSearchHistory(a.searchHistory.Peek(), q))
}

func (a *App) clearQueries() { a.searchHistory.Set(nil) }

func (a *App) loadHotSearch() {
	if a.bili == nil || a.hot.Peek() != nil || a.hotSession == a.session {
		return
	}
	ctx := a.session
	a.hotSession = ctx
	go func() {
		rows, err := a.bili.FetchHotSearch(ctx)
		a.post(func() {
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				// Discovery still offers categories when trending is unavailable.
				a.hotSession = nil
				return
			}
			list := make([]string, 0, len(rows))
			for _, v := range rows {
				q := v.Keyword
				if q == "" {
					q = v.ShowName
				}
				if q != "" {
					list = append(list, q)
				}
			}
			a.hot.Set(list)
		})
	}()
}

func (a *App) autocomplete(f *feed) (func(), *ui.Signal[[]string], func(string)) {
	items := ui.NewSignalFunc([]string(nil), nil)
	var cancel context.CancelFunc
	stop := func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
	}
	start := func(q string) {
		stop()
		items.Set(nil)
		if a.bili == nil || !keyword(q) {
			return
		}
		ctx, end := context.WithCancel(a.session)
		cancel = end
		client := a.bili
		if f != nil && f.guestSearch {
			client = a.guest
		}
		go func() {
			select {
			case <-ctx.Done():
				return
			case <-time.After(220 * time.Millisecond):
			}
			rows, err := client.FetchSearchSuggest(ctx, q)
			a.post(func() {
				if ctx.Err() != nil {
					return
				}
				if err != nil {
					// Suggestions are optional. Enter still submits the query.
					return
				}
				items.Set(rows)
			})
		}()
	}
	return stop, items, start
}

func (a *App) filterSearch(f *feed, q string, kind string, opts bili.SearchOptions) {
	a.request(f, feedData{query: q, searchKind: kind, options: opts}, a.searchPage, nil)
}

func (a *App) resultView(p theme.Palette, f *feed, d *feedData, width func() float32, scroll *ui.ScrollState) {
	refresh := func(kind string, opts bili.SearchOptions) {
		scroll.ScrollTo(0, 0)
		a.filterSearch(f, d.query, kind, opts)
	}
	retry := func() { refresh(d.searchKind, d.options) }
	reset := func() { refresh("", bili.SearchOptions{Guest: d.options.Guest}) }
	filtered := d.options.Duration != 0 || d.options.TID != 0
	compact := func() bool { return d.searchKind == "" && width() < 1200 }
	ui.Row().Style(a.feedContent(), s.Wrap(compact), s.Align(s.Center), s.Gap(10), s.MinHeight(48), s.MarginBottom(18)).Children(func() {
		kinds := []string{"", "bili_user", "media_bangumi", "media_ft", "live_room", "article"}
		w.SegmentedChoice(p, []string{"视频", "UP 主", "番剧", "影视", "直播间", "专栏"}, ui.NewSignal(max(0, slices.Index(kinds, d.searchKind))), func(i int) { refresh(kinds[i], d.options) }, 382).Label("搜索结果类型")

		ui.Spacer()
		a.topButton(p, scroll)
		if d.searchKind == "" {
			ui.Row().Style(s.Gap(10), s.Align(s.Center), s.When(compact, s.Width(s.Fill), s.PaddingBottom(10))).Children(func() {
				searchFilters(p, d.options, width, func(opts bili.SearchOptions) { refresh("", opts) })
				if filtered || d.options.Order != "" {
					w.IconButton(w.RotateCcw, "重置筛选", reset, s.TextColor(p.TextMuted))
				}
			})
		}
	})
	layout := a.feedLayout(p, scroll, f, func() { a.moreSearch(f) })
	if d.searchKind != "" && d.searchKind != "bili_user" {
		switch {
		case d.loading:
			w.CompactRowSkeleton(p)
		case !d.hasItems() && d.errText != "":
			w.StateCard(p, w.Search, "搜索失败", d.errText, "重试", retry)
		case !d.hasItems():
			w.EmptyState(p, w.Search, "没有找到相关内容")
		case d.searchKind == "live_room":
			w.VirtualGrid(layout, func() int { return a.cardColumns(width()) }, func() []bili.LiveRoom { return f.state.Get().rooms }, func(v bili.LiveRoom) int64 { return v.RoomID }, func(v bili.LiveRoom) { a.roomCard(v, p) })
		case d.searchKind == "article":
			w.VirtualGrid(layout, func() int { return a.cardColumns(width()) }, func() []bili.ArticleHit { return f.state.Get().articles }, func(v bili.ArticleHit) int64 { return v.ID }, func(v bili.ArticleHit) {
				target := bili.LinkTarget{ArticleID: v.ID}
				open := func() { a.article.Set(target) }
				card := w.VideoCard(p, w.Card{Title: v.Title, Author: v.Author, CoverURL: v.Cover, Duration: "专栏"}, func(bool) { open() })
				w.ContextMenu(card, func(m *w.Menu) {
					m.Item("阅读专栏").OnClick(open)
					m.CopyText("复制专栏链接", target.ReadingURL())
					m.Item("在浏览器中打开").OnClick(func() { a.openInBrowser(target.ReadingURL()) })
				})
			})
		default:
			a.feedGrid(p, filter.ScopeSearch, "", f.state.Get, width, retry, layout)
		}
		return
	}
	if d.searchKind == "bili_user" {
		a.userResults(p, f, d, width, retry, layout)
		return
	}
	if !d.loading && len(d.items) == 0 && d.errText == "" {
		if filtered {
			w.StateCard(p, w.Search, "没有符合筛选条件的视频", "可以放宽时长或分区限制。", "重置筛选", reset)
		} else {
			w.StateCard(p, w.Search, "没有找到相关视频", "试试其他关键词，或切换到「UP 主」。", "", nil)
		}
		return
	}
	a.feedGrid(p, filter.ScopeSearch, "", f.state.Get, width, retry, layout)
}

func searchFilters(p theme.Palette, options bili.SearchOptions, width func() float32, apply func(bili.SearchOptions)) {
	orders := []string{"", "pubdate", "click", "dm", "stow"}
	labels := []string{"综合", "最新发布", "最多播放", "最多弹幕", "最多收藏"}
	order := max(0, slices.Index(orders, options.Order))
	choose := func(i int) { opts := options; opts.Order = orders[i]; apply(opts) }
	ui.DynamicOn(func() bool { return width() >= 940 }, func(wide bool) {
		if wide {
			w.SegmentedChoice(p, labels, ui.NewSignal(order), choose, 400)
			return
		}
		sig := ui.NewSignal(labels[order])
		w.Select(sig, labels).Label("排序方式").Style(s.Width(120)).OnChange(func() { choose(slices.Index(labels, sig.Peek())) })
	})
	durations := []string{"全部时长", "10 分钟以内", "10–30 分钟", "30–60 分钟", "60 分钟以上"}
	duration := ui.NewSignal(durations[options.Duration])
	w.Select(duration, durations).Label("时长筛选").Style(s.Width(136)).OnChange(func() {
		opts := options
		opts.Duration = slices.Index(durations, duration.Peek())
		apply(opts)
	})
	regions := append([]string{"全部分区"}, slices.Sorted(maps.Keys(bili.RegionIDs))...)
	current := regions[0]
	for _, r := range regions {
		if bili.RegionIDs[r] == options.TID {
			current = r
			break
		}
	}
	region := ui.NewSignal(current)
	w.Select(region, regions).Label("分区筛选").Style(s.Width(118)).OnChange(func() { opts := options; opts.TID = bili.RegionIDs[region.Peek()]; apply(opts) })
}

func (a *App) userResults(p theme.Palette, f *feed, d *feedData, width func() float32, retry func(), layout w.GridLayout) {
	if d.loading {
		ui.Column().Style(layout.Content).Children(func() {
			for range 4 {
				w.CompactRowSkeleton(p)
			}
		})
		return
	}
	if len(d.users) == 0 {
		if d.errText != "" {
			w.StateCard(p, w.User, "UP 主搜索结果加载失败", d.errText, "重试", retry)
		} else {
			w.StateCard(p, w.User, "没有匹配的 UP 主", "试试其他关键词", "", nil)
		}
		return
	}
	layout.Estimate = 117
	w.VirtualGrid(layout, func() int { return max(1, int(width()/340)) }, func() []bili.SearchUserItem {
		d := f.state.Get()
		if d == nil {
			return nil
		}
		return d.users
	}, func(u bili.SearchUserItem) int64 { return u.MID }, func(u bili.SearchUserItem) {
		ui.ButtonBase().Label(u.Name).OnClick(func() { a.openUser(u.MID, u.Name, u.Face) }).Style(theme.HoverMotion(), s.Width(s.Fill), s.Background(p.Surface), s.Hover(s.Background(p.SurfaceHover)), s.Cursor(s.CursorPointer), s.Radius(theme.RadiusMD), s.Padding(16)).Children(func() {
			w.AuthorHeaderCard(p, u.Face, u.Name, u.Sign, fmt.Sprintf("粉丝 %s  ·  投稿 %s", countLabel(u.Fans), countLabel(u.Videos)), true, nil)
		})
	})
}
