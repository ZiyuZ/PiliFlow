package app

import (
	"context"
	"sync"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
)

// Only immutable service results are shared. A login change replaces the
// entire collection, including pending reads and account-specific tracks.
type videoResources struct {
	submissions *resourceCache[submissionKey, bili.UserVideosPage]
	seasons     *resourceCache[seasonKey, bili.Season]
	details     *resourceCache[string, bili.VideoDetail]
	tags        *resourceCache[string, []string]
	related     *resourceCache[string, []bili.VideoItem]
	info        *resourceCache[int64, bili.PlayerInfo]
	segments    *resourceCache[segmentKey, []bili.DanmakuItem]
	subtitles   *resourceCache[trackKey, []bili.SubtitleCue]
	heat        *resourceCache[int64, *bili.Heatmap]
	shots       *resourceCache[int64, *bili.VideoShots]
}

type submissionKey struct {
	mid            int64
	order, keyword string
	page           int
}
type seasonKey struct{ season, episode int64 }
type segmentKey struct {
	cid     int64
	segment int
}
type trackKey struct{ cid, track int64 }

func newVideoResources() *videoResources {
	return &videoResources{
		submissions: newCache[submissionKey, bili.UserVideosPage](24, 2*time.Minute),
		seasons:     newCache[seasonKey, bili.Season](16, time.Minute),
		details:     newCache[string, bili.VideoDetail](64, 5*time.Minute),
		tags:        newCache[string, []string](64, 15*time.Minute),
		related:     newCache[string, []bili.VideoItem](24, 3*time.Minute),
		info:        newCache[int64, bili.PlayerInfo](48, 30*time.Second),
		segments:    newCache[segmentKey, []bili.DanmakuItem](24, 5*time.Minute),
		subtitles:   newCache[trackKey, []bili.SubtitleCue](16, 30*time.Minute),
		heat:        newCache[int64, *bili.Heatmap](48, 30*time.Minute),
		shots:       newCache[int64, *bili.VideoShots](48, 30*time.Minute),
	}
}

type resourceCache[K comparable, V any] struct {
	mu       sync.Mutex
	items    map[K]*resource[V]
	capacity int
	ttl      time.Duration
}

type resource[V any] struct {
	ready         chan struct{}
	cancel        context.CancelFunc
	readers       int
	value         V
	err           error
	used, expires time.Time
}

func newCache[K comparable, V any](n int, ttl time.Duration) *resourceCache[K, V] {
	return &resourceCache[K, V]{items: make(map[K]*resource[V]), capacity: n, ttl: ttl}
}

func (c *resourceCache[K, V]) forget(key K) {
	c.mu.Lock()
	delete(c.items, key)
	c.mu.Unlock()
}

// Network work is shared by all interested views. Cancel only when the
// last reader leaves. Expired and failed entries cannot replace a newer read.
func (c *resourceCache[K, V]) get(ctx context.Context, key K, load func(context.Context) (V, error)) (V, error) {
	var zero V
	if ctx.Err() != nil {
		return zero, ctx.Err()
	}
	c.mu.Lock()
	now := time.Now()
	e := c.items[key]
	if e != nil && e.cancel == nil && now.Before(e.expires) {
		e.used = now
		c.mu.Unlock()
		return e.value, nil
	}
	if e == nil || e.cancel == nil {
		shared, cancel := context.WithCancel(context.WithoutCancel(ctx))
		e = &resource[V]{ready: make(chan struct{}), cancel: cancel}
		c.items[key] = e
		go func() {
			defer cancel()
			value, err := load(shared)
			c.mu.Lock()
			defer c.mu.Unlock()
			e.value, e.err, e.cancel = value, err, nil
			e.used = time.Now()
			e.expires = e.used.Add(c.ttl)
			close(e.ready)
			if c.items[key] != e {
				return
			}
			if err != nil {
				delete(c.items, key)
				return
			}
			if len(c.items) > c.capacity {
				var oldest K
				var last time.Time
				for k, r := range c.items {
					if r.cancel == nil && (last.IsZero() || r.used.Before(last)) {
						oldest, last = k, r.used
					}
				}
				delete(c.items, oldest)
			}
		}()
	}
	e.readers++
	c.mu.Unlock()
	select {
	case <-e.ready:
		return e.value, e.err
	case <-ctx.Done():
		c.mu.Lock()
		e.readers--
		if e.readers == 0 && e.cancel != nil {
			if c.items[key] == e {
				delete(c.items, key)
			}
			e.cancel()
		}
		c.mu.Unlock()
		return zero, ctx.Err()
	}
}

// Capture both pointers on the UI thread before starting a request.
type videoClient struct {
	*bili.Client
	*videoResources
}

func (a *App) videoClient() videoClient { return videoClient{a.bili, a.resources} }

func (c videoClient) detail(ctx context.Context, id string) (bili.VideoDetail, error) {
	return c.details.get(ctx, id, func(ctx context.Context) (bili.VideoDetail, error) { return c.FetchVideoDetail(ctx, id) })
}

func (c videoClient) playerInfo(ctx context.Context, id string, cid int64) (bili.PlayerInfo, error) {
	return c.info.get(ctx, cid, func(ctx context.Context) (bili.PlayerInfo, error) { return c.FetchPlayerInfo(ctx, id, cid) })
}
