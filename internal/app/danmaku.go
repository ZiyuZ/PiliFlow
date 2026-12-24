package app

import (
	"math"
	"sort"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type bullet struct {
	layout     *ui.TextLayout
	start, end float64
	mode       int
	color      uint32
}

// Only changes affecting lane assignment or text metrics invalidate shaped text.
type laneSettings struct {
	size                                     int
	bold, blockTop, blockBottom, blockScroll bool
	lifetime                                 float64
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
			var data *result[bili.DanmakuItem]
			var previous laneSettings
			el := ui.Box().HitTest(func(float32, float32, ui.Rect) bool { return false }).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Right(0), s.When(docked, s.Right(theme.DrawerWidth)), s.Overflow(s.Clip))
			ui.Effect(func() { c.Position.Get(); c.Status.Get(); a.cfg.Get(); b.dm.Get(); el.Repaint() })
			el.Draw(func(p *ui.Painter, r ui.Rect) {
				cfg := a.cfg.Peek().Player
				incoming := b.dm.Peek()
				if incoming == nil || len(incoming.items) == 0 || !cfg.DanmakuEnabled || c.AudioOnly.Peek() {
					return
				}
				playing := c.Status.Peek() == player.Playing
				if playing {
					p.AnimationFrame()
				}
				pos := clock.tick(time.Now(), c.Position.Peek().Seconds(), c.Rate.Peek(), playing)
				items := incoming.items
				lifeScroll := danmakuTraversal(cfg.DanmakuSpeedScale)
				height := float32(cfg.DanmakuFontSize + 10)
				n := max(1, int(r.H*float32(cfg.DanmakuArea)/height))
				settings := laneSettings{cfg.DanmakuFontSize, cfg.DanmakuBold, cfg.DanmakuBlockTop, cfg.DanmakuBlockBottom, cfg.DanmakuBlockScroll, lifeScroll}
				reset := len(tracks) != n || pos < last || pos-last > lifeScroll || settings != previous
				if incoming != data {
					// Appending a future segment must not reshuffle visible lanes.
					reset = reset || data == nil || len(items) < next || next > 0 && items[next-1] != data.items[next-1]
					data = incoming
				}
				if reset {
					previous = settings
					tracks = make([]bullet, n)
					next = sort.Search(len(items), func(i int) bool { return items[i].TimeSec >= pos-lifeScroll })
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
					if item.Mode == 4 && cfg.DanmakuBlockBottom || item.Mode == 5 && cfg.DanmakuBlockTop || item.Mode <= 3 && cfg.DanmakuBlockScroll {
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
						style := s.Of(s.Font("Microsoft YaHei UI, Segoe UI Variable Text, PingFang SC, sans-serif"), s.FontSize(float32(cfg.DanmakuFontSize)), weight, s.MaxLines(1))
						tracks[lane] = bullet{p.ShapeText(item.Text, style, 0), item.TimeSec, item.TimeSec + life, item.Mode, item.Color}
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
	return 7.5 / max(.5, min(2.5, scale))
}
