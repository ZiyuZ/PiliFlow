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
	bili            *bili.Client
	post            func(func())
	toast           func(string)
	stopDynamicPoll context.CancelFunc
	session         context.Context
	stopSession     context.CancelFunc
	lastWrite       <-chan struct{}
	feeds           map[tabs.BrowseSection]*feed
	searches        map[tabs.TabID]*feed
	freshIdx        int
}

type feedData struct {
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

type feed struct {
	state  *ui.Signal[*feedData]
	cancel context.CancelFunc
	gen    uint64
}

func newFeed() *feed { return &feed{state: ui.NewSignal((*feedData)(nil))} }

func (f *feed) reset() {
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
	f.gen++
	f.state.Set(nil)
}

// Only the main thread changes feed state. Each request owns its result until dispatch.
func (a *App) request(f *feed, initial feedData, fetch func(context.Context, *feedData) error, done func(*feedData)) {
	if f.cancel != nil {
		f.cancel()
	}
	ctx, cancel := context.WithCancel(a.session)
	f.cancel = cancel
	f.gen++
	gen := f.gen
	initial.loading = !initial.loadingMore
	initial.errText, initial.errTitle = "", ""
	f.state.Set(&initial)
	go func(result feedData) {
		err := fetch(ctx, &result)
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
					a.expireAuth(err)
				}
				result.errText = friendlyError(err)
				switch {
				case errors.Is(err, errUnsupportedLink):
					result.errTitle = "无法打开链接"
				case errors.Is(err, errResolveLink):
					result.errTitle = "链接解析失败"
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
	a.searches = make(map[tabs.TabID]*feed)
	for _, sec := range []tabs.BrowseSection{tabs.SectionHome, tabs.SectionHot, tabs.SectionLive, tabs.SectionDynamic, tabs.SectionWatchLater, tabs.SectionFavorites, tabs.SectionHistory} {
		a.feeds[sec] = newFeed()
	}
	a.watchLater.Set(nil)
}

func (a *App) reload(sec tabs.BrowseSection) { a.loadFeed(sec, 0, false) }

func (a *App) loadFeed(sec tabs.BrowseSection, folder int64, more bool) {
	a.loadPage(sec, folder, more, nil)
}
func (a *App) loadPage(sec tabs.BrowseSection, folder int64, more bool, filter *folderFilter) {
	if a.bili == nil || !a.auth.Peek().canBrowse(sec) {
		return
	}
	f := a.feeds[sec]
	var data feedData
	if sec == tabs.SectionFavorites {
		data.order = "mtime"
	}
	var baseline string
	if more && !canAppend(f.state.Peek()) {
		return
	}
	if old := f.state.Peek(); old != nil {
		if more {
			data = *old
			data.loadingMore = true
		}
		if folder != 0 {
			data.folders = old.folders
			data.folderID = folder
			if folder == old.folderID {
				data.order, data.query = old.order, old.query
			}
		}
	}
	if filter != nil {
		data.order, data.query = filter.order, filter.keyword
	}
	category := categories[a.category.Peek()]
	rid, idx := bili.RegionIDs[category], a.freshIdx
	if more && sec == tabs.SectionHome && rid == 0 {
		idx++
	}
	uid, _ := strconv.ParseInt(a.auth.Peek().Account.UID, 10, 64)
	c := a.bili
	a.request(f, data, func(ctx context.Context, d *feedData) error {
		var err error
		var rows []bili.VideoItem
		page := d.page + 1
		switch sec {
		case tabs.SectionHome:
			if rid == 0 {
				rows, err = c.HomeFeed(ctx, idx)
			} else {
				rows, err = c.RegionFeed(ctx, rid, page)
				// The legacy region endpoint can return API -400 or -404 for every partition.
				var apiErr *bili.APIError
				if errors.As(err, &apiErr) && (apiErr.Code == -404 || apiErr.Code == -400) {
					d.regionSearch = category
					rows, err = c.SearchVideos(ctx, category, page)
				}
			}
		case tabs.SectionHot:
			rows, err = c.Popular(ctx, page)
		case tabs.SectionWatchLater:
			rows, err = c.WatchLater(ctx)
		case tabs.SectionHistory:
			var m, v int64
			rows, m, v, err = c.History(ctx, d.histMax, d.histViewAt)
			if err == nil {
				d.more = (m != 0 || v != 0) && (m != d.histMax || v != d.histViewAt)
				d.histMax, d.histViewAt = m, v
			}
		case tabs.SectionFavorites:
			if d.folderID == 0 || filter != nil && filter.refresh {
				d.folders, err = c.FavFolders(ctx, uid)
				if err != nil || len(d.folders) == 0 {
					return err
				}
				if d.folderID == 0 {
					d.folderID = d.folders[0].ID
				}
			}
			rows, d.more, err = c.FavVideosQuery(ctx, d.folderID, d.order, d.query, page)
		case tabs.SectionDynamic:
			dynamic, e := c.DynamicFeedPage(ctx, d.offset)
			if e != nil {
				return e
			}
			baseline = dynamic.UpdateBaseline
			d.more = dynamic.HasMore && dynamic.Offset != "" && dynamic.Offset != d.offset
			d.offset = dynamic.Offset
			d.posts = append(d.posts[:len(d.posts):len(d.posts)], dynamic.Posts...)
			return nil
		}
		if err == nil {
			d.appendPage(rows)
			if sec != tabs.SectionHistory && sec != tabs.SectionFavorites {
				d.more = sec != tabs.SectionWatchLater && len(rows) > 0
			}
		}
		return err
	}, func(d *feedData) {
		if sec == tabs.SectionDynamic && !more && baseline != "" {
			a.setDynamicBaseline(baseline)
		}
		if sec == tabs.SectionHome && rid == 0 {
			a.freshIdx = idx
		}
		if sec == tabs.SectionWatchLater {
			videos := make([]tabs.VideoSnapshot, 0, len(d.items))
			for _, item := range d.items {
				videos = append(videos, snapshot(item))
			}
			a.watchLater.Set(videos)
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

func (a *App) liveGrid(p theme.Palette, sec tabs.BrowseSection, d *feedData, width func() float32, retry func()) {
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
		actionCard(p, icon, title, d.errText, "重试", retry)
		return
	}
	if d != nil && !d.loading && len(d.items) == 0 {
		actionCard(p, w.Compass, "暂无视频", "", "刷新", retry)
		return
	}
	if d != nil && d.regionSearch != "" {
		ui.Text("分区接口暂不可用，以下为「"+d.regionSearch+"」的搜索结果").Style(theme.Caption, s.TextColor(p.TextMuted), s.Margin(0, 0, 12))
	}
	compact := sec == tabs.SectionHot || sec == tabs.SectionWatchLater
	ui.Box().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(theme.CardGap), s.Columns(func() s.TrackList {
		if compact {
			return s.Repeat(max(1, int((width()+theme.CardGap)/460)), s.Fr(1))
		}
		return s.Repeat(max(2, int((width()+theme.CardGap)/246)), s.Fr(1))
	})).Children(func() {
		if d == nil || d.loading {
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
			return
		}
		if sec == tabs.SectionWatchLater {
			ui.Dynamic(func() { a.videoRows(p, sec, sortedLater(a.watchLater.Get(), a.watchOrder.Get())) })
			return
		}
		ui.Dynamic(func() {
			for i, item := range d.items {
				v, c := snapshot(item), liveCard(item)
				if (sec == tabs.SectionHome || sec == tabs.SectionHot) && a.blocked(v) {
					continue
				}
				if compact {
					a.videoRow(p, sec, i, v, c)
				} else {
					a.renderSectionCard(p, v, c, sec)
				}
			}
		})
	})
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
	ui.Watch(func() [2]float32 { return [2]float32{scroll.Y(), scroll.MaxY()} }, func(pos, _ [2]float32) {
		d := f.state.Peek()
		if pos[0] > 40 && pos[1] > 0 && pos[0] >= pos[1]-280 && canAppend(d) && d.errText == "" {
			trigger()
		}
	})
}

func pageFooter(p theme.Palette, d *feedData, load func()) {
	if d == nil || !d.more {
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Height(60), s.Align(s.Center), s.Gap(8)).Children(func() {
		if d.loadingMore {
			ui.Text("加载中…").Style(theme.Caption, s.TextColor(p.TextMuted))
			return
		}
		if d.errText != "" {
			ui.Text("加载失败").Style(theme.Caption, s.TextColor(p.TextMuted))
		}
		ui.Button("加载更多").OnClick(load)
	})
}
