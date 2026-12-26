package app

import (
	"context"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/danmaku"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SetDanmakuScorer installs a filter on the UI thread. Score runs on a
// background worker, serialized across playback sessions. Nil disables it.
func (a *App) SetDanmakuScorer(s danmaku.Scorer) {
	a.danmakuScorer = s
	a.scorerVersion.Set(a.scorerVersion.Peek() + 1)
}

func (a *App) resetCloudRules() {
	if a.cancelRules != nil {
		a.cancelRules()
		a.cancelRules = nil
	}
	a.cloudRules.Set(nil)
}

func (a *App) refreshCloudRules() {
	a.resetCloudRules()
	if a.bili == nil || !a.cfg.Peek().Player.DanmakuCloud || !a.auth.Peek().IsSignedIn() {
		return
	}
	ctx, cancel := context.WithCancel(a.session)
	a.cancelRules = cancel
	fetchPlayback(a, ctx, a.bili.DanmakuRules, func(r bili.DanmakuRules, err error) {
		defer cancel()
		a.cancelRules = nil
		if err != nil {
			if !a.expireAuth(err) {
				a.toast("云端屏蔽规则加载失败，继续使用本地规则")
			}
			return
		}
		a.cloudRules.Set(&r)
	})
}

type bulletCache struct {
	cloud    *bili.DanmakuRules
	batch    danmaku.Batch
	extended bool
	raw      *result[bili.DanmakuItem]
	opts     danmaku.Options
	version  int
	items    []danmaku.Bullet
	pending  *ui.Signal[*bulletCache]
}

func (a *App) processedBullets(b *playback) *bulletCache {
	raw, c, v := b.dm.Get(), a.cfg.Get().Player, a.scorerVersion.Get()
	if raw == nil {
		b.processed = nil
		return nil
	}
	o := danmaku.Options{
		MergeEnabled:   c.DanmakuMerge,
		MergeWindowSec: float64(c.DanmakuMergeWindowSec),
		EnlargeMerged:  c.DanmakuEnlargeMerged,
		FuzzyMerge:     true,
		BlockTop:       c.DanmakuBlockTop,
		BlockBottom:    c.DanmakuBlockBottom,
		BlockScroll:    c.DanmakuBlockScroll,
		BlockKeywords:  c.DanmakuBlockKeywords,
		BlockRegex:     c.DanmakuBlockRegex,
		BlockUsers:     c.DanmakuBlockUsers,
		Scorer:         a.danmakuScorer,
		MinScore:       .5,
	}
	cloud := a.cloudRules.Get()
	var visible *bulletCache
	if prev := b.processed; prev != nil && prev.version == v && prev.cloud == cloud {
		p := prev.opts
		if p.MergeEnabled == o.MergeEnabled &&
			p.MergeWindowSec == o.MergeWindowSec &&
			p.EnlargeMerged == o.EnlargeMerged &&
			p.BlockTop == o.BlockTop &&
			p.BlockBottom == o.BlockBottom &&
			p.BlockScroll == o.BlockScroll &&
			slices.Equal(p.BlockKeywords, o.BlockKeywords) &&
			slices.Equal(p.BlockRegex, o.BlockRegex) &&
			slices.Equal(p.BlockUsers, o.BlockUsers) {
			if prev.raw == raw {
				if prev.pending != nil {
					return prev.pending.Get()
				}
				return prev
			}
			// Keep the existing lanes visible while processing the next segment.
			if prev.pending != nil {
				visible = prev.pending.Peek()
			} else if b.isLive() || (len(prev.items) > 0 && len(raw.items) >= len(prev.raw.items) && raw.items[0].ID == prev.raw.items[0].ID) {
				visible = prev
			}
		}
	}
	o.BlockKeywords = slices.Clone(o.BlockKeywords)
	o.BlockRegex = slices.Clone(o.BlockRegex)
	o.BlockUsers = slices.Clone(o.BlockUsers)
	cache := &bulletCache{cloud: cloud, raw: raw, opts: o, version: v, pending: ui.NewSignal(visible)}
	b.processed = cache
	if !b.processingBullets {
		a.processBulletBatch(b, cache)
	}
	return cache.pending.Get()
}

// Both the overlay and drawer consume the same immutable result. Bound work
// to one running batch plus the newest request, including bursts of live chat.
func (a *App) processBulletBatch(b *playback, cache *bulletCache) {
	b.processingBullets = true
	raw, o := cache.raw, cache.opts
	previous := cache.pending.Peek()
	extend := b.isVOD() && previous != nil && b.vod.dmBase == previous.raw
	type processed struct {
		batch    danmaku.Batch
		extended bool
	}
	fetchPlayback(a, b.ctx, func(context.Context) (processed, error) {
		if r := cache.cloud; r != nil {
			o.BlockKeywords = slices.Concat(o.BlockKeywords, r.Keywords)
			o.BlockRegex = slices.Concat(o.BlockRegex, r.Regex)
			o.BlockUsers = slices.Concat(o.BlockUsers, r.Users)
		}
		if o.Scorer != nil {
			a.scorerMu.Lock()
			defer a.scorerMu.Unlock()
		}
		if extend {
			return processed{danmaku.Append(previous.batch, raw.items[len(previous.raw.items):], o), true}, nil
		}
		return processed{danmaku.Append(danmaku.Batch{}, raw.items, o), false}, nil
	}, func(result processed, _ error) {
		b.processingBullets = false
		if next := b.processed; next != cache {
			if next != nil && next.pending != nil {
				a.processBulletBatch(b, next)
			}
			return
		}
		if b.dm.Peek() == raw {
			pending := cache.pending
			cache.batch, cache.extended = result.batch, result.extended
			cache.items, cache.pending = result.batch.Bullets, nil
			pending.Set(cache)
		}
	})
}

func admitBullet(tracks []bullet, item danmaku.Bullet, limit int) bool {
	if limit <= 0 || item.Count >= 3 {
		return true
	}
	active := 0
	for _, t := range tracks {
		if t.start <= item.TimeSec && t.end > item.TimeSec {
			active++
			if active >= limit {
				return false
			}
		}
	}
	return true
}

type bullet struct {
	glyphs        []ui.Glyph
	width, ascent float32
	start, end    float64
	mode          int
	color         uint32
}

// Only changes affecting lane assignment or text metrics invalidate shaped text.
type laneSettings struct {
	size     int
	bold     bool
	density  int
	lifetime float64
}

type danmakuClock struct {
	clockPos, sample float64
	lastTick         time.Time
	playing          bool
}

func (c *danmakuClock) tick(now time.Time, actual, rate float64, playing bool) float64 {
	dt := now.Sub(c.lastTick).Seconds()
	switch {
	case c.lastTick.IsZero():
		c.clockPos = actual
	case playing && c.playing:
		c.clockPos += dt * rate
		delta := actual - c.clockPos
		if math.Abs(delta) > .45 {
			c.clockPos = actual
		} else {
			c.clockPos += delta * min(1, dt*3)
		}
	case actual != c.sample && (!c.playing || math.Abs(actual-c.clockPos) > .45):
		c.clockPos = actual
	}
	c.lastTick, c.sample, c.playing = now, actual, playing
	return c.clockPos
}

func bulletLanes(height, line, area, inset float32, avoid bool) int {
	available := height * area
	if avoid {
		available = min(available, height-max(.18*height, inset))
	}
	if available < line && avoid && height-inset < line {
		return 0
	}
	return max(1, int(available/line))
}

func (a *App) danmaku(id tabs.TabID, docked func() bool) {
	c := a.ctrl
	ui.DynamicOn(a.live.Get, func(b *playback) {
		if b == nil || b.id != id {
			return
		}
		ui.Show(func() bool { return a.cfg.Get().Player.DanmakuEnabled && !c.AudioOnly.Get() }, func() {
			var clock danmakuClock
			var tracks []bullet
			var next int
			var last float64
			var data, incoming *bulletCache
			var previous laneSettings
			el := ui.Box().HitTest(func(float32, float32, ui.Rect) bool { return false }).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Right(0), s.When(docked, s.Right(drawerWidth())), s.Overflow(s.Clip))
			ctx := ui.Current()
			scale := ctx.Scale()
			var animating bool
			var wakeAt float64
			// Rolling text owns its animation clock. During a gap, wake on the
			// next admission, fixed-line expiry, transport change or seek.
			var sample float64
			var previousStatus player.BackendStatus
			ui.Effect(func() {
				status := c.Status.Get()
				pos := c.Position.Get().Seconds()
				if b.isLive() {
					pos = time.Since(b.live.startedAt).Seconds()
				}
				if status != previousStatus || incoming != nil && len(incoming.items) > 0 && !animating && (status != player.Playing || pos < sample || pos >= wakeAt) {
					el.Repaint()
				}
				sample, previousStatus = pos, status
			})
			var inset float32
			ui.Effect(func() {
				if b.isVOD() {
					inset = b.vod.subtitleInset.Get()
				}
				incoming = a.processedBullets(b)
				el.Repaint()
			})
			el.Draw(func(p *ui.Painter, r ui.Rect) {
				animating = false
				wakeAt = math.Inf(1)
				cfg := a.cfg.Peek().Player

				if incoming == nil || len(incoming.items) == 0 || !cfg.DanmakuEnabled || c.AudioOnly.Peek() {
					return
				}
				playing := c.Status.Peek() == player.Playing
				pos := clock.tick(time.Now(), c.Position.Peek().Seconds(), c.Rate.Peek(), playing)
				if b.isLive() {
					pos = time.Since(b.live.startedAt).Seconds()
				}
				items := incoming.items
				lifeScroll := danmakuTraversal(cfg.DanmakuSpeedScale)
				height := float32(cfg.DanmakuFontSize + 10)
				if cfg.DanmakuMerge && cfg.DanmakuEnlargeMerged {
					height = max(height, 1.38*float32(cfg.DanmakuFontSize)+4)
				}
				n := bulletLanes(r.H, height, float32(cfg.DanmakuArea), inset, b.isVOD() && cfg.DanmakuAvoidSubs)
				settings := laneSettings{cfg.DanmakuFontSize, cfg.DanmakuBold, cfg.DanmakuDensity, lifeScroll}
				reset := len(tracks) != n || pos < last || pos-last > lifeScroll || settings != previous
				if incoming != data {
					// Appending a future segment must not reshuffle visible lanes.
					if (b.isLive() || incoming.extended) && data != nil && data.raw != incoming.raw {
						// Expiring old chat rows must not move bullets already in flight.
						next = sort.Search(len(items), func(i int) bool { return items[i].TimeSec > last })
					} else {
						reset = true
					}
					data = incoming
				}
				if reset {
					previous = settings
					tracks = make([]bullet, n)
					next = sort.Search(len(items), func(i int) bool { return items[i].TimeSec >= pos-max(4, lifeScroll) })
				}
				last = pos
				// Keep a lane reserved for the entire traversal. Drop excess bullets
				// rather than letting a longer, faster one catch up to a shorter one.
				for next < len(items) && items[next].TimeSec <= pos {
					item := items[next]
					next++
					if item.Mode < 1 || item.Mode > 5 {
						continue
					}
					if !admitBullet(tracks, item, cfg.DanmakuDensity) {
						continue
					}
					life := lifeScroll
					if item.Mode >= 4 {
						life = 4
					}
					if item.TimeSec+life <= pos {
						continue
					}
					for j := range tracks {
						lane := j
						if item.Mode == 4 {
							lane = n - 1 - j
						}
						if tracks[lane].end > item.TimeSec {
							continue
						}
						weight := 500
						if cfg.DanmakuBold {
							weight = 700
						}
						fontSize := float32(cfg.DanmakuFontSize)
						if cfg.DanmakuEnlargeMerged {
							fontSize *= item.Scale
						}
						font := ui.Font{Family: "Microsoft YaHei UI, Segoe UI Variable Text, PingFang SC, sans-serif", Size: fontSize, Weight: weight}
						glyphs := ui.Shape(item.DisplayText, font)
						if len(glyphs) == 0 {
							break
						}
						tail := glyphs[len(glyphs)-1]
						tracks[lane] = bullet{glyphs, tail.X + tail.Advance, font.Metrics().Ascent, item.TimeSec, item.TimeSec + life, item.Mode, item.Color}
						break
					}
				}
				alpha := float32(cfg.DanmakuOpacity)
				if next < len(items) {
					wakeAt = items[next].TimeSec
				}
				sc := max(float32(.1), scale.Peek()*ctx.Zoom())
				align := func(v float32) float32 { return float32(math.Round(float64(v*sc))) / sc }
				for i, t := range tracks {
					if t.glyphs == nil || pos < t.start || pos >= t.end {
						continue
					}
					wakeAt = min(wakeAt, t.end)
					width := t.width
					x := (r.W - width) / 2
					if t.mode <= 3 {
						x = r.W - (r.W+width)*float32((pos-t.start)/lifeScroll)
						animating = playing
					}
					x += r.X
					y := r.Y + float32(i)*height + 3
					drawBullet(p, t, align(x), align(y+t.ascent), alpha, cfg.DanmakuOutline)
				}
				if animating {
					p.AnimationFrame()
				}
			})
		})
	})
}

func drawBullet(p *ui.Painter, t bullet, x, y, alpha float32, outline string) {
	r, g, b := uint8(t.color>>16), uint8(t.color>>8), uint8(t.color)
	edge := s.RGBA(0, 0, 0, alpha)
	if 299*int(r)+587*int(g)+114*int(b) < 90000 {
		edge = s.RGBA(255, 255, 255, alpha)
	}
	fill := s.RGBA(r, g, b, alpha)
	switch outline {
	case "stroke":
		p.GlyphStroke(t.glyphs, x, y, fill, 1.6, edge)
	case "shadow":
		p.Glyphs(t.glyphs, x+1, y+1, edge)
	}
	p.Glyphs(t.glyphs, x, y, fill)
}

func danmakuTraversal(scale float64) float64 {
	if scale <= 0 {
		scale = 1
	}
	return 17.0 / max(.5, min(2.5, scale))
}
