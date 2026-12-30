package app

import (
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
)

type resolvedStream struct {
	stream bili.PlayStream
	cid    int64
	qn     int
	codec  string
	reused bool
}

// One immutable snapshot per evicted tab. Never retain the player, decoded
// frames, comment tree, danmaku or any reactive state here.
type vodSnapshot struct {
	resolvedStream
	detail  bili.VideoDetail
	season  seasonData
	info    *bili.PlayerInfo
	tags    []string
	related *result[bili.VideoItem]
}

func (a *App) evictWarm(id tabs.TabID) {
	b := a.warmPlaybacks[id]
	if healthyVOD(b) && !b.isPreview() {
		v := b.vod
		if d := v.detail.Peek(); d != nil && !d.ChargingExclusive {
			m := vodSnapshot{detail: *d, resolvedStream: v.resolved, tags: v.tags.Peek()}
			if v.infoLoaded {
				// The tab position takes precedence over old cloud history.
				m.info = &bili.PlayerInfo{Chapters: v.chapters.Peek(), Subtitles: v.subtitles.Peek()}
			}
			if r := v.related.Peek(); r != nil && r.err == nil {
				m.related = r
			}
			if state := v.season; state != nil {
				m.season = state.seasonData
				m.season.info.Status.Follow = int(boolCount(state.following.Peek()))
			}
			a.savedVOD[id] = m
		}
	}
	a.dropWarm(id)
}

func (a *App) savedPlayback(id tabs.TabID, v tabs.VideoSnapshot) (vodSnapshot, bool) {
	m, ok := a.savedVOD[id]
	if !ok || m.detail.BVID != onlineID(v) || m.cid != v.CID || m.season.current.EpisodeID != v.EpisodeID {
		return a.media.snapshot(v, a.cfg.Peek().Player)
	}
	p := a.cfg.Peek().Player
	if m.codec != p.PreferredCodec || m.qn != p.PreferredQuality || !time.Now().Before(m.stream.ReuseUntil) {
		m.stream = bili.PlayStream{}
		m.reused = false
	} else {
		m.reused = true
	}
	return m, true
}
