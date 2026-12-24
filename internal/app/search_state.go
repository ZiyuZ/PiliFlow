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
				a.toast(friendlyError(err))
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

func searchChips(list []string, choose func(string), rank bool) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true)).Children(func() {
		for i, q := range list {
			label := q
			if rank {
				label = fmt.Sprintf("%d  %s", i+1, q)
			}
			ui.Button(label).OnClick(func() { choose(q) }).Style(s.Radius(theme.RadiusPill), s.MaxWidth(320))
		}
	})
}

func (a *App) searchDiscovery(p theme.Palette, choose func(string)) {
	ui.OnCleanup(ui.Current().After(0, a.loadHotSearch))
	ui.Dynamic(func() {
		history := a.searchHistory.Get()
		if len(history) == 0 {
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Text("搜索历史").Style(theme.SectionTitle, s.TextColor(p.Text))
			ui.Spacer()
			ui.Button("清空").OnClick(confirmAction(p, "清空搜索历史", "将删除此设备保存的全部搜索词。", a.clearQueries))
		})
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8)).Children(func() {
			for _, q := range history {
				ui.Row().Style(s.Background(p.Surface), s.Radius(theme.RadiusPill), s.Align(s.Center), s.Padding(2, 6)).Children(func() {
					ui.ButtonBase().Label(q).OnClick(func() { choose(q) }).Style(s.Cursor(s.CursorPointer), s.Padding(4, 6), s.MaxWidth(250), s.TextColor(p.Text)).Children(func() { ui.Text(q).Style(theme.Body, s.MaxLines(1)) })
					w.IconButton(w.X, "删除搜索词 "+q, func() { a.forgetQuery(q) }, s.Size(22), s.TextColor(p.TextMuted))
				})
			}
		})
	})
	ui.Dynamic(func() {
		list := a.hot.Get()
		if len(list) == 0 {
			ui.Text("热门分区").Style(theme.SectionTitle, s.TextColor(p.Text))
			searchChips(categories[1:5], choose, false)
			return
		}
		ui.Text("全站热搜").Style(theme.SectionTitle, s.TextColor(p.Text))
		searchChips(list[:min(10, len(list))], choose, true)
	})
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
					a.toast("搜索建议加载失败 · " + friendlyError(err))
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
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(14)).Children(func() {
		tab := 0
		if d.userTab {
			tab = 1
		}
		w.SegmentedControl(p, []string{"视频", "UP 主"}, func() int { return tab }, func(i int) { refresh(i == 1, d.options) }, 160)
		ui.Text("搜索结果 · "+d.query).Style(theme.SectionTitle, s.TextColor(p.Text), s.MaxLines(1), s.MinWidth(0), s.Shrink(1))
	})
	if d.userTab {
		a.userResults(p, d, width, retry)
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(10), s.Align(s.Center)).Children(func() {
		orders := []string{"", "pubdate", "click", "dm", "stow"}
		w.SegmentedControl(p, []string{"综合", "最新发布", "最多播放", "最多弹幕", "最多收藏"}, func() int { return slices.Index(orders, d.options.Order) }, func(i int) { opts := d.options; opts.Order = orders[i]; refresh(false, opts) }, 400)
		durations := []string{"全部时长", "10 分钟以内", "10–30 分钟", "30–60 分钟", "60 分钟以上"}
		duration := ui.NewSignal(durations[d.options.Duration])
		ui.Select(duration, durations).Label("时长筛选").Style(s.Width(136)).OnChange(func() {
			opts := d.options
			opts.Duration = slices.Index(durations, duration.Peek())
			refresh(false, opts)
		})
		regions := append([]string{"全部分区"}, slices.Sorted(maps.Keys(bili.RegionIDs))...)
		current := regions[0]
		for _, r := range regions {
			if bili.RegionIDs[r] == d.options.TID {
				current = r
				break
			}
		}
		region := ui.NewSignal(current)
		ui.Select(region, regions).Label("分区筛选").Style(s.Width(118)).OnChange(func() { opts := d.options; opts.TID = bili.RegionIDs[region.Peek()]; refresh(false, opts) })
	})
	a.liveGrid(p, filter.ScopeSearch, "", d, width, retry)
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
		cols := 2
		if width() < 580 {
			cols = 1
		}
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
