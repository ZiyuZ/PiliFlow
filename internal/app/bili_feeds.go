package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type onlineState struct {
	bili        *bili.Client
	post        func(func())
	toast       func(string)
	session     context.Context
	stopSession context.CancelFunc
	lastWrite   <-chan struct{}
	feeds       map[tabs.BrowseSection]*feed
	searches    map[tabs.TabID]*feed
	freshIdx    int
}

type feedData struct {
	regionSearch string
	loading      bool
	errText      string
	items        []bili.VideoItem
	posts        []bili.DynamicPost
	offset       string
	more         bool
	folders      []bili.FavFolder
	folderID     int64
	query        string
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
	initial.loading = true
	initial.errText = ""
	f.state.Set(&initial)
	go func(result feedData) {
		err := fetch(ctx, &result)
		a.post(func() {
			defer cancel()
			if ctx.Err() != nil || gen != f.gen {
				return
			}
			f.cancel = nil
			result.loading = false
			if err != nil {
				if a.auth.Peek().IsSignedIn() && a.expireAuth(err) {
					return
				}
				result.errText = err.Error()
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
	for _, sec := range []tabs.BrowseSection{tabs.SectionHome, tabs.SectionHot, tabs.SectionDynamic, tabs.SectionWatchLater, tabs.SectionFavorites, tabs.SectionHistory} {
		a.feeds[sec] = newFeed()
	}
	a.watchLater.Set(nil)
}

func (a *App) reload(sec tabs.BrowseSection) { a.loadFeed(sec, 0, false) }

func (a *App) loadFeed(sec tabs.BrowseSection, folder int64, more bool) {
	f := a.feeds[sec]
	var data feedData
	if old := f.state.Peek(); old != nil {
		if more {
			data = *old
		}
		if folder != 0 {
			data.folders = old.folders
			data.folderID = folder
		}
	}
	category := categories[a.category.Peek()]
	rid, idx := bili.RegionIDs[category], a.freshIdx
	uid, _ := strconv.ParseInt(a.auth.Peek().Account.UID, 10, 64)
	c := a.bili
	a.request(f, data, func(ctx context.Context, d *feedData) error {
		var err error
		switch sec {
		case tabs.SectionHome:
			if rid == 0 {
				d.items, err = c.HomeFeed(ctx, idx)
			} else {
				d.items, err = c.RegionFeed(ctx, rid, 1)
				// The legacy region endpoint can return API -404 for every partition.
				var apiErr *bili.APIError
				if errors.As(err, &apiErr) && apiErr.Code == -404 {
					d.regionSearch = category
					d.items, err = c.SearchVideos(ctx, category, idx+1)
				}
			}
		case tabs.SectionHot:
			d.items, err = c.Popular(ctx, 1)
		case tabs.SectionWatchLater:
			d.items, err = c.WatchLater(ctx)
		case tabs.SectionHistory:
			d.items, _, _, err = c.History(ctx, 0, 0)
		case tabs.SectionFavorites:
			if d.folderID == 0 {
				d.folders, err = c.FavFolders(ctx, uid)
				if err != nil || len(d.folders) == 0 {
					return err
				}
				d.folderID = d.folders[0].ID
			}
			d.items, err = c.FavVideos(ctx, d.folderID, 1)
		case tabs.SectionDynamic:
			posts, next, hasMore, e := c.DynamicFeed(ctx, d.offset)
			if e != nil {
				return e
			}
			d.more = hasMore && next != "" && next != d.offset
			d.offset = next
			d.posts = append(d.posts[:len(d.posts):len(d.posts)], posts...)
		}
		return err
	}, func(d *feedData) {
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
	return tabs.VideoSnapshot{ID: item.BVID, BVID: item.BVID, AID: item.AID, CID: item.CID, Title: item.Title, Author: item.Author, CoverURL: item.CoverURL, DurationSec: float64(item.DurationSec)}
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
	if d != nil && d.errText != "" {
		title := sections[sec].title
		if sec == "" {
			title = "搜索"
		}
		actionCard(p, w.Compass, title+"加载失败", d.errText, "重试", retry)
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
		for i, item := range d.items {
			v, c := snapshot(item), liveCard(item)
			if compact {
				a.videoRow(p, sec, i, v, c)
			} else {
				a.renderVideoCard(p, v, c)
			}
		}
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
				a.toast("加入稍后再看失败 · " + err.Error())
				return
			}
			a.reload(tabs.SectionWatchLater)
			a.toast("已加入稍后再看")
		})
	}()
}
