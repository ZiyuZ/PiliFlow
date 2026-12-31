package app

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo/ui"
)

type feedController struct {
	cloudRules        *ui.Signal[*bili.DanmakuRules]
	cloudSync         *ui.Signal[cloudSyncState]
	cancelRules       context.CancelFunc
	social            *socialState
	favoritesCount    *ui.Signal[int]
	folderRequest     context.CancelFunc
	feeds             map[tabs.BrowseSection]*feed
	searches          map[tabs.TabID]*searchTab
	users             map[tabs.TabID]*userSpaceState
	recommendations   homeBatches
	homeViewport      ui.Size
	waitHomeLayout    bool
	waitHomeAuth      bool
	dynamicFilter     *ui.Signal[int]
	liveFollowedStrip *ui.ScrollState
	dynamicUnread     *ui.Signal[int]
	dynamicBaseline   string
	dynamicMarks      []store.DynamicMark
	activeReading     *dynamicReading
	dismissedBVIDs    map[string]bool

	filterVersion          *ui.Signal[int]
	watchOrder             *ui.Signal[string]
	paused, libraryBusy    *ui.Signal[bool]
	libraryGen             uint64
	pauseGen               uint64
	hot                    *ui.Signal[[]string]
	hotSession             context.Context
	searchHistory          *ui.Signal[[]string]
	stopDynamicPoll        context.CancelFunc
	watchQuery             *ui.Signal[string]
	guest                  *bili.Client
	category               *ui.Signal[int]
	liveFeed, followedLive *feed
}

func newFeedController() feedController {
	return feedController{
		cloudRules:     ui.NewSignal((*bili.DanmakuRules)(nil)),
		cloudSync:      ui.NewSignal(cloudSyncState{}),
		social:         newSocial(),
		favoritesCount: ui.NewSignal(-1),
		searches:       make(map[tabs.TabID]*searchTab),
		category:       ui.NewSignal(0), watchQuery: ui.NewSignal(""), guest: bili.NewClient(),
		dismissedBVIDs:    make(map[string]bool),
		filterVersion:     ui.NewSignal(0),
		dynamicFilter:     ui.NewSignal(0),
		liveFollowedStrip: ui.NewScrollState(),
		dynamicUnread:     ui.NewSignal(0),

		users:         make(map[tabs.TabID]*userSpaceState),
		searchHistory: ui.NewSignalFunc([]string(nil), nil),
		hot:           ui.NewSignalFunc([]string(nil), nil),
		watchOrder:    ui.NewSignal("默认顺序"),
		paused:        ui.NewSignal(false),
		libraryBusy:   ui.NewSignal(false),
	}
}

// These are PGC season types. Search still uses the separate archive IDs.
var homeSeasonTypes = map[string]int{"番剧": 1, "国创": 4}

func (a *App) loadPage(sec tabs.BrowseSection, folder int64, more bool, filter *folderFilter) {
	if a.bili == nil || !a.auth.Peek().canBrowse(sec) {
		return
	}
	f := a.feeds[sec]
	if f == nil {
		return
	}
	var data feedData
	if sec == tabs.SectionFavorites {
		data.order = "mtime"
	}
	var baseline string
	old := f.state.Peek()
	if more && !canAppend(old) {
		return
	}
	if old != nil {
		if sec == tabs.SectionHistory {
			data.query = old.query
		}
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
	category := categories[0]
	if i := a.category.Peek(); i >= 0 && i < len(categories) {
		category = categories[i]
	}
	rid, idx := bili.RegionIDs[category], 0
	if sec == tabs.SectionHome {
		// Wait for account restoration before choosing a feed that requires login.
		a.waitHomeAuth = rid == 0 && a.cfg.Peek().Navigation.HomeSource == "关注投稿" && a.auth.Peek().IsBooting() && a.bili.IsLoggedIn()
		if a.waitHomeAuth {
			f.stopRequest()
			f.state.Set(&feedData{loading: true})
			return
		}
		data.homeCategory = a.category.Peek()
		data.seasonType = homeSeasonTypes[category]
		same := old.hasItems() && old.homeCategory == data.homeCategory
		if more && !same {
			return
		}
		// Only commit the recommendation cursor on success. A retry uses
		// the same page even after a rapid burst of refreshes.
		if rid == 0 && same {
			idx = a.recommendations.freshIdx + 1
		} else if data.seasonType != 0 && same && old.more {
			data.page = old.page
		}
	}
	uid, _ := strconv.ParseInt(a.auth.Peek().Account.UID, 10, 64)
	source := a.social.source.Peek()
	c := a.bili
	homeSource := a.recommendationSource()
	layout := bili.HomeRequest{Protocol: a.cfg.Peek().Navigation.HomeProtocol}
	if sec == tabs.SectionHome && rid == 0 && layout.Protocol == "desktop" {
		if a.homeViewport.Width <= 0 {
			a.waitHomeLayout = true
			return
		}
		layout.Columns, layout.Rows = a.homeGridSize()
	}
	rules := a.cfg.Peek().Filter
	if sec == tabs.SectionHome && rid == 0 && homeSource == "游客推荐" {
		c = a.guest
		data.options.Guest = true
	}
	a.request(f, data, func(ctx context.Context, d *feedData) error {
		var err error
		var rows []bili.VideoItem

		switch sec {
		case tabs.SectionHome:
			if d.seasonType != 0 {
				items, next, err := c.SeasonIndex(ctx, d.seasonType, d.page+1)
				if err == nil {
					d.appendSeasons(items, next)
				}
				return err
			}
			rows, d.more, err = loadHome(ctx, c, d, category, rid, idx, homeSource, layout, more)
			if err == nil && rules.Scopes.Home {
				if len(rules.HomeRegions) > 0 {
					c.FillHomeRegions(ctx, rows)
				}
				if rules.HomeExemptFollowing && uid > 0 && !d.options.Guest {
					c.FillHomeFollowing(ctx, rows, uid)
				}
			}
		case tabs.SectionHot:
			rows, err = c.Popular(ctx, d.page+1)
			d.more = len(rows) > 0
		case tabs.SectionWatchLater:
			rows, err = c.WatchLater(ctx)
		case tabs.SectionHistory:
			rows, err = a.loadHistory(ctx, c, d)
		case tabs.SectionFavorites:
			rows, err = a.loadFavorites(ctx, c, d, uid, filter)
		case tabs.SectionDynamic:
			baseline, err = loadDynamic(ctx, c, d, uid, source)
			return err
		}
		if err == nil {
			before := len(d.items)
			d.appendPage(rows)
			if sec == tabs.SectionHistory || sec == tabs.SectionWatchLater {
				d.indexVideos()
			}
			// Some archive endpoints ignore the requested page. Never loop
			// over identical results, even if the API still advertises more.
			numbered := sec == tabs.SectionHome && rid != 0 || sec == tabs.SectionHot || sec == tabs.SectionHistory && d.query != ""
			if numbered && len(d.items) == before {
				d.more = false
			}
		}
		return err
	}, func(d *feedData) {
		if sec == tabs.SectionDynamic && !more {
			// Only keep pending optimistic actions across a full feed refresh.
			for id, like := range a.social.likes {
				if !like.Peek().busy {
					delete(a.social.likes, id)
				}
			}
		}
		if sec == tabs.SectionDynamic && source == (dynamicSource{}) && !more && baseline != "" {
			a.setDynamicBaseline(baseline)
		}
		if sec == tabs.SectionHome && rid == 0 {
			a.recommendations.freshIdx = idx
		}
		if sec == tabs.SectionWatchLater {
			videos := make([]media.Video, 0, len(d.items))
			for _, item := range d.items {
				videos = append(videos, snapshot(item))
			}
			a.setWatchLater(videos)
		}
	})
}

func (a *App) setDynamicBaseline(value string) {
	a.dynamicUnread.Set(0)
	if a.dynamicBaseline == value {
		return
	}
	a.dynamicBaseline = value
	if a.scheduleSessionSave != nil {
		a.scheduleSessionSave()
	}
}

func (a *App) stopDynamicUpdates() {
	if a.stopDynamicPoll != nil {
		a.stopDynamicPoll()
		a.stopDynamicPoll = nil
	}
}

func (a *App) startDynamicPolling() {
	a.stopDynamicUpdates()
	ctx, cancel := context.WithCancel(a.session)
	a.stopDynamicPoll = cancel
	if a.dynamicBaseline == "" {
		// Seed once through the normal feed cache. Subsequent polls only query counts.
		a.reload(tabs.SectionDynamic)
	} else {
		a.checkDynamicUpdates(ctx)
	}
	go func() {
		ticker := time.NewTicker(3 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				a.post(func() { a.checkDynamicUpdates(ctx); a.pollMessages(ctx) })
			}
		}
	}()
}

func (a *App) checkDynamicUpdates(ctx context.Context) {
	baseline := a.dynamicBaseline
	if ctx.Err() != nil || baseline == "" || !a.auth.Peek().IsSignedIn() {
		return
	}
	c := a.bili
	go func() {
		n, err := c.DynamicUpdateCount(ctx, baseline)
		a.post(func() {
			if ctx.Err() != nil || baseline != a.dynamicBaseline || !a.auth.Peek().IsSignedIn() {
				return
			}
			if err != nil {
				a.expireAuth(err)
				return
			}
			a.dynamicUnread.Set(n)
		})
	}()
}

func loadHome(ctx context.Context, c *bili.Client, d *feedData, category string, rid, idx int, source string, layout bili.HomeRequest, more bool) ([]bili.VideoItem, bool, error) {
	if rid == 0 {
		switch source {
		case "热门视频":
			rows, err := c.Popular(ctx, idx+1)
			return rows, len(rows) > 0, err
		case "关注投稿":
			page, err := c.VideoFeed(ctx, d.offset)
			if err != nil {
				return nil, false, err
			}
			var rows []bili.VideoItem
			for _, p := range page.Posts {
				if p.Video != nil && p.Type != "forward" {
					item := *p.Video
					item.Followed = true
					rows = append(rows, item)
				}
			}
			more := page.HasMore && page.Offset != "" && page.Offset != d.offset
			d.offset = page.Offset
			return rows, more, nil
		}
		var rows []bili.VideoItem
		var err error
		hasNext := true
		if layout.Protocol == "app" {
			var next string
			rows, next, err = c.AppHome(ctx, d.offset)
			hasNext = next != "" && next != d.offset
			d.offset = next
		} else {
			rows, err = c.HomeFeed(ctx, idx, layout, more)
		}
		if source == "高赞优先" {
			rate := func(v bili.VideoItem) float64 {
				if v.HomeLikePct == nil {
					return -1
				}
				return *v.HomeLikePct
			}
			slices.SortStableFunc(rows, func(a, b bili.VideoItem) int { return cmp.Compare(rate(b), rate(a)) })
		}
		return rows, hasNext && len(rows) > 0, err
	}
	if d.regionSearch == "" {
		rows, more, err := c.RegionFeed(ctx, rid, d.page+1)
		var apiErr *bili.APIError
		if d.page > 0 || !errors.As(err, &apiErr) || apiErr.Code != -404 && apiErr.Code != -400 {
			return rows, more, err
		}
		d.regionSearch = category
	}
	return c.SearchVideosFiltered(ctx, bili.SearchOptions{Keyword: d.regionSearch, Page: d.page + 1})
}

func (fc *feedController) loadHistory(ctx context.Context, c *bili.Client, d *feedData) ([]bili.VideoItem, error) {
	var rows []bili.VideoItem
	var err error
	if d.query != "" {
		rows, d.more, err = c.SearchHistory(ctx, d.query, d.page+1)
		return rows, err
	}
	var m, v int64
	rows, m, v, err = c.History(ctx, d.histMax, d.histViewAt)
	if err == nil {
		d.more = (m != 0 || v != 0) && (m != d.histMax || v != d.histViewAt)
		d.histMax, d.histViewAt = m, v
	}
	return rows, err
}

func (fc *feedController) loadFavorites(ctx context.Context, c *bili.Client, d *feedData, uid int64, filter *folderFilter) ([]bili.VideoItem, error) {
	var rows []bili.VideoItem
	var err error
	if d.folderID == 0 || filter != nil && filter.refresh {
		d.folders, err = c.FavFolders(ctx, uid)
		if err != nil || len(d.folders) == 0 {
			return nil, err
		}
		if d.folderID == 0 {
			d.folderID = d.folders[0].ID
		}
	}
	rows, d.more, err = c.FavVideosQuery(ctx, d.folderID, d.order, d.query, d.page+1)
	return rows, err
}

func loadDynamic(ctx context.Context, c *bili.Client, d *feedData, uid int64, source dynamicSource) (string, error) {
	if source.group && d.members == nil {
		members := map[int64]bool{}
		for page := 1; ; page++ {
			rows, more, err := c.GroupMembers(ctx, uid, source.id, page)
			if err != nil {
				return "", err
			}
			before := len(members)
			for _, u := range rows {
				members[u.MID] = true
			}
			if !more || len(members) == before {
				break
			}
		}
		d.members = members
	}
	host := source.id
	if source.group {
		host = 0
	}
	dynamic, e := c.DynamicFeedByHost(ctx, d.offset, host)
	if e != nil {
		return "", e
	}

	d.more = dynamic.HasMore && dynamic.Offset != "" && dynamic.Offset != d.offset
	d.offset = dynamic.Offset
	d.posts = mergePage(d.posts, dynamic.Posts, func(p bili.DynamicPost) (string, bool) {
		return p.ID, d.members == nil || d.members[p.AuthorMID]
	})
	return dynamic.UpdateBaseline, nil
}

func (a *App) countFavorites(folders []bili.FavFolder) {
	if a.folderRequest != nil {
		a.folderRequest()
		a.folderRequest = nil
	}
	total := 0
	for _, f := range folders {
		total += f.MediaCount
	}
	a.favoritesCount.Set(total)
}

// A negative count distinguishes a cold cache from an empty library.
func (a *App) loadBadgeCounts() {
	if a.bili == nil || !a.auth.Peek().IsSignedIn() {
		return
	}
	nav := a.cfg.Peek().Navigation
	if nav.ShowWatchLaterBadge && a.watchLaterCount.Peek() < 0 && a.feeds[tabs.SectionWatchLater].cancel == nil {
		a.reload(tabs.SectionWatchLater)
	}
	if !nav.ShowFavoritesBadge || a.favoritesCount.Peek() >= 0 || a.folderRequest != nil || a.feeds[tabs.SectionFavorites].cancel != nil {
		return
	}
	uid, _ := strconv.ParseInt(a.auth.Peek().Account.UID, 10, 64)
	ctx, cancel := context.WithCancel(a.session)
	a.folderRequest = cancel
	client := a.bili
	fetchPlayback(a, ctx, func(ctx context.Context) ([]bili.FavFolder, error) { return client.FavFolders(ctx, uid) }, func(rows []bili.FavFolder, err error) {
		cancel()
		a.folderRequest = nil
		if err == nil {
			a.countFavorites(rows)
		}
	})
}

func (a *App) recommendationSource() string {
	source := a.cfg.Peek().Navigation.HomeSource
	switch source {
	case "高赞优先":
		if a.cfg.Peek().Navigation.HomeProtocol != "app" {
			return source
		}
	case "游客推荐", "热门视频":
		return source
	case "关注投稿":
		if a.auth.Peek().IsSignedIn() && a.bili != nil && a.bili.IsLoggedIn() {
			return source
		}
	}
	if a.cfg.Peek().Navigation.HomeProtocol == "app" && !a.bili.HasAppLogin() {
		return "游客推荐"
	}
	return "默认推荐"
}
