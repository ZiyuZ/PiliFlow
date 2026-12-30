package app

import (
	"slices"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
)

const recentLimit = 100

func (a *queueController) replaceHistory(list []media.Video) {
	a.history = list
	a.latestProgress.Set(media.Video{})
	a.historyVersion.Set(a.historyVersion.Peek() + 1)
}

func (a *App) canRecordHistory() bool {
	auth := a.auth.Peek()
	return !auth.IsBooting() && auth.Account.UID == a.historyUID && !a.paused.Peek() && !a.cfg.Peek().Player.Incognito
}

func (a *queueController) recordVideo(v media.Video) {
	// Keep the last checkpoint until the replacement stream actually plays.
	if i := queueIndex(a.history, v.ID); i >= 0 && v.PositionSec == 0 && a.history[i].CID == v.CID {
		v.Progress = a.history[i].Progress
		if v.DurationSec == 0 {
			v.DurationSec = a.history[i].DurationSec
		}
	}
	list := slices.DeleteFunc(a.history, func(old media.Video) bool { return old.ID == v.ID })
	a.replaceHistory(append([]media.Video{v}, list[:min(recentLimit-1, len(list))]...))
}

func (a *App) updateHistory(v media.Video) {
	if v.IsLive || a.startedTab == "" || a.startedTab != a.tabs.PlayingID.Peek() || !a.canRecordHistory() {
		return
	}
	i := queueIndex(a.history, v.ID)
	if i < 0 {
		return // A deletion during playback must survive the next checkpoint.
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
	a.recordPart(v)
	a.latestProgress.Set(v)
}

// Only call for the video that owns the active controller.
func (a *App) checkpoint(v media.Video) media.Video {
	if d := a.ctrl.Duration.Peek(); d > 0 {
		v.DurationSec = d.Seconds()
	}
	v.PositionSec = a.ctrl.Position.Peek().Seconds()
	if a.ctrl.Status.Peek() == player.Ended && v.DurationSec > 0 {
		v.PositionSec = v.DurationSec
	}
	return v
}

// Loading and restoring a paused tab do not imply a view.
func (a *App) playbackStarted() {
	id := a.tabs.PlayingID.Peek()
	if id == "" || id == a.startedTab || a.ctrl.Status.Peek() != player.Playing || a.live.Peek().isPreview() || !a.canRecordHistory() {
		return
	}
	v := a.video(id)
	media := v.ID
	if bv := v.OnlineID(); bv != "" && a.bili != nil {
		media = bv
	}
	if v.ID == "" || v.IsLive || a.ctrl.Source.Peek().ID != a.sourceID(id, media) {
		return
	}
	a.startedTab = id
	v = a.checkpoint(v)
	a.recordVideo(v)
	a.refreshOpened(v, v.ID, true)
}

func (a *App) captureRecent(s *store.SessionHistory) {
	s.RecentUID, s.HistoryPaused = a.historyUID, a.paused.Peek()
	s.RecentVideos = make([]store.RecentVideo, 0, len(a.history))
	for _, v := range a.history {
		id := v.OnlineID()
		if id == "" || v.IsLive || v.PositionSec <= 0 || v.DurationSec <= 0 {
			continue
		}
		s.RecentVideos = append(s.RecentVideos, store.NewRecentVideo(v))
	}
}

func (a *App) restoreRecent(s store.SessionHistory) {
	a.historyUID = s.RecentUID
	var videos []media.Video
	a.paused.Set(s.HistoryPaused)
	for _, v := range s.RecentVideos {
		if v.BVID == "" || v.DurationSec <= 0 || v.PositionSec <= 0 {
			continue
		}
		videos = append(videos, v.Video())
		if len(videos) == recentLimit {
			break
		}
	}
	a.replaceHistory(videos)
}

// The cloud history feed uses Unix seconds, while per-part checkpoints use
// milliseconds. Compare at the same precision and prefer local ties.
type watchProgress struct {
	fraction float32
	position float64
	at       int64
}

func (a *App) loadedHistoryProgress(v media.Video) watchProgress {
	f := a.feeds[tabs.SectionHistory]
	if f == nil || v.IsPGC || v.BVID == "" {
		return watchProgress{}
	}
	d := f.state.Get()
	if d == nil {
		return watchProgress{}
	}
	i, ok := d.videoIndex[v.BVID]
	if !ok {
		return watchProgress{}
	}
	row := d.items[i]
	if v.CID != 0 && row.CID != v.CID {
		return watchProgress{}
	}
	pos := float64(row.ProgressSec)
	return watchProgress{media.Fraction(pos, float64(row.DurationSec)), pos, row.ViewedAt}
}

func (a *App) progressFor(v media.Video, owner string, cloud float32, viewedAt int64) watchProgress {
	a.historyVersion.Get()
	uid := a.auth.Get().Account.UID
	if a.cfg.Get().Player.Incognito || uid != a.historyUID {
		return watchProgress{}
	}
	best := watchProgress{cloud, float64(cloud) * v.DurationSec, viewedAt}
	undated := owner == uid && cloud > 0 && viewedAt == 0
	if owner != uid || cloud == 0 && viewedAt == 0 {
		best = a.loadedHistoryProgress(v)
	}
	if r, ok := a.parts[v.CID]; ok && r.BVID == v.BVID && !undated && r.Updated/1000 >= best.at && r.Duration > 0 {
		best = watchProgress{media.Fraction(r.Position, r.Duration), r.Position, r.Updated / 1000}
		if r.Position >= r.Duration-1 && r.Position > 0 {
			best.fraction = 1
		}
	}
	i := queueIndex(a.history, v.ID)
	if i < 0 {
		return best
	}
	local := a.history[i]
	if i == 0 {
		if latest := a.latestProgress.Get(); latest.ID == v.ID {
			local = latest
			undated = false
		}
	}
	if undated || local.ViewedAt < best.at || v.CID != 0 && local.CID != v.CID || local.PositionSec <= 0 || local.DurationSec <= 0 {
		return best
	}
	fraction := local.Fraction()
	if v.CID > 0 && local.PositionSec >= local.DurationSec-1 {
		fraction = 1
	}
	return watchProgress{fraction, local.PositionSec, local.ViewedAt}
}

func (a *App) historyBar(v media.Video, cloud float32, viewedAt int64) func() float32 {
	owner := a.auth.Peek().Account.UID
	return func() float32 { return a.progressFor(v, owner, cloud, viewedAt).fraction }
}

func (a *App) hiddenByProgress(item bili.VideoItem) bool {
	return a.cfg.Get().Navigation.HideCompleted && a.historyBar(snapshot(item), listProgress(item), item.ViewedAt)() >= 1
}
