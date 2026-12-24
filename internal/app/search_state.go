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
	if _, ok := bili.ParseLiveTarget(q); ok {
		return false
	}
	_, link := parseVideoLink(q)
	return !link
}

func (a *App) recordQuery(q string) {
	if a.cfg.Peek().Player.Incognito {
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

func (a *App) autocomplete() (func(), *ui.Signal[[]string], func(string)) {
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
		go func() {
			select {
			case <-ctx.Done():
				return
			case <-time.After(220 * time.Millisecond):
			}
			rows, err := a.bili.FetchSearchSuggest(ctx, q)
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

func (a *App) filterSearch(f *feed, q string, users bool, opts bili.SearchOptions) {
	a.request(f, feedData{query: q, userTab: users, options: opts}, a.searchPage, nil)
}

func (a *App) resultView(p theme.Palette, f *feed, d *feedData, width func() float32, scroll *ui.ScrollState) {
	refresh := func(users bool, opts bili.SearchOptions) {
		scroll.ScrollTo(0, 0)
		a.filterSearch(f, d.query, users, opts)
	}
	retry := func() { refresh(d.userTab, d.options) }
	reset := func() { refresh(false, bili.SearchOptions{}) }
	filtered := d.options.Duration != 0 || d.options.TID != 0
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.Hairline), s.MarginBottom(18)).Children(func() {
		for i, label := range []string{"视频", "UP 主"} {
			users := i == 1
			tab := ui.ButtonBase().Label(label).Style(s.Height(48), s.Padding(0, 12), s.Align(s.Center), s.Justify(s.Center),
				s.TextColor(p.TextMuted), s.Cursor(s.CursorPointer), s.Hover(s.TextColor(p.AccentText)))
			if users == d.userTab {
				tab.Style(s.TextColor(p.Text), s.BorderWidth(0, 0, 3, 0), s.BorderColor(p.Accent), s.PaddingTop(3))
			} else {
				tab.OnClick(func() { refresh(users, d.options) })
			}
			tab.Children(func() { ui.Text(label).Style(s.FontSize(16), s.FontWeight(600)) })
		}
		if !d.userTab {
			ui.Spacer()
			searchFilters(p, d.options, width, func(opts bili.SearchOptions) { refresh(false, opts) })
			if filtered || d.options.Order != "" {
				w.IconButton(w.RotateCcw, "重置筛选", reset, s.TextColor(p.TextMuted))
			}
		}
	})
	if d.userTab {
		a.userResults(p, d, width, retry)
		return
	}
	if !d.loading && len(d.items) == 0 && d.errText == "" {
		if filtered {
			w.StateCard(p, w.Search, "没有符合筛选条件的视频", "可以放宽时长或分区限制。", "清除筛选", reset)
		} else {
			w.StateCard(p, w.Search, "没有找到相关视频", "试试其他关键词，或切换到 UP 主。", "", nil)
		}
		return
	}
	a.liveGrid(p, filter.ScopeSearch, "", d, width, retry)
}

func searchFilters(p theme.Palette, options bili.SearchOptions, width func() float32, apply func(bili.SearchOptions)) {
	orders := []string{"", "pubdate", "click", "dm", "stow"}
	labels := []string{"综合", "最新发布", "最多播放", "最多弹幕", "最多收藏"}
	order := max(0, slices.Index(orders, options.Order))
	choose := func(i int) { opts := options; opts.Order = orders[i]; apply(opts) }
	ui.DynamicOn(func() bool { return width() >= 940 }, func(wide bool) {
		if wide {
			w.SegmentedControl(p, labels, func() int { return order }, choose, 400)
			return
		}
		sig := ui.NewSignal(labels[order])
		ui.Select(sig, labels).Label("排序方式").Style(s.Width(120)).OnChange(func() { choose(slices.Index(labels, sig.Peek())) })
	})
	durations := []string{"全部时长", "10 分钟以内", "10–30 分钟", "30–60 分钟", "60 分钟以上"}
	duration := ui.NewSignal(durations[options.Duration])
	ui.Select(duration, durations).Label("时长筛选").Style(s.Width(136)).OnChange(func() {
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
	ui.Select(region, regions).Label("分区筛选").Style(s.Width(118)).OnChange(func() { opts := options; opts.TID = bili.RegionIDs[region.Peek()]; apply(opts) })
}

func (a *App) userResults(p theme.Palette, d *feedData, width func() float32, retry func()) {
	if d.loading {
		for range 4 {
			w.CompactRowSkeleton(p)
		}
		return
	}
	if len(d.users) == 0 {
		if d.errText != "" {
			actionCard(p, w.User, "UP 主加载失败", d.errText, "重试", retry)
		} else {
			w.StateCard(p, w.User, "没有匹配的 UP 主", "试试其他关键词", "", nil)
		}
		return
	}
	ui.Box().Style(s.Width(s.Fill), s.Gap(14), s.Columns(func() s.TrackList {
		cols := max(1, int(width()/340))
		return s.Repeat(cols, s.Fr(1))
	})).Children(func() {
		for _, u := range d.users {
			ui.ButtonBase().Label(u.Name).OnClick(func() { a.openUser(u.MID, u.Name, u.Face) }).Style(s.Width(s.Fill), s.Background(p.Surface), s.Hover(s.Background(p.SurfaceHover)), s.Cursor(s.CursorPointer), s.Radius(theme.RadiusMD), s.Padding(16)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(14)).Children(func() {
					ui.Box().Style(s.Size(52), s.Shrink(0), s.Radius(26), s.Overflow(s.Clip), s.Background(p.AccentSoft), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						if u.Face != "" {
							w.RemoteImage(u.Face, 120)
						} else {
							ui.Icon(w.User).Style(s.Size(26), s.TextColor(p.AccentText))
						}
					})
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
						ui.Text(u.Name).Style(theme.CardTitle, s.TextColor(p.Text), s.MaxLines(1))
						if u.Sign != "" {
							ui.Text(u.Sign).Style(theme.Caption, s.TextColor(p.TextSecondary), s.MaxLines(1))
						}
						ui.Text(fmt.Sprintf("粉丝 %s  ·  投稿 %s", countLabel(u.Fans), countLabel(u.Videos))).Style(theme.Caption, s.TextColor(p.TextMuted))
					})
				})
			})
		}
	})
}
