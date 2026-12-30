package app

import (
	"slices"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
)

type resolvedStream struct {
	stream bili.PlayStream
	cid    int64
	qn     int
	codec  string
	reused bool
}

func (a *App) invalidateVideo(v media.Video) {
	if e := a.media.entries[v.ID]; e != nil {
		delete(e.saved, v.CID)
		e.ahead = nil
	}
	a.resources.details.forget(v.OnlineID())
	a.resources.related.forget(v.OnlineID())
	a.resources.tags.forget(v.OnlineID())
	a.resources.info.forget(v.CID)
	if v.IsPGC {
		a.resources.seasons.forget(seasonKey{v.SeasonID, v.EpisodeID})
	}
}

// A resolved part belongs to the media, never to a decoder. Its local
// position, drafts and playback intent remain with the requesting tab.
type vodSnapshot struct {
	resolvedStream
	detail bili.VideoDetail
	season seasonData
	info   *bili.PlayerInfo
	tags   []string
}

func (a *App) evictWarm(id tabs.TabID) {
	a.savePlayback(a.warmPlaybacks[id])
	a.dropWarm(id)
}

func (a *App) savePlayback(b *playback) {
	if !healthyVOD(b) || b.isPreview() {
		return
	}
	v := b.vod
	d := v.detail.Peek()
	video := a.video(b.id)
	if d == nil || d.ChargingExclusive || video.ID == "" || video.CID != v.resolved.cid || video.CID <= 0 {
		return
	}
	m := vodSnapshot{detail: *d, resolvedStream: v.resolved, tags: v.tags.Peek()}
	if v.infoLoaded {
		// Never import an old cloud checkpoint into another tab.
		m.info = &bili.PlayerInfo{Chapters: v.chapters.Peek(), Subtitles: v.subtitles.Peek()}
	}
	if v.season != nil {
		m.season = v.season.seasonData
	}
	e := a.media.entry(b.id, video.ID)
	for cid := range e.saved {
		if !slices.ContainsFunc(a.tabs.Tabs.Peek(), func(t tabs.Tab) bool {
			return t.Video != nil && t.Video.ID == video.ID && t.Video.CID == cid
		}) {
			delete(e.saved, cid)
		}
	}
	e.saved[m.cid] = m
}

func (a *App) savedPlayback(id tabs.TabID, v media.Video) (vodSnapshot, bool) {
	e := a.media.entries[v.ID]
	if e == nil {
		return vodSnapshot{}, false
	}
	if id != "" {
		e.owners[id] = struct{}{}
	}
	m, ok := e.saved[v.CID]
	if !ok || m.detail.BVID != v.OnlineID() || m.cid != v.CID || m.season.current.EpisodeID != v.EpisodeID {
		return a.media.snapshot(v, a.cfg.Peek().Player)
	}
	p := a.cfg.Peek().Player
	if m.codec != p.PreferredCodec || m.qn != p.PreferredQuality || !time.Now().Before(m.stream.ReuseUntil) {
		if fresh, ok := a.media.snapshot(v, p); ok {
			return fresh, true
		}
		m.stream = bili.PlayStream{}
		m.reused = false
	} else {
		m.reused = true
	}
	return m, true
}
