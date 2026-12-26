package app

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo/ui"
)

type feedController struct {
	cloudRules             *ui.Signal[*bili.DanmakuRules]
	cancelRules            context.CancelFunc
	social                 *socialState
	favoritesCount         *ui.Signal[int]
	folderRequest          context.CancelFunc
	feeds                  map[tabs.BrowseSection]*feed
	searches               map[tabs.TabID]*searchTab
	users                  map[tabs.TabID]*userSpaceState
	freshIdx               int
	dynamicFilter          *ui.Signal[int]
	liveFollowedStrip      *ui.ScrollState
	dynamicUnread          *ui.Signal[int]
	dynamicBaseline        string
	dynamicMarks           []store.DynamicMark
	activeReading          *dynamicReading
	dismissedBVIDs         map[string]bool
	followSeq              uint64
	followVersion          map[int64]uint64
	followPending          map[int64]bool
	filterVersion          *ui.Signal[int]
	watchOrder             *ui.Signal[string]
	paused, libraryBusy    *ui.Signal[bool]
	libraryGen             uint64
	pauseGen               uint64
	hot                    *ui.Signal[[]string]
	hotSession             context.Context
	searchHistory          *ui.Signal[[]string]
	stopDynamicPoll        context.CancelFunc
	category               *ui.Signal[int]
	liveFeed, followedLive *feed
}

func newFeedController() feedController {
	return feedController{
		cloudRules:        ui.NewSignal((*bili.DanmakuRules)(nil)),
		social:            newSocial(),
		favoritesCount:    ui.NewSignal(-1),
		searches:          make(map[tabs.TabID]*searchTab),
		category:          ui.NewSignal(0),
		dismissedBVIDs:    make(map[string]bool),
		filterVersion:     ui.NewSignal(0),
		dynamicFilter:     ui.NewSignal(0),
		liveFollowedStrip: ui.NewScrollState(),
		dynamicUnread:     ui.NewSignal(0),
		followVersion:     make(map[int64]uint64),
		followPending:     make(map[int64]bool),
		users:             make(map[tabs.TabID]*userSpaceState),
		searchHistory:     ui.NewSignalFunc([]string(nil), nil),
		hot:               ui.NewSignalFunc([]string(nil), nil),
		watchOrder:        ui.NewSignal("默认顺序"),
		paused:            ui.NewSignal(false),
		libraryBusy:       ui.NewSignal(false),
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
		data.homeCategory = a.category.Peek()
		data.seasonType = homeSeasonTypes[category]
		same := old.hasItems() && old.homeCategory == data.homeCategory
		if more && !same {
			return
		}
		// Only commit the recommendation cursor on success. A retry uses
		// the same page even after a rapid burst of refreshes.
		if rid == 0 && same {
			idx = a.freshIdx + 1
		} else if data.seasonType != 0 && same && old.more {
			data.page = old.page
		}
	}
	uid, _ := strconv.ParseInt(a.auth.Peek().Account.UID, 10, 64)
	source := a.social.source.Peek()
	c := a.bili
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
			rows, err = a.loadHome(ctx, c, d, category, rid, idx)
		case tabs.SectionHot:
			rows, err = a.loadHot(ctx, c, d)
		case tabs.SectionWatchLater:
			rows, err = a.loadWatchLater(ctx, c, d)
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
			if sec == tabs.SectionHistory {
				d.indexHistory()
				if d.query != "" && len(d.items) == before {
					d.more = false
				}
			}
			if sec != tabs.SectionHistory && sec != tabs.SectionFavorites {
				d.more = sec != tabs.SectionWatchLater && len(rows) > 0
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
			a.freshIdx = idx
		}
		if sec == tabs.SectionWatchLater {
			videos := make([]tabs.VideoSnapshot, 0, len(d.items))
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

func (fc *feedController) loadHome(ctx context.Context, c *bili.Client, d *feedData, category string, rid, idx int) ([]bili.VideoItem, error) {
	var rows []bili.VideoItem
	var err error
	if rid == 0 {
		rows, err = c.HomeFeed(ctx, idx)
	} else {
		rows, err = c.RegionFeed(ctx, rid, d.page+1)
		// The legacy region endpoint can return API -400 or -404 for every partition.
		var apiErr *bili.APIError
		if errors.As(err, &apiErr) && (apiErr.Code == -404 || apiErr.Code == -400) {
			d.regionSearch = category
			rows, err = c.SearchVideos(ctx, category, d.page+1)
		}
	}
	return rows, err
}

func (fc *feedController) loadHot(ctx context.Context, c *bili.Client, d *feedData) ([]bili.VideoItem, error) {
	return c.Popular(ctx, d.page+1)
}

func (fc *feedController) loadWatchLater(ctx context.Context, c *bili.Client, d *feedData) ([]bili.VideoItem, error) {
	return c.WatchLater(ctx)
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
	d.posts = d.posts[:len(d.posts):len(d.posts)]
	seen := make(map[string]bool, len(d.posts))
	for _, v := range d.posts {
		seen[v.ID] = true
	}
	for _, v := range dynamic.Posts {
		if (d.members == nil || d.members[v.AuthorMID]) && !seen[v.ID] {
			d.posts = append(d.posts, v)
			seen[v.ID] = true
		}
	}
	return dynamic.UpdateBaseline, nil
}

func (a *feedController) bumpFollowVersion(mid int64) {
	if len(a.followVersion) >= 500 && a.followVersion[mid] == 0 {
		for key := range a.followVersion {
			if !a.followPending[key] {
				delete(a.followVersion, key)
				break
			}
		}
		if len(a.followVersion) >= 500 {
			for key := range a.followVersion {
				delete(a.followVersion, key)
				break
			}
		}
	}
	a.followSeq++
	a.followVersion[mid] = a.followSeq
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
