package app

import (
	"context"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo/ui"
)

func (a *App) keepPlayingWhileReading(id tabs.TabID) bool {
	p, playing := a.cfg.Peek().Player, a.tabs.PlayingID.Peek()
	if !p.BackgroundAudioOnly || !p.KeepAudioOnTabSwitch || playing == "" || playing == id || a.playIntent[playing] != resumeOnReturn {
		return false
	}
	switch a.ctrl.Status.Peek() {
	case player.Playing, player.Loading, player.Buffering:
		return true
	}
	b := a.live.Peek()
	return a.coldID == playing || b != nil && b.id == playing && b.stream.Peek() == nil
}

func (a *App) readingTab(id tabs.TabID) bool {
	b := a.reading.Get()
	return b != nil && b.id == id
}

func (a *App) drawerPlayback(id tabs.TabID) *playback {
	if b := a.reading.Get(); b != nil && b.id == id {
		return b
	}
	if b := a.live.Get(); b != nil && b.id == id {
		return b
	}
	return nil
}

func (a *App) closeReading() {
	if b := a.reading.Peek(); b != nil {
		b.cancel()
		a.reading.Set(nil)
	}
}

// Give the foreground drawer its own data, without loading a stream, claiming
// a player slot, or starting a watch-history heartbeat.
func (a *App) readVideo(id tabs.TabID, v tabs.VideoSnapshot) {
	if old := a.reading.Peek(); old != nil {
		old.cancel()
	}
	if a.bili == nil || v.IsLive || !isOnlineVideo(v) {
		a.reading.Set(playbackBase(a.lifetime, func() {}, id))
		return
	}
	ctx, cancel := context.WithCancel(a.session)
	a.reading.Set(newPlayback(ctx, cancel, id))
}

// A quick switch through a tab with its drawer closed costs no API calls.
func (a *App) loadDrawerDetails(b *playback, v tabs.VideoSnapshot) {
	if b != a.reading.Peek() || b.vod.detailRequested || b.vod.detail.Peek() != nil {
		return
	}
	b.vod.detailRequested = true
	id, ctx, client := b.id, b.ctx, a.bili
	apply := func(d *bili.VideoDetail, season *seasonData, err error) {
		if err != nil {
			b.stream.Set(&streamInfo{err: err})
			return
		}
		if season != nil {
			b.vod.season = &seasonPlayback{seasonData: *season, following: ui.NewSignal(season.info.Status.Follow > 0)}
		}
		b.vod.oid, b.vod.upMID = d.AID, d.AuthorMID
		a.tabs.UpdateVideo(id, func(t *tabs.VideoSnapshot) {
			if season != nil {
				x := season.current
				x.DrawerTab, x.DrawerOpen, x.PositionSec = t.DrawerTab, t.DrawerOpen, t.PositionSec
				*t = x
				return
			}
			t.Title, t.Author, t.CoverURL = d.Title, d.Author, d.CoverURL
			t.BVID, t.AID, t.AuthorMID = d.BVID, d.AID, d.AuthorMID
			part, cid, duration := videoPart(v, d, initialPart(v, d))
			t.PartIndex, t.CID, t.DurationSec = part, cid, float64(duration)
		})
		b.vod.detail.Set(d)
		if !v.IsPGC {
			a.fetchRelations(b)
		}
	}
	if warm := a.warmPlaybacks[id]; warm.isVOD() && warm.vod.detail.Peek() != nil {
		var data *seasonData
		if warm.vod.season != nil {
			data = &warm.vod.season.seasonData
		}
		apply(warm.vod.detail.Peek(), data, nil)
	} else if saved, ok := a.savedPlayback(id, v); ok {
		if v.IsPGC {
			apply(&saved.detail, &saved.season, nil)
		} else {
			apply(&saved.detail, nil, nil)
		}
	} else if v.IsPGC {
		signed, resume := a.auth.Peek().IsSignedIn(), !a.cfg.Peek().Player.Incognito
		fetchPlayback(a, ctx, func(ctx context.Context) (seasonData, error) {
			return fetchSeasonData(ctx, client, v, signed, resume)
		}, func(data seasonData, err error) { apply(data.detail(), &data, err) })
	} else {
		fetchPlayback(a, ctx, func(ctx context.Context) (bili.VideoDetail, error) {
			return client.FetchVideoDetail(ctx, onlineID(v))
		}, func(d bili.VideoDetail, err error) { apply(&d, nil, err) })
	}
}

// Timestamps always address the tab containing the link.
func (a *App) seekTab(id tabs.TabID, at time.Duration) {
	if id == a.tabs.PlayingID.Peek() {
		a.seek(at)
	} else if id == a.tabs.ActiveID.Peek() {
		if v := a.video(id); v.LocalPath != "" {
			a.tabs.UpdateVideo(id, func(t *tabs.VideoSnapshot) { t.PositionSec = at.Seconds() })
			a.playIntent[id] = resumeOnReturn
			a.focusTab(id, true)
			if a.coldID != id && a.tabs.PlayingID.Peek() == id {
				a.seek(at)
			}
		} else {
			a.playPartAt(id, v.PartIndex, at.Seconds())
		}
	}
}

func (a *App) playPartAt(id tabs.TabID, part int, pos float64) {
	a.playIntent[id] = resumeOnReturn
	if b := a.live.Peek(); b.isVOD() && b.id == id {
		a.loadPart(b, part, pos, b.qn)
		return
	}
	a.activateLinkedVideo(id, bili.LinkTarget{Part: part + 1, Seconds: int(pos), Timed: true})
}

func (a *App) tabDuration(b *playback) float64 {
	if a.live.Peek() == b {
		return a.ctrl.Duration.Peek().Seconds()
	}
	return ui.Untrack(func() float64 { return a.video(b.id).DurationSec })
}
