package app

import (
	"context"
	"net/http"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/mediacache"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo/ui"
)

// Only the UI owns the index. Workers and mpv readers share the byte store.
// A queue item can acquire a buffer before it has a tab.
type mediaMemory struct {
	pool    *mediacache.Cache
	entries map[string]*mediaEntry
}

type mediaEntry struct {
	owners map[tabs.TabID]struct{}
	saved  map[int64]vodSnapshot
	posted map[segmentKey][]bili.DanmakuItem
	buffer *mediacache.Video
	ahead  *nextLoad
	used   time.Time
}

func (m *mediaMemory) reset(mb int) {
	if m.pool != nil {
		m.pool.Resize(0)
	}
	m.pool = mediacache.New(&http.Client{
		Transport: mediaClient.Transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 || !bili.IsAllowedMediaHost(req.URL.String()) {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}, mb)
	m.entries = make(map[string]*mediaEntry)
}

func (m *mediaMemory) forget(id tabs.TabID, tabsOpen []tabs.Tab) {
	for key, e := range m.entries {
		if _, ok := e.owners[id]; !ok {
			continue
		}
		delete(e.owners, id)
		for _, t := range tabsOpen {
			if t.ID != id && t.Video != nil && t.Video.ID == key {
				e.owners[t.ID] = struct{}{}
			}
		}
		if len(e.owners) == 0 {
			e.buffer.Release()
			delete(m.entries, key)
		}
	}
}

func (m *mediaMemory) entry(id tabs.TabID, key string) *mediaEntry {
	e := m.entries[key]
	if e == nil {
		// Bound snapshots for skipped queue items that never became tabs.
		if id == "" {
			var oldest string
			count := 0
			for k, x := range m.entries {
				if len(x.owners) > 0 {
					continue
				}
				count++
				if oldest == "" || x.used.Before(m.entries[oldest].used) {
					oldest = k
				}
			}
			if count >= 8 {
				m.entries[oldest].buffer.Release()
				delete(m.entries, oldest)
			}
		}
		e = &mediaEntry{owners: make(map[tabs.TabID]struct{}), saved: make(map[int64]vodSnapshot), posted: make(map[segmentKey][]bili.DanmakuItem), buffer: m.pool.Video()}
		m.entries[key] = e
	}
	if id != "" {
		e.owners[id] = struct{}{}
	}
	e.used = time.Now()
	return e
}

func (m *mediaMemory) snapshot(v media.Video, p store.PlayerConfig) (vodSnapshot, bool) {
	e := m.entries[v.ID]
	if e == nil || e.ahead == nil || p.VideoCacheMB == 0 {
		return vodSnapshot{}, false
	}
	r := e.ahead
	if r.video.PartIndex != v.PartIndex || v.CID != 0 && r.sourceCID != v.CID || r.video.EpisodeID != v.EpisodeID ||
		r.qn != p.PreferredQuality || r.codec != p.PreferredCodec || !time.Now().Before(r.stream.ReuseUntil) {
		return vodSnapshot{}, false
	}
	return r.vodSnapshot, true
}

func cacheable(src player.MediaSource) bool {
	return bili.IsAllowedMediaHost(src.PathOrURL) && (src.AudioURL == "" || bili.IsAllowedMediaHost(src.AudioURL))
}

// Schedule a single low-priority read at a time. Changing order cancels only
// unfinished work. Completed blocks and resolved URLs belong to the video.
func (a *App) watchMediaPreload() {
	clock := ui.Current()
	ui.Watch(func() int { return a.cfg.Get().Player.VideoCacheMB }, func(mb, _ int) { a.media.pool.Resize(mb) })
	playing := ui.NewMemo(func() bool {
		return a.ctrl.Status.Get() == player.Playing && !a.ctrl.Waiting() && a.ctrl.Source.Get().Kind != player.KindLive
	})
	type plan struct {
		current                   tabs.TabID
		next                      nextVideo
		mode, codec, audio, route string
		count, quality, mb        int
	}
	ui.Watch(func() plan {
		p := a.cfg.Get().Player
		id := a.tabs.PlayingID.Get()
		if p.VideoCacheMB == 0 || p.VideoPreload == "off" || id == "" || !playing.Get() || a.sleepTimer.Get() == -1 {
			return plan{}
		}
		if b := a.live.Get(); b.isPreview() {
			return plan{}
		}
		n := a.nextAt(id, 0, true)
		if n.video.ID == "" && p.VideoPreload != "all" {
			return plan{}
		}
		return plan{id, n, p.VideoPreload, p.PreferredCodec, p.PreferredAudio, p.PreferredRoute, len(a.tabs.Tabs.Get()), p.PreferredQuality, p.VideoCacheMB}
	}, func(p, _ plan) {
		if p.current == "" {
			return
		}
		ctx, cancel := context.WithCancel(a.session)
		var stop func()
		ui.OnCleanup(func() {
			cancel()
			if stop != nil {
				stop()
			}
		})
		tried := make(map[string]bool)
		var run func()
		run = func() {
			if ctx.Err() != nil {
				return
			}
			// Keep network and startup capacity available to the foreground.
			if d := a.ctrl.Diag.Peek(); d.CacheDurationSec < 4 && !d.CacheEOF {
				stop = clock.After(2*time.Second, run)
				return
			}
			next := func() {
				if ctx.Err() == nil && p.mode == "all" {
					stop = clock.After(time.Second, run)
				}
			}
			try := func(n nextVideo) bool {
				id, v := a.preloadTarget(p.current, n)
				if v.ID == "" || tried[v.ID] || id == p.current || v.IsLive || v.LocalPath != "" || v.ChargingExclusive || !v.IsOnlineVideo() || a.ctrl.HasWarmSlot(string(id)) {
					return false
				}
				tried[v.ID] = true
				if e := a.media.entries[v.ID]; e != nil && e.saved[v.CID].cid > 0 && time.Now().Before(e.saved[v.CID].stream.ReuseUntil) {
					return false
				}
				if _, ok := a.media.snapshot(v, a.cfg.Peek().Player); ok {
					e := a.media.entries[v.ID]
					if e.primed() {
						return false
					}
					a.primeTracks(ctx, e, next)
					return true
				}
				a.primeVideo(ctx, id, v, next)
				return true
			}
			if try(p.next) || p.mode != "all" {
				return
			}
			for _, t := range a.tabs.Tabs.Peek() {
				if t.Video != nil && !t.Sequence && !a.tabFinished(t) && try(nextVideo{tab: t.ID, video: *t.Video}) {
					return
				}
			}
		}
		stop = clock.After(3*time.Second, run)
	})
}

func (a *App) primeVideo(ctx context.Context, id tabs.TabID, v media.Video, done func()) {
	prefs, client, signed, routes := a.cfg.Peek().Player, a.videoClient(), a.auth.Peek().IsSignedIn(), a.routes()
	entry := a.media.entry(id, v.ID)
	fetchPlayback(a, ctx, func(ctx context.Context) (*nextLoad, error) {
		r := &nextLoad{video: v}
		if !r.resolve(ctx, client, prefs, signed) {
			return nil, nil
		}
		routes.selectRoutes(&r.source, r.stream)
		if !cacheable(r.source) {
			return nil, nil
		}
		r.qn, r.codec, r.reused = prefs.PreferredQuality, prefs.PreferredCodec, true
		return r, nil
	}, func(r *nextLoad, _ error) {
		if r == nil || a.media.entries[v.ID] != entry {
			done()
			return
		}
		if id != "" {
			t, ok := a.tabs.TabByID(id)
			if !ok || t.Video == nil || t.Video.ID != v.ID {
				done()
				return
			}
		}
		entry.ahead = r
		a.primeTracks(ctx, entry, done)
	})
}

const (
	videoHead = 2 << 20
	audioHead = 256 << 10
)

func (e *mediaEntry) primed() bool {
	s := e.ahead.source
	return e.buffer.HasPrefix(s.PathOrURL, videoHead) && (s.AudioURL == "" || e.buffer.HasPrefix(s.AudioURL, audioHead))
}

func (a *App) primeTracks(ctx context.Context, entry *mediaEntry, done func()) {
	r, buffer := entry.ahead, entry.buffer
	src := r.source
	fetchPlayback(a, ctx, func(ctx context.Context) (struct{}, error) {
		if src.AudioURL != "" {
			if err := buffer.Prime(ctx, src.AudioURL, src.Headers, audioHead); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, buffer.Prime(ctx, src.PathOrURL, src.Headers, videoHead)
	}, func(_ struct{}, _ error) { done() })
}
