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
	"github.com/ZiyuZ/PiliFlow/internal/media"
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
		return "B 站暂时限制了访问，请稍后重试"
	case code == -101:
		return "请先登录哔哩哔哩账号"
	case code == -400, code == -404:
		return "当前内容暂不可用"
	case errors.As(err, &network), strings.Contains(msg, "timeout"), strings.Contains(msg, "network"), strings.Contains(msg, "connection"), strings.Contains(msg, "offline"):
		return "网络连接异常，请检查网络后重试"
	case errors.Is(err, bili.ErrAppLogin):
		return bili.ErrAppLogin.Error()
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
	seasonType          int
	members             map[int64]bool
	rooms               []bili.LiveRoom
	area                int
	page                int
	histMax, histViewAt int64
	loadingMore         bool
	regionSearch        string
	homeCategory        int
	refreshError        string
	loading             bool
	errText, errTitle   string
	items               []bili.VideoItem
	videoIndex          map[string]int
	posts               []bili.DynamicPost
	offset              string
	more                bool
	folders             []bili.FavFolder
	folderID            int64
	query               string
	order               string
	options             bili.SearchOptions
	searchKind          string
	articles            []bili.ArticleHit
	collections         []bili.UserCollection
	users               []bili.SearchUserItem
}

func (d *feedData) hasItems() bool {
	return d != nil && (len(d.items) > 0 || len(d.posts) > 0 || len(d.rooms) > 0 || len(d.users) > 0 || len(d.seasons) > 0 || len(d.subscriptions) > 0 || len(d.articles) > 0 || len(d.collections) > 0)
}

type feed struct {
	guestSearch   bool
	autoFillPages int
	state         *ui.Signal[*feedData]
	cancel        context.CancelFunc
	gen           uint64
}

func newFeed() *feed { return &feed{state: ui.NewSignal((*feedData)(nil))} }

func (f *feed) reset() {
	f.stopRequest()
	f.autoFillPages = 0
	f.state.Set(nil)
}

func (f *feed) stopRequest() {
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
	f.gen++
}

func (a *App) request(f *feed, initial feedData, fetch func(context.Context, *feedData) error, done func(*feedData)) {
	a.requestWithContext(a.session, f, initial, fetch, done)
}

// Only the main thread changes feed state. Each request owns its result until dispatch.
func (a *App) requestWithContext(parent context.Context, f *feed, initial feedData, fetch func(context.Context, *feedData) error, done func(*feedData)) {
	f.stopRequest()
	ctx, cancel := context.WithCancel(parent)
	f.cancel = cancel
	gen := f.gen
	initial.loading = !initial.loadingMore
	initial.errText, initial.errTitle = "", ""
	// Keep a public feed visible only when replacing the same category.
	// The worker still starts with an empty page, never the visible rows.
	old := f.state.Peek()
	var retained tabs.BrowseSection
	if initial.loading && old.hasItems() {
		switch {
		case f == a.feeds[tabs.SectionHot]:
			retained = tabs.SectionHot
		case f == a.feeds[tabs.SectionHome] && old.homeCategory == initial.homeCategory:
			retained = tabs.SectionHome
		}
	}
	pending := initial
	if retained != "" {
		pending = *old
		pending.loading, pending.loadingMore = true, false
		pending.refreshError = ""
	} else if initial.loading {
		f.autoFillPages = 0
	}
	f.state.Set(&pending)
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
				if !initial.options.Guest && a.auth.Peek().IsSignedIn() && a.expireAuth(err) {
					if gen != f.gen {
						return
					}
					retained = ""
				}
				if retained != "" {
					previous := pending
					previous.loading = false
					previous.refreshError = friendlyError(err)
					f.state.Set(&previous)
					return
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
			if retained != "" {
				f.autoFillPages = 0
				scroll := a.scroll[retained]
				if retained == tabs.SectionHome && pending.homeCategory == 0 && result.hasItems() {
					y := a.tabs.BrowseScroll[retained]
					if scroll != nil {
						y = scroll.Y()
					}
					a.recommendations.remember(&pending, y)
				}
				a.tabs.BrowseScroll[retained] = 0
				if scroll != nil {
					scroll.ScrollTo(0, 0)
				}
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

func (a *App) feedGrid(p theme.Palette, scope filter.Scope, sec tabs.BrowseSection, get func() *feedData, width func() float32, retry func(), layouts ...w.GridLayout) {
	layout := w.GridLayout{Estimate: 246}
	if len(layouts) > 0 {
		layout = layouts[0]
	}
	// Immutable pages share their backing arrays across loading and error
	// transitions. Only the toolbar and footer need to observe those changes.
	get = ui.NewMemoFunc(get, sameGridRows).Get
	// Keep the grid mounted across pagination, rebuilding its shell only
	// for loading, empty, error or region-fallback transitions.
	type phase struct {
		ready   bool
		seasons bool
		empty   *feedData
		region  string
	}
	ui.DynamicOn(func() phase {
		d := get()
		if d == nil || len(d.items)+len(d.seasons) == 0 {
			return phase{empty: d}
		}
		return phase{ready: true, seasons: len(d.seasons) > 0, region: d.regionSearch}
	}, func(_ phase) {
		a.gridBody(p, scope, sec, get, width, retry, layout)
	})
}

func sameGridRows(a, b *feedData) bool {
	if a == nil || b == nil || a.regionSearch != b.regionSearch {
		return false
	}
	if len(a.items) > 0 && len(a.items) == len(b.items) {
		return &a.items[0] == &b.items[0]
	}
	return len(a.seasons) > 0 && len(a.seasons) == len(b.seasons) && &a.seasons[0] == &b.seasons[0]
}

func (a *App) posterColumns(width float32) int {
	available := a.effectiveContentWidth(width) + theme.CardGap
	return max(1, int(available/(a.cardBaseWidth()*.6+theme.CardGap)+.5))
}
func skeletonGrid(content s.Attr, cols func() int, count int, render func()) {
	ui.Box().Style(s.Width(s.Fill), content, s.Align(s.Start), s.Gap(theme.CardGap), s.Columns(func() s.TrackList { return s.Repeat(cols(), s.Fr(1)) })).Children(func() {
		for range count {
			render()
		}
	})
}

func (a *App) gridBody(p theme.Palette, scope filter.Scope, sec tabs.BrowseSection, get func() *feedData, width func() float32, retry func(), layout w.GridLayout) {
	d := ui.Untrack(get)
	posters := d != nil && d.seasonType != 0
	posterCols := func() int { return a.posterColumns(width()) }
	if d != nil && len(d.seasons) > 0 {
		a.posterGrid(p, get, posterCols, layout, scope, sec)
		return
	}
	if d != nil && len(d.items) == 0 && d.errText != "" {
		title, icon := sections[sec].title+"加载失败", sections[sec].icon
		if sec == tabs.SectionHome && a.category.Peek() != 0 {
			title = categories[a.category.Peek()] + "加载失败"
		} else if sec == "" {
			title, icon = "搜索结果加载失败", w.Search
			if d.errTitle != "" {
				title = d.errTitle
			}
		}
		w.StateCard(p, icon, title, d.errText, "重试", retry)
		return
	}
	if d != nil && !d.loading && len(d.items) == 0 {
		if sec == tabs.SectionHistory && d.query != "" {
			w.StateCard(p, w.Search, "没有找到相关观看记录", "请尝试其他关键词", "刷新", retry)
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
		ui.Text("暂时无法加载该分区，以下是「"+d.regionSearch+"」的搜索结果").Style(layout.Content, theme.Caption, s.TextColor(p.TextMuted), s.Margin(0, 0, 12))
	}
	layout.AnimateMoves = sec == tabs.SectionFavorites || sec == tabs.SectionHistory || sec == tabs.SectionWatchLater
	compact := sec == tabs.SectionHot || sec == tabs.SectionWatchLater
	cols := func() int {
		if posters {
			return posterCols()
		}
		if compact {
			return max(1, int((a.effectiveContentWidth(width())+theme.CardGap)/460))
		}
		return a.cardColumns(width())
	}
	if compact {
		layout.Estimate = 110
	}
	if d == nil || d.loading && len(d.items) == 0 {
		switch {
		case compact:
			n := 8
			if sec == tabs.SectionWatchLater {
				n = 6
			}
			skeletonGrid(layout.Content, cols, n, func() { w.CompactRowSkeleton(p) })
		case posters:
			skeletonGrid(layout.Content, cols, 16, func() { w.PosterCardSkeleton(p) })
		default:
			skeletonGrid(layout.Content, cols, 12, func() { w.VideoCardSkeleton(p) })
		}
		return
	}
	if sec == tabs.SectionWatchLater {
		videos := ui.NewMemoFunc(a.laterVideos, nil)
		ui.Show(func() bool { return len(videos.Get()) == 0 }, func() { w.EmptyState(p, w.Search, "没有匹配的待看视频") })
		w.VirtualGrid(layout, cols, videos.Get, func(v media.Video) string { return v.ID }, func(v media.Video) {
			c := card(v)
			if i, ok := d.videoIndex[v.BVID]; ok {
				item := d.items[i]
				c.Progress = a.historyBar(v, listProgress(item), item.ViewedAt)
			}
			a.videoRow(p, sec, 0, v, c)
		})
		return
	}
	type rowKey struct {
		bvid  string
		index int
	}
	type row struct {
		key  rowKey
		item bili.VideoItem
	}
	library := sec == tabs.SectionHistory || sec == tabs.SectionFavorites
	rows := ui.NewMemoFunc(func() []row {
		d := get()
		if d == nil {
			return nil
		}
		out := make([]row, 0, len(d.items))
		for i, item := range d.items {
			v := snapshot(item)
			if sec == tabs.SectionHistory && a.unfinished.Get() {
				fraction := a.historyBar(v, listProgress(item), item.ViewedAt)()
				if fraction >= 1 || fraction <= 0 {
					continue
				}
			}
			if a.filteredCard(scope, v, item, sec == tabs.SectionHome || sec == tabs.SectionFavorites || sec == "" && scope == "") {
				continue
			}
			// Keep surviving library cards mounted when an earlier one is
			// removed. A hot-list rank, in contrast, depends on its position.
			key := rowKey{index: i}
			if library && item.BVID != "" {
				key = rowKey{bvid: item.BVID}
			}
			out = append(out, row{key, item})
		}
		return out
	}, nil)
	w.VirtualGrid(layout, cols, rows.Get, func(r row) rowKey { return r.key }, func(r row) {
		i, item := r.key.index, r.item
		v, c := snapshot(item), a.videoItemCard(item)
		if compact {
			a.videoRow(p, sec, i, v, c)
		} else {
			a.renderSectionCard(p, v, c, sec)
		}
	})
	if scope == filter.ScopeSearch || !compact {
		ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
			ui.Text("所有视频都已被过滤").Style(theme.Body, s.TextColor(p.TextMuted), s.AlignSelf(s.Center), s.Padding(12))
		})
	}
}

func (a *App) addWatchLater(v media.Video) {
	if !a.auth.Peek().IsSignedIn() {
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

// Merge into a fresh snapshot, preserving order and the first copy of each
// item. Each feed decides which rows are eligible and what identifies them.
func mergePage[T any, K comparable](old, rows []T, key func(T) (K, bool)) []T {
	if len(rows) == 0 {
		return old
	}
	seen := make(map[K]bool, len(old)+len(rows))
	for _, item := range old {
		id, _ := key(item)
		seen[id] = true
	}
	var zero K
	out := old
	for _, row := range rows {
		id, keep := key(row)
		if !keep || id != zero && seen[id] {
			continue
		}
		if len(out) == len(old) {
			out = make([]T, len(old), len(old)+len(rows))
			copy(out, old)
		}
		seen[id] = true
		out = append(out, row)
	}
	return out
}

func (d *feedData) appendPage(rows []bili.VideoItem) {
	d.items = mergePage(d.items, rows, func(v bili.VideoItem) (string, bool) { return v.BVID, true })
	d.page++
}

func (d *feedData) indexVideos() {
	d.videoIndex = make(map[string]int, len(d.items))
	for i, v := range d.items {
		d.videoIndex[v.BVID] = i
	}
}

func canAppend(d *feedData) bool { return d != nil && d.more && !d.loading && !d.loadingMore }

func watchScrollBottom(scroll *ui.ScrollState, f *feed, trigger func()) {
	watchNearBottom(scroll, f, trigger)
	size := ui.Current().Size()
	watchAutoFill(f, func() bool {
		return size.Get().Height > 0 && scroll.MaxY() <= 40 && f.autoFillPages < 3
	}, trigger)
}

func watchNearBottom(scroll *ui.ScrollState, f *feed, trigger func()) {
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
}

func watchAutoFill(f *feed, needsMore func() bool, trigger func()) {
	ctx := ui.Current()
	eligible := func() bool {
		d := f.state.Get()
		return d.hasItems() && canAppend(d) && d.errText == "" && d.refreshError == "" && needsMore()
	}
	ui.Effect(func() {
		if eligible() {
			ui.OnCleanup(ctx.After(80*time.Millisecond, func() {
				if eligible() {
					f.autoFillPages++
					trigger()
				}
			}))
		}
	})
}

func listProgress(item bili.VideoItem) float32 {
	progress := media.Fraction(float64(item.ProgressSec), float64(item.DurationSec))
	if item.PlaybackPercent > 0 {
		progress = float32(min(1, item.PlaybackPercent/100))
	}
	return progress
}

func snapshot(item bili.VideoItem) media.Video {
	return media.Video{
		Identity: media.Submission(item.BVID, item.AID, item.CID),
		Metadata: media.Metadata{Title: item.Title, Author: item.Author, AuthorMID: item.AuthorMID, CoverURL: item.CoverURL, DurationSec: float64(item.DurationSec), ChargingExclusive: item.ChargingExclusive},
	}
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

func (a *App) videoItemCard(item bili.VideoItem) w.Card {
	v := snapshot(item)
	c := card(v)
	c.Progress = a.historyBar(v, listProgress(item), item.ViewedAt)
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
		w.PageFooter(p, d.loading || d.loadingMore, d.errText != "", load)
	}
}
