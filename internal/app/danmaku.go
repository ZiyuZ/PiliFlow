package app

import (
	"context"
	"fmt"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/danmaku"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type cloudSyncState struct {
	loading, failed bool
	updated         time.Time
}

func (a *App) resetCloudRules() {
	if a.cancelRules != nil {
		a.cancelRules()
		a.cancelRules = nil
	}
	a.cloudRules.Set(nil)
	a.cloudSync.Set(cloudSyncState{})
}

func (a *App) refreshCloudRules(manual bool) {
	if a.bili == nil || !a.cfg.Peek().Player.DanmakuCloud || !a.auth.Peek().IsSignedIn() {
		a.resetCloudRules()
		return
	}
	if a.cancelRules != nil {
		return
	}
	// The last successful snapshot stays in effect while the request runs.
	ctx, cancel := context.WithCancel(a.session)
	a.cancelRules = cancel
	a.cloudSync.Set(cloudSyncState{loading: true})
	fetchPlayback(a, ctx, a.bili.DanmakuRules, func(r bili.DanmakuRules, err error) {
		defer cancel()
		a.cancelRules = nil
		if err != nil {
			if !a.expireAuth(err) {
				a.cloudSync.Set(cloudSyncState{failed: true})
				if manual {
					a.toast("刷新失败 · " + friendlyError(err))
				}
			}
			return
		}
		old := a.cloudRules.Peek()
		if old == nil || !slices.Equal(old.Keywords, r.Keywords) || !slices.Equal(old.Regex, r.Regex) || !slices.Equal(old.Users, r.Users) {
			a.cloudRules.Set(&r)
		}
		a.cloudSync.Set(cloudSyncState{updated: time.Now()})
		if manual {
			a.toast(fmt.Sprintf("云端屏蔽规则已刷新，共 %d 条", r.Count()))
		}
	})
}

type bulletCache struct {
	cloud    *bili.DanmakuRules
	batch    danmaku.Batch
	extended bool
	raw      *result[bili.DanmakuItem]
	opts     danmaku.Options
	items    []danmaku.Bullet
	pending  *ui.Signal[*bulletCache]
}

func (a *App) processedBullets(b *playback) *bulletCache {
	raw, c := b.dm.Get(), a.cfg.Get().Player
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
	}
	cloud := a.cloudRules.Get()
	var visible *bulletCache
	if prev := b.processed; prev != nil && prev.cloud == cloud {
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
	cache := &bulletCache{cloud: cloud, raw: raw, opts: o, pending: ui.NewSignal(visible)}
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
	fetchPlayback(a, b.ctx, func(context.Context) (danmaku.Batch, error) {
		if r := cache.cloud; r != nil {
			o.BlockKeywords = slices.Concat(o.BlockKeywords, r.Keywords)
			o.BlockRegex = slices.Concat(o.BlockRegex, r.Regex)
			o.BlockUsers = slices.Concat(o.BlockUsers, r.Users)
		}
		if extend {
			return danmaku.Append(previous.batch, raw.items[len(previous.raw.items):], o), nil
		}
		return danmaku.Append(danmaku.Batch{}, raw.items, o), nil
	}, func(batch danmaku.Batch, _ error) {
		b.processingBullets = false
		if next := b.processed; next != cache {
			if next != nil && next.pending != nil {
				a.processBulletBatch(b, next)
			}
			return
		}
		if b.dm.Peek() == raw {
			pending := cache.pending
			cache.batch, cache.extended = batch, extend
			cache.items, cache.pending = batch.Bullets, nil
			pending.Set(cache)
		}
	})
}

func admitBullet(tracks []bullet, item danmaku.Bullet, limit int) bool {
	if item.Own || limit <= 0 || item.Count >= 3 {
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

// The sender gets the first free lane, then the soonest expiring
// ordinary message's lane. Other messages never evict one in flight.
func bulletLane(tracks []bullet, item danmaku.Bullet) int {
	candidate := -1
	for i := range tracks {
		lane := i
		if item.Mode == 4 {
			lane = len(tracks) - 1 - i
		}
		t := tracks[lane]
		if t.end <= item.TimeSec {
			return lane
		}
		if !item.Own {
			continue
		}
		if candidate < 0 || (tracks[candidate].own && !t.own) || (tracks[candidate].own == t.own && t.end < tracks[candidate].end) {
			candidate = lane
		}
	}
	return candidate
}

type bullet struct {
	id            int64
	text          string
	own           bool
	lineHeight    float32
	glyphs        []ui.Glyph
	width, ascent float32
	start, end    float64
	mode          int
	ink           bulletInk
}

const defaultBulletFonts = "Microsoft YaHei UI, Segoe UI Variable Text, PingFang SC, Noto Sans CJK SC, sans-serif"

func bulletFont(cfg store.PlayerConfig) ui.Font {
	family := defaultBulletFonts
	if cfg.DanmakuFontFamily != "" {
		family = cfg.DanmakuFontFamily + ", " + family
	}
	return ui.Font{Family: family, Size: float32(cfg.DanmakuFontSize), Weight: cfg.DanmakuFontWeight}
}

func shapeBullet(text string, color uint32, font ui.Font) bullet {
	t := shapeGeometry(text, font)
	t.ink = newBulletInk(color, font.Size)
	return t
}

func shapeGeometry(text string, font ui.Font) bullet {
	glyphs := ui.Shape(text, font)
	if len(glyphs) == 0 {
		return bullet{}
	}
	tail := glyphs[len(glyphs)-1]
	metrics := font.Metrics()
	return bullet{glyphs: glyphs, width: tail.X + tail.Advance, ascent: metrics.Ascent, lineHeight: metrics.Ascent + metrics.Descent}
}

var (
	danmakuEffectNames = []string{"增强", "描边", "柔影", "无"}
	danmakuEffects     = []string{"enhanced", "outline", "soft", "none"}
)

type bulletInk struct {
	original, fill, edge s.Color
	stroke, blur         float32
}

// Keep saturated colors legible against a dark contour. Lift dim colors
// once at shaping time, without sampling video frames or adding a draw pass.
func newBulletInk(rgb uint32, size float32) bulletInk {
	fill := s.RGB(uint8(rgb>>16), uint8(rgb>>8), uint8(rgb))
	original := fill
	r, g, b := float32(fill.R), float32(fill.G), float32(fill.B)
	peak := max(r, g, b)
	luma := .299*r + .587*g + .114*b
	edge := s.RGB(0, 0, 0)
	if peak-min(r, g, b) >= 40 {
		gain := max(float32(1), 232/peak)
		fill = s.RGB(uint8(r*gain), uint8(g*gain), uint8(b*gain))
		if luma *= gain; luma < 124 {
			fill = fill.Mix(s.RGB(255, 255, 255), (124-luma)/(255-luma))
		}
	} else if luma < 118 {
		edge = s.RGB(248, 248, 248)
	}
	// GlyphStroke straddles the contour. The final fill covers its inner half.
	return bulletInk{original: original, fill: fill, edge: edge,
		stroke: max(1.5, min(4, size*.10)),
		blur:   max(2, min(7, size*.16)),
	}
}

const fixedBulletSeconds = 4

// Logical pixels per second of media time. Neither the viewport nor the
// shaped text width participates in the speed calculation.
func danmakuSpeed(scale float64) float64 {
	if scale <= 0 {
		scale = 1
	}
	return 96 * min(2.5, max(.5, scale))
}

func (t *bullet) enter(viewWidth float32, speed float64) {
	t.end = t.start + fixedBulletSeconds
	if t.mode <= 3 {
		t.end = t.start + (float64(viewWidth)+float64(t.width))/speed
	}
}

// Anchor rolling text by the time its trailing edge reaches the left edge.
// Expanding the player then leaves already visible text exactly where it was.
func (t bullet) scrollX(pos, speed float64) float32 {
	return float32((t.end-pos)*speed - float64(t.width))
}

func (t *bullet) reframe(pos, oldSpeed, speed float64, viewWidth float32) {
	if t.mode > 3 || t.end <= pos {
		return
	}
	// A narrower player may put the entire message beyond its right edge.
	// Let it enter there immediately instead of scrolling through hidden space.
	remaining := min((t.end-pos)*oldSpeed, float64(viewWidth)+float64(t.width))
	t.end = pos + remaining/speed
}

// Only changes affecting lane assignment or text metrics invalidate shaped text.
type laneSettings struct {
	font    ui.Font
	density int
}

type danmakuClock struct {
	clockPos, sample   float64
	lastTick, sampleAt time.Time
	playing, stalled   bool
}

func (c *danmakuClock) tick(now time.Time, actual, rate float64, playing, waiting bool) float64 {
	// A seek can publish its destination before the first frame is ready.
	if waiting && !c.lastTick.IsZero() {
		c.playing = false
		return c.clockPos
	}
	wasStalled := c.stalled
	if actual != c.sample || !c.playing {
		c.sampleAt = now
	}
	// Interpolate between frames, but never run indefinitely on a stale sample.
	c.stalled = playing && now.Sub(c.sampleAt) >= 100*time.Millisecond
	switch {
	case c.lastTick.IsZero():
		c.clockPos = actual
	case wasStalled && playing && c.playing && !c.stalled:
		// Resume from the new frame without adding wall time spent waiting.
		if actual < c.sample || actual > c.clockPos {
			c.clockPos = actual
		}
	case playing && c.playing && !c.stalled:
		dt := now.Sub(c.lastTick).Seconds()
		predicted := c.clockPos + dt*rate
		delta := actual - predicted
		if actual < c.sample-.45 || delta > .45 {
			c.clockPos = actual
		} else {
			c.clockPos = max(c.clockPos, predicted+delta*min(1, dt*3))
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

func (a *App) danmaku(id tabs.TabID, right func() float32, hover *bulletHover) {
	c := a.ctrl
	ui.DynamicOn(a.live.Get, func(b *playback) {
		if b == nil || b.id != id {
			return
		}
		ui.Show(func() bool { return a.cfg.Get().Player.DanmakuEnabled && !c.AudioOnly.Get() }, func() {
			ui.OnCleanup(func() { hover.hits = nil })
			var clock danmakuClock
			var tracks []bullet
			var next int
			var last float64
			var lastSpeed float64
			var lastWidth float32
			var data, incoming *bulletCache
			var previous laneSettings
			font := ui.NewMemo(func() ui.Font { return bulletFont(a.cfg.Get().Player) })
			el := ui.Box().HitTest(func(float32, float32, ui.Rect) bool { return false }).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Right(right), s.Overflow(s.Clip))
			ctx := ui.Current()
			scale := ctx.Scale()
			var animating bool
			var wakeAt float64
			// Rolling text owns its animation clock. During a gap, wake on the
			// next admission, fixed-line expiry, transport change or seek.
			var sample float64
			var previousStatus player.BackendStatus
			waiting := ui.NewMemo(func() bool { return b.isVOD() && c.Waiting() })
			var wasWaiting bool
			ui.Effect(func() {
				status := c.Status.Get()
				wait := waiting.Get()
				pos := c.Position.Get().Seconds()
				if b.isLive() {
					pos = time.Since(b.live.startedAt).Seconds()
				}
				wake := status != player.Playing || clock.stalled && pos != sample || pos < sample || pos >= wakeAt
				if status != previousStatus || wait != wasWaiting || incoming != nil && len(incoming.items) > 0 && !animating && wake {
					el.Repaint()
				}
				sample, previousStatus, wasWaiting = pos, status, wait
			})
			var layouts bulletLayouts
			batch := ui.NewMemo(func() *bulletCache { return a.processedBullets(b) })
			if b.isVOD() {
				ui.Watch(func() bulletWindow {
					cfg := a.cfg.Get().Player
					if !cfg.DanmakuEnabled || c.AudioOnly.Get() {
						return bulletWindow{}
					}
					return bulletWindow{batch.Get(), font.Get(), int(c.Progress.Get() / time.Second), cfg.DanmakuEnlargeMerged}
				}, func(w, _ bulletWindow) { layouts.warm(b.ctx, w) })
			}
			var inset float32
			ui.Effect(func() {
				if b.isVOD() {
					inset = b.vod.subtitleInset.Get()
				}
				_ = a.cfg.Get() // Style changes must repaint even while paused.
				incoming = batch.Get()
				el.Repaint()
			})
			el.Draw(func(p *ui.Painter, r ui.Rect) {
				if a.playLog.recording {
					defer a.playLog.finishDanmakuDraw(time.Now())
				}
				hover.hits = hover.hits[:0]
				animating = false
				wakeAt = math.Inf(1)
				cfg := a.cfg.Peek().Player

				if r.W <= 0 || r.H <= 0 || incoming == nil || len(incoming.items) == 0 || !cfg.DanmakuEnabled || c.AudioOnly.Peek() {
					return
				}
				wait := waiting.Peek()
				playing := c.Status.Peek() == player.Playing && !wait
				pos := c.Position.Peek().Seconds()
				if b.isLive() {
					pos = time.Since(b.live.startedAt).Seconds()
				} else {
					pos = clock.tick(time.Now(), pos, c.Rate.Peek(), playing, wait)
					playing = playing && !clock.stalled
				}
				items := incoming.items
				speed := danmakuSpeed(cfg.DanmakuSpeedScale)
				height := float32(cfg.DanmakuFontSize + 10)
				if cfg.DanmakuMerge && cfg.DanmakuEnlargeMerged {
					height = max(height, 1.38*float32(cfg.DanmakuFontSize)+4)
				}
				n := bulletLanes(r.H, height, float32(cfg.DanmakuArea), inset, b.isVOD() && cfg.DanmakuAvoidSubs)
				settings := laneSettings{font.Peek(), cfg.DanmakuDensity}
				lookback := max(fixedBulletSeconds, float64(r.W+incoming.batch.MaxScrollEm*float32(cfg.DanmakuFontSize))/speed)
				reset := pos < last || pos-last > lookback || settings != previous
				if incoming != data {
					// Appending a future segment must not reshuffle visible lanes.
					if (b.isLive() || incoming.extended) && data != nil && data.raw != incoming.raw {
						// A post or live batch can arrive just behind the playback clock.
						// Don't skip new rows, or restart the lanes already in flight.
						cutoff := last
						if old := data.raw.items; len(old) > 0 {
							cutoff = min(last, old[len(old)-1].TimeSec)
						}
						next = sort.Search(len(items), func(i int) bool { return items[i].TimeSec > cutoff })
					} else {
						reset = true
					}
					data = incoming
				}
				if reset {
					previous = settings
					tracks = make([]bullet, n)
					next = sort.Search(len(items), func(i int) bool { return items[i].TimeSec >= pos-lookback })
				} else {
					if len(tracks) != n {
						resized := make([]bullet, n)
						copy(resized, tracks)
						tracks = resized
					}
					if speed != lastSpeed || r.W < lastWidth {
						for i := range tracks {
							tracks[i].reframe(pos, lastSpeed, speed, r.W)
						}
					}
				}
				last, lastSpeed, lastWidth = pos, speed, r.W
				// Keep a lane reserved until the last glyph leaves the viewport.
				for next < len(items) && items[next].TimeSec <= pos {
					item := items[next]
					next++
					if item.Mode < 1 || item.Mode > 5 {
						continue
					}
					// After seeking, skip expired short messages before shaping glyphs.
					if item.Mode >= 4 {
						if item.TimeSec+fixedBulletSeconds <= pos {
							continue
						}
					} else if (pos-item.TimeSec)*speed > float64(r.W+item.ScrollEm*float32(cfg.DanmakuFontSize)) {
						continue
					}
					if !admitBullet(tracks, item, cfg.DanmakuDensity) {
						continue
					}
					lane := bulletLane(tracks, item)
					if lane < 0 {
						continue
					}
					key := bulletKey(item, settings.font, cfg.DanmakuEnlargeMerged)
					face := key.font
					t := layouts.layout(key)
					t.ink = newBulletInk(item.Color, face.Size)
					if len(t.glyphs) == 0 {
						continue
					}
					t.start, t.mode, t.own = item.TimeSec, item.Mode, item.Own
					t.id, t.text = item.ID, item.RawText
					if t.own {
						t.width += 12
					}
					t.enter(r.W, speed)
					if t.own && t.mode <= 3 {
						// Show the leading glyph immediately, even on a paused frame.
						lead := min(t.width, face.Size+6)
						if !playing {
							lead = min(t.width+4, r.W)
						}
						t.end -= float64(lead) / speed
					}
					if t.end > pos {
						tracks[lane] = t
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
						x = t.scrollX(pos, speed)
						animating = playing
					}
					x += r.X
					y := r.Y + float32(i)*height + 3
					if b.isVOD() && t.id > 0 && !t.own && alpha > 0 {
						hover.hits = append(hover.hits, bulletHit{b: b, cid: b.vod.dmCID, id: t.id, text: t.text, rect: ui.Rect{X: x - r.X, Y: y - r.Y, W: width, H: min(height, t.lineHeight)}})
					}
					drawBullet(p, t, align(x), align(y+t.ascent), alpha, cfg.DanmakuEffect)
				}
				if animating {
					p.AnimationFrame()
				}
			})
		})
	})
}

func drawBullet(p *ui.Painter, t bullet, x, y, alpha float32, effect string) {
	ink := t.ink
	if t.own {
		frame := ui.Rect{X: x, Y: y - t.ascent - 2, W: t.width, H: t.lineHeight + 4}
		p.Border(frame, s.RGBA(0, 0, 0, .68*alpha), 3, 3)
		frame.X++
		frame.Y++
		frame.W -= 2
		frame.H -= 2
		p.Border(frame, s.RGBA(255, 255, 255, alpha), 1, 2)
		x += 6
	}
	if effect == "none" {
		p.Glyphs(t.glyphs, x, y, ink.original.Alpha(alpha))
		return
	}
	fill := ink.fill.Alpha(alpha)
	if effect == "enhanced" || effect == "soft" {
		shade, strength := s.RGB(0, 0, 0), float32(.68)
		if effect == "soft" {
			shade, strength = ink.edge, .90
		}
		p.GlyphShadow(t.glyphs, x, y, fill, 0, 0, ink.blur, shade.Alpha(alpha*strength))
	}
	if effect == "enhanced" || effect == "outline" {
		p.GlyphStroke(t.glyphs, x, y, fill, ink.stroke, ink.edge.Alpha(alpha))
	}
	p.Glyphs(t.glyphs, x, y, fill)
}
