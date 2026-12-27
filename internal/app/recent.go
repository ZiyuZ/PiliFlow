package app

import (
	"slices"
	"strings"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
)

const recentLimit = 100

func (a *queueController) replaceHistory(list []tabs.VideoSnapshot) {
	a.history = list
	a.latestProgress.Set(tabs.VideoSnapshot{})
	a.historyVersion.Set(a.historyVersion.Peek() + 1)
}

func (a *App) selectHistoryOwner(uid string) {
	if a.historyUID != uid {
		a.startedTab = ""
		a.searchHistory.Set(nil)
		a.openedQuery.Set("")
		a.onlyUnwatched.Set(false)
		a.historyUID = uid
		a.paused.Set(false)
		a.replaceHistory(nil)
	}
}

func (a *App) canRecordHistory() bool {
	auth := a.auth.Peek()
	return !auth.IsBooting() && auth.Account.UID == a.historyUID && !a.paused.Peek() && !a.cfg.Peek().Player.Incognito
}

func (a *queueController) recordVideo(v tabs.VideoSnapshot) {
	// Keep the last checkpoint until the replacement stream actually plays.
	if i := queueIndex(a.history, v.ID); i >= 0 && v.PositionSec == 0 {
		v = a.history[i]
	}
	list := slices.DeleteFunc(a.history, func(old tabs.VideoSnapshot) bool { return old.ID == v.ID })
	a.replaceHistory(append([]tabs.VideoSnapshot{v}, list[:min(recentLimit-1, len(list))]...))
}

func (a *App) updateHistory(v tabs.VideoSnapshot) {
	if v.IsLive || a.startedTab == "" || a.startedTab != a.tabs.PlayingID.Peek() || !a.canRecordHistory() {
		return
	}
	i := queueIndex(a.history, v.ID)
	if i < 0 {
		return // A deletion during playback must survive the next checkpoint.
	}
	if a.ctrl.Status.Peek() == player.Ended && v.DurationSec > 0 {
		v.PositionSec = v.DurationSec
	}
	if v.PositionSec <= 0 {
		return
	}
	old := a.history[i]
	if v.CoverURL == "" {
		v.CoverURL = old.CoverURL
	}
	v.ViewedAt = old.ViewedAt
	if old == v && old.ViewedAt != 0 {
		return
	}
	v.ViewedAt = time.Now().Unix()
	a.history[i] = v
	a.latestProgress.Set(v)
}

// Loading and restoring a paused tab do not imply a view.
func (a *App) playbackStarted() {
	id := a.tabs.PlayingID.Peek()
	if id == "" || id == a.startedTab || a.ctrl.Status.Peek() != player.Playing || !a.canRecordHistory() {
		return
	}
	v := a.video(id)
	media := v.ID
	if bv := onlineID(v); bv != "" && a.bili != nil {
		media = bv
	}
	if v.ID == "" || v.IsLive || a.ctrl.Source.Peek().ID != a.sourceID(id, media) {
		return
	}
	a.startedTab = id
	v.PositionSec = a.ctrl.Position.Peek().Seconds()
	a.recordVideo(v)
	a.refreshOpened(v, v.ID, true)
}

func recentMetadata(v tabs.VideoSnapshot) store.RecentVideo {
	cover, _, _ := strings.Cut(v.CoverURL, "?")
	return store.RecentVideo{
		SeasonID: v.SeasonID, EpisodeID: v.EpisodeID,
		BVID: onlineID(v), AID: v.AID, CID: v.CID, PartIndex: v.PartIndex, Title: v.Title,
		Author: v.Author, AuthorMID: v.AuthorMID, CoverURL: cover,
		DurationSec: v.DurationSec, PositionSec: min(v.PositionSec, v.DurationSec), ViewedAt: v.ViewedAt,
	}
}

func recentID(v store.RecentVideo) string {
	if v.EpisodeID > 0 || v.SeasonID > 0 {
		return seasonSnapshot(v.SeasonID, v.EpisodeID, "").ID
	}
	return v.BVID
}

func recentSnapshot(v store.RecentVideo) tabs.VideoSnapshot {
	return tabs.VideoSnapshot{
		ID: recentID(v), IsPGC: v.EpisodeID > 0 || v.SeasonID > 0, SeasonID: v.SeasonID, EpisodeID: v.EpisodeID, BVID: v.BVID, AID: v.AID, CID: v.CID, PartIndex: v.PartIndex, Title: v.Title,
		Author: v.Author, AuthorMID: v.AuthorMID, CoverURL: v.CoverURL,
		DurationSec: v.DurationSec, PositionSec: min(v.PositionSec, v.DurationSec), ViewedAt: v.ViewedAt,
	}
}

func (a *App) captureRecent(s *store.SessionSnapshot) {
	s.RecentUID, s.HistoryPaused = a.historyUID, a.paused.Peek()
	s.RecentVideos = make([]store.RecentVideo, 0, len(a.history))
	for _, v := range a.history {
		id := onlineID(v)
		if id == "" || v.IsLive || v.PositionSec <= 0 || v.DurationSec <= 0 {
			continue
		}
		s.RecentVideos = append(s.RecentVideos, recentMetadata(v))
	}
}

func (a *App) restoreRecent(s store.SessionSnapshot) {
	a.historyUID = s.RecentUID
	a.paused.Set(s.HistoryPaused)
	for _, v := range s.RecentVideos {
		if v.BVID == "" || v.DurationSec <= 0 || v.PositionSec <= 0 {
			continue
		}
		a.history = append(a.history, recentSnapshot(v))
		if len(a.history) == recentLimit {
			break
		}
	}
}

func watchedFraction(position, duration float64) float32 {
	if position == -1 {
		return 1 // Completed in the history feed.
	}
	if duration <= 0 {
		return 0
	}
	return float32(max(0, min(1, position/duration)))
}

func (a *App) loadedHistoryProgress(v tabs.VideoSnapshot) (float32, int64) {
	f := a.feeds[tabs.SectionHistory]
	if f == nil || v.IsPGC || v.BVID == "" {
		return 0, 0
	}
	d := f.state.Get()
	if d == nil {
		return 0, 0
	}
	i, ok := d.historyIndex[v.BVID]
	if !ok {
		return 0, 0
	}
	row := d.items[i]
	// UP submissions often omit the CID. Only constrain explicit parts.
	if v.CID != 0 && row.CID != v.CID {
		return 0, 0
	}
	return watchedFraction(float64(row.ProgressSec), float64(row.DurationSec)), row.ViewedAt
}

// Only the current cover needs to subscribe to playback checkpoints.
func (a *App) historyBar(v tabs.VideoSnapshot, cloud float32, viewedAt int64) func() float32 {
	owner := a.auth.Peek().Account.UID
	return func() float32 {
		_ = a.historyVersion.Get()
		uid := a.auth.Get().Account.UID
		if a.cfg.Get().Player.Incognito || uid != a.historyUID {
			return 0
		}
		progress, at := cloud, viewedAt
		listPosition := owner == uid && cloud > 0 && viewedAt == 0
		if owner != uid || (cloud == 0 && viewedAt == 0) {
			progress, at = a.loadedHistoryProgress(v)
		}
		i := queueIndex(a.history, v.ID)
		if i < 0 {
			return progress
		}
		local := a.history[i]
		if i == 0 {
			if latest := a.latestProgress.Get(); latest.ID == v.ID {
				local = latest
				listPosition = false
			}
		}
		if listPosition || local.ViewedAt < at || (v.CID != 0 && local.CID != v.CID) || local.PositionSec <= 0 || local.DurationSec <= 0 {
			return progress
		}
		return watchedFraction(local.PositionSec, local.DurationSec)
	}
}

func (a *App) hiddenByProgress(v tabs.VideoSnapshot) bool {
	return a.cfg.Get().Navigation.HideCompleted && !v.IsLive && a.historyBar(v, v.CoverProgress, v.ViewedAt)() >= 1
}
