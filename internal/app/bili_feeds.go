package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/filter"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func friendlyError(err error) string {
	if err == nil {
		return ""
	}
	var reason bili.PlaybackRestriction
	if errors.As(err, &reason) {
		return reason.Error()
	}
	var api *bili.APIError
	var network net.Error
	msg := strings.ToLower(err.Error())
	var code int
	if errors.As(err, &api) {
		code = api.Code
	} else if fields := strings.Fields(strings.TrimPrefix(msg, "bili:")); len(fields) > 0 {
		code, _ = strconv.Atoi(fields[0])
	}
	switch {
	case code == -352, strings.Contains(msg, "http 412"):
		return "触发平台频控校验，请稍后重试或登录后查看"
	case code == -101:
		return "需要登录哔哩哔哩账号"
	case code == -400, code == -404:
		return "当前内容暂不可用"
	case errors.As(err, &network), strings.Contains(msg, "timeout"), strings.Contains(msg, "network"), strings.Contains(msg, "connection"), strings.Contains(msg, "offline"):
		return "网络连接异常，请检查网络后重试"
	case errors.Is(err, errUnsupportedLink):
		return errUnsupportedLink.Error()
	case errors.Is(err, errResolveLink):
		return errResolveLink.Error()
	}
	return "请求失败，请稍后重试"
}

type onlineState struct {
	bili  *bili.Client
	post  func(func())
	toast func(string)
}

type feedData struct {
	subscriptions       []bili.Subscription
	seasons             []bili.SeasonBrief
	members             map[int64]bool
	rooms               []bili.LiveRoom
	area                int
	page                int
	histMax, histViewAt int64
	loadingMore         bool
	regionSearch        string
	loading             bool
	errText, errTitle   string
	items               []bili.VideoItem
	posts               []bili.DynamicPost
	offset              string
	more                bool
	folders             []bili.FavFolder
	folderID            int64
	query               string
	order               string
	options             bili.SearchOptions
	userTab             bool
	users               []bili.SearchUserItem
}

func (d *feedData) hasItems() bool {
	return d != nil && (len(d.items) > 0 || len(d.posts) > 0 || len(d.rooms) > 0 || len(d.users) > 0 || len(d.seasons) > 0 || len(d.subscriptions) > 0)
}

type feed struct {
	autoFillPages int
	state         *ui.Signal[*feedData]
	cancel        context.CancelFunc
	gen           uint64
}

func newFeed() *feed { return &feed{state: ui.NewSignal((*feedData)(nil))} }

func (f *feed) reset() {
	f.autoFillPages = 0
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
	f.gen++
	f.state.Set(nil)
}

func (a *App) request(f *feed, initial feedData, fetch func(context.Context, *feedData) error, done func(*feedData)) {
	a.requestWithContext(a.session, f, initial, fetch, done)
}

// Only the main thread changes feed state. Each request owns its result until dispatch.
func (a *App) requestWithContext(parent context.Context, f *feed, initial feedData, fetch func(context.Context, *feedData) error, done func(*feedData)) {
	if f.cancel != nil {
		f.cancel()
	}
	ctx, cancel := context.WithCancel(parent)
	f.cancel = cancel
	f.gen++
	gen := f.gen
	initial.loading = !initial.loadingMore
	if initial.loading {
		f.autoFillPages = 0
	}
	initial.errText, initial.errTitle = "", ""
	f.state.Set(&initial)
	go func(result feedData) {
		err := fetch(ctx, &result)
		if ctx.Err() != nil {
			return
		}
		a.post(func() {
			defer cancel()
			if ctx.Err() != nil || gen != f.gen {
				return
			}
			f.cancel = nil
			if err != nil && initial.loadingMore {
				result = initial
			}
			result.loading, result.loadingMore = false, false
			if err != nil {
				if a.auth.Peek().IsSignedIn() {
					if a.expireAuth(err) && gen != f.gen {
						return
					}
				}
				result.errText = friendlyError(err)
				switch {
				case errors.Is(err, errUnsupportedLink):
					result.errTitle = "无法打开链接"
				case errors.Is(err, errResolveLink):
					result.errTitle = "链接解析失败"
				}
			}
			if f == a.feeds[tabs.SectionFavorites] && (err == nil || result.folders != nil) {
				a.countFavorites(result.folders)
			}
			f.state.Set(&result)
			if err == nil && done != nil {
				done(&result)
			}
		})
	}(initial)
}

func (a *App) SetBili(client *bili.Client, dispatch func(func())) {
	if client == nil {
		return
	}
	if dispatch == nil {
		dispatch = mygo.RunOnMain
	}
	a.bili, a.post = client, dispatch
	a.toast = func(string) {}
	a.session, a.stopSession = context.WithCancel(context.Background())
	a.feeds = make(map[tabs.BrowseSection]*feed)
	for _, sec := range []tabs.BrowseSection{tabs.SectionHome, tabs.SectionHot, tabs.SectionLive, tabs.SectionDynamic, tabs.SectionWatchLater, tabs.SectionFavorites, tabs.SectionHistory} {
		a.feeds[sec] = newFeed()
	}
	a.liveFeed = a.feeds[tabs.SectionLive]
	a.followedLive = newFeed()
	a.setWatchLater(nil)
	a.watchLaterCount.Set(-1)
}

func (a *App) reload(sec tabs.BrowseSection) { a.loadFeed(sec, 0, false) }

func (a *App) loadFeed(sec tabs.BrowseSection, folder int64, more bool) {
	a.loadPage(sec, folder, more, nil)
}

func (a *App) liveGrid(p theme.Palette, scope filter.Scope, sec tabs.BrowseSection, d *feedData, width func() float32, retry func()) {
	a.feedGrid(p, scope, sec, func() *feedData { return d }, width, retry)
}

func (a *App) feedGrid(p theme.Palette, scope filter.Scope, sec tabs.BrowseSection, get func() *feedData, width func() float32, retry func(), layouts ...w.GridLayout) {
	layout := w.GridLayout{Estimate: 246}
	if len(layouts) > 0 {
		layout = layouts[0]
	}
	// Keep the grid mounted across pagination, rebuilding its shell only
	// for loading, empty, error or region-fallback transitions.
	type phase struct {
		ready  bool
		empty  *feedData
		region string
	}
	ui.DynamicOn(func() phase {
		d := get()
		if d == nil || d.loading || len(d.items) == 0 {
			return phase{empty: d}
		}
		return phase{ready: true, region: d.regionSearch}
	}, func(_ phase) {
		a.gridBody(p, scope, sec, get, width, retry, layout)
	})
}

func (a *App) gridBody(p theme.Palette, scope filter.Scope, sec tabs.BrowseSection, get func() *feedData, width func() float32, retry func(), layout w.GridLayout) {
	d := ui.Untrack(get)
	if d != nil && len(d.items) == 0 && d.errText != "" {
		title, icon := sections[sec].title+"加载失败", sections[sec].icon
		if sec == tabs.SectionHome && a.category.Peek() != 0 {
			title = categories[a.category.Peek()] + "加载失败"
		} else if sec == "" {
			title, icon = "搜索加载失败", w.Search
			if d.errTitle != "" {
				title = d.errTitle
			}
		}
		w.StateCard(p, icon, title, d.errText, "重试", retry)
		return
	}
	if d != nil && !d.loading && len(d.items) == 0 {
		if sec == tabs.SectionHistory && d.query != "" {
			w.StateCard(p, w.Search, "没有匹配的观看记录", "请尝试其他关键词", "刷新", retry)
			return
		}
		icon := sections[sec].icon
		if sec == "" {
			icon = w.Search
		}
		w.StateCard(p, icon, "暂无视频", "", "刷新", retry)
		return
	}
	if d != nil && d.regionSearch != "" {
		ui.Text("分区接口暂不可用，以下为「"+d.regionSearch+"」的搜索结果").Style(layout.Content, theme.Caption, s.TextColor(p.TextMuted), s.Margin(0, 0, 12))
	}
	compact := sec == tabs.SectionHot || sec == tabs.SectionWatchLater
	cols := func() int {
		if compact {
			return max(1, int((a.effectiveContentWidth(width())+theme.CardGap)/460))
		}
		return a.cardColumns(width())
	}
	if compact {
		layout.Estimate = 110
	}
	if d == nil || d.loading {
		ui.Box().Style(s.Width(s.Fill), layout.Content, s.Align(s.Start), s.Gap(theme.CardGap), s.Columns(func() s.TrackList { return s.Repeat(cols(), s.Fr(1)) })).Children(func() {
			if compact {
				n := 8
				if sec == tabs.SectionWatchLater {
					n = 6
				}
				for range n {
					w.CompactRowSkeleton(p)
				}
			} else {
				for range 12 {
					w.VideoCardSkeleton(p)
				}
			}
		})
		return
	}
	if sec == tabs.SectionWatchLater {
		videos := ui.NewMemoFunc(func() []tabs.VideoSnapshot { return sortedLater(a.watchLater.Get(), a.watchOrder.Get()) }, nil)
		w.VirtualGrid(layout, cols, videos.Get, func(v tabs.VideoSnapshot) string { return v.ID }, func(v tabs.VideoSnapshot) { a.videoRow(p, sec, 0, v, card(v)) })
		return
	}
	type row struct {
		index int
		item  bili.VideoItem
	}
	rows := ui.NewMemoFunc(func() []row {
		d := get()
		if d == nil {
			return nil
		}
		out := make([]row, 0, len(d.items))
		for i, item := range d.items {
			if !a.blockedIn(scope, snapshot(item)) {
				out = append(out, row{i, item})
			}
		}
		return out
	}, nil)
	w.VirtualGrid(layout, cols, rows.Get, func(r row) int { return r.index }, func(r row) {
		i, item := r.index, r.item
		v, c := snapshot(item), liveCard(item)
		if sec == tabs.SectionHistory {
			c.Progress = a.historyBar(v, watchedFraction(float64(item.ProgressSec), v.DurationSec), item.ViewedAt)
		}
		if compact {
			a.videoRow(p, sec, i, v, c)
		} else {
			a.renderSectionCard(p, v, c, sec)
		}
	})
	if scope == filter.ScopeSearch {
		ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
			ui.Text("视频已全部过滤").Style(theme.Body, s.TextColor(p.TextMuted))
		})
	}
}

func (a *App) addWatchLater(v tabs.VideoSnapshot) {
	if !a.auth.Peek().CanWatchLater() {
		a.loginOpen.Set(true)
		return
	}
	ctx := a.session
	go func() {
		err := a.bili.AddWatchLater(ctx, v.BVID)
		a.post(func() {
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				if a.expireAuth(err) {
					return
				}
				a.toast("加入稍后再看失败 · " + friendlyError(err))
				return
			}
			a.reload(tabs.SectionWatchLater)
			a.toast("已加入稍后再看")
		})
	}()
}

func (d *feedData) appendPage(rows []bili.VideoItem) {
	seen := make(map[string]bool, len(d.items)+len(rows))
	out := make([]bili.VideoItem, 0, len(d.items)+len(rows))
	for _, batch := range [][]bili.VideoItem{d.items, rows} {
		for _, v := range batch {
			if v.BVID != "" && seen[v.BVID] {
				continue
			}
			seen[v.BVID] = true
			out = append(out, v)
		}
	}
	d.items = out
	d.page++
}

func canAppend(d *feedData) bool { return d != nil && d.more && !d.loading && !d.loadingMore }

func watchScrollBottom(scroll *ui.ScrollState, f *feed, trigger func()) {
	ui.Watch(func() [2]float32 { return [2]float32{scroll.Y(), scroll.MaxY()} }, func(pos, prev [2]float32) {
		if pos[0] != prev[0] {
			f.autoFillPages = 0
		}
		d := f.state.Peek()
		// Moving away from the footer (including a smooth jump to the top) cannot request another page.
		if pos[0] >= prev[0] && pos[0] > 40 && pos[1] > 0 && pos[0] >= pos[1]-280 && canAppend(d) && d.errText == "" {
			trigger()
		}
	})
	ctx := ui.Current()
	size := ctx.Size()
	eligible := func() bool {
		d := f.state.Get()
		return d.hasItems() && canAppend(d) && d.errText == "" && scroll.MaxY() <= 40 && f.autoFillPages < 3
	}
	ui.Effect(func() {
		viewport := size.Get()
		if viewport.Height > 0 && eligible() {
			ui.OnCleanup(ctx.After(80*time.Millisecond, func() {
				if eligible() {
					f.autoFillPages++
					trigger()
				}
			}))
		}
	})
}

func snapshot(item bili.VideoItem) tabs.VideoSnapshot {
	return tabs.VideoSnapshot{ID: item.BVID, BVID: item.BVID, AID: item.AID, CID: item.CID, Title: item.Title, Author: item.Author, AuthorMID: item.AuthorMID, CoverURL: item.CoverURL, DurationSec: float64(item.DurationSec)}
}

func countLabel(n int64) string {
	if n >= 100000000 {
		return fmt.Sprintf("%.1f亿", float64(n)/1e8)
	}
	if n >= 10000 {
		return fmt.Sprintf("%.1f万", float64(n)/1e4)
	}
	return strconv.FormatInt(n, 10)
}

func liveCard(item bili.VideoItem) w.Card {
	c := card(snapshot(item))
	if item.Views > 0 {
		c.Views = countLabel(item.Views)
	}
	if item.PubDate > 0 {
		c.Date = time.Unix(item.PubDate, 0).Format("2006-01-02")
	}
	return c
}

func pageFooter(p theme.Palette, d *feedData, load func()) {
	if d != nil && d.more {
		w.PageFooter(p, d.loadingMore, d.errText != "", load)
	}
}
