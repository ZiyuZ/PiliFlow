package app

import (
	"math"
	"slices"
	"sort"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/danmaku"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SetDanmakuScorer installs a quality filter on the UI thread. Nil disables it.
func (a *App) SetDanmakuScorer(s danmaku.Scorer) {
	a.danmakuScorer = s
	a.scorerVersion.Set(a.scorerVersion.Peek() + 1)
}

type bulletCache struct {
	raw     *result[bili.DanmakuItem]
	opts    danmaku.Options
	version int
	items   []danmaku.Bullet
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
	if prev := b.processed; prev != nil && prev.raw == raw && prev.version == v {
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
			return prev
		}
	}
	b.processed = &bulletCache{raw: raw, opts: o, version: v, items: danmaku.Process(raw.items, o)}
	return b.processed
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
	layout     *ui.TextLayout
	start, end float64
	mode       int
	color      uint32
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
			el := ui.Box().HitTest(func(float32, float32, ui.Rect) bool { return false }).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Right(0), s.When(docked, s.Right(theme.DrawerWidth)), s.Overflow(s.Clip))
			ui.Effect(func() { c.Position.Get(); c.Status.Get(); el.Repaint() })
			ui.Effect(func() { incoming = a.processedBullets(b); el.Repaint() })
			el.Draw(func(p *ui.Painter, r ui.Rect) {
				cfg := a.cfg.Peek().Player

				if incoming == nil || len(incoming.items) == 0 || !cfg.DanmakuEnabled || c.AudioOnly.Peek() {
					return
				}
				playing := c.Status.Peek() == player.Playing
				if playing {
					p.AnimationFrame()
				}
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
				n := max(1, int(r.H*float32(cfg.DanmakuArea)/height))
				settings := laneSettings{cfg.DanmakuFontSize, cfg.DanmakuBold, cfg.DanmakuDensity, lifeScroll}
				reset := len(tracks) != n || pos < last || pos-last > lifeScroll || settings != previous
				if incoming != data {
					// Appending a future segment must not reshuffle visible lanes.
					if b.isLive() && data != nil && data.raw != incoming.raw {
						// Expiring old chat rows must not move bullets already in flight.
						next = sort.Search(len(items), func(i int) bool { return items[i].TimeSec > last })
					} else {
						reset = reset || data == nil || len(items) < next || next > 0 && !slices.Equal(items[:next], data.items[:next])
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
						weight := s.FontWeight(500)
						if cfg.DanmakuBold {
							weight = s.FontWeight(700)
						}
						fontSize := float32(cfg.DanmakuFontSize)
						if cfg.DanmakuEnlargeMerged {
							fontSize *= item.Scale
						}
						style := s.Of(s.Font("Microsoft YaHei UI, Segoe UI Variable Text, PingFang SC, sans-serif"), s.FontSize(fontSize), weight, s.MaxLines(1))
						tracks[lane] = bullet{p.ShapeText(item.DisplayText, style, 0), item.TimeSec, item.TimeSec + life, item.Mode, item.Color}
						break
					}
				}
				alpha := float32(cfg.DanmakuOpacity)
				for i, t := range tracks {
					if t.layout == nil || pos < t.start || pos >= t.end {
						continue
					}
					width := t.layout.Width
					x := (r.W - width) / 2
					if t.mode <= 3 {
						x = r.W - (r.W+width)*float32((pos-t.start)/lifeScroll)
					}
					x += r.X
					y := r.Y + float32(i)*height + 3
					dark := s.RGBA(0, 0, 0, .85*alpha)
					switch cfg.DanmakuOutline {
					case "stroke":
						const d, k = 1.4, 1.4 * .7
						p.TextColored(t.layout, x, y+1.8, s.RGBA(0, 0, 0, .32*alpha), nil)
						for _, off := range [8][2]float32{{-d, 0}, {d, 0}, {0, d}, {0, -d}, {-k, k}, {k, k}, {k, -k}, {-k, -k}} {
							p.TextColored(t.layout, x+off[0], y+off[1], dark, nil)
						}
					case "shadow":
						p.TextColored(t.layout, x+1.5, y+1.5, dark, nil)
					}
					p.TextColored(t.layout, x, y, s.RGBA(uint8(t.color>>16), uint8(t.color>>8), uint8(t.color), alpha), nil)
				}
			})
		})
	})
}

func danmakuTraversal(scale float64) float64 {
	if scale <= 0 {
		scale = 1
	}
	return 17.0 / max(.5, min(2.5, scale))
}
