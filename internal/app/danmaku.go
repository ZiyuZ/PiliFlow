package app

import (
	"sort"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type bullet struct {
	layout     *ui.TextLayout
	start, end float64
	mode       int
	color      uint32
}

func (a *App) danmaku(id tabs.TabID) {
	c := a.ctrl
	ui.DynamicOn(a.live.Get, func(b *playback) {
		if b == nil || b.id != id {
			return
		}
		ui.DynamicOn(b.dm.Get, func(data *result[bili.DanmakuItem]) {
			if data == nil || len(data.items) == 0 {
				return
			}
			ui.Show(func() bool {
				return a.cfg.Get().Player.DanmakuEnabled && c.Status.Get() == player.Playing && !c.AudioOnly.Get()
			}, func() {
				items := data.items
				var tracks []bullet
				var next int
				var last float64
				var sample time.Duration
				var sampled time.Time
				style := s.Of(s.FontSize(21), s.FontWeight(600), s.MaxLines(1))
				ui.Box().HitTest(func(float32, float32, ui.Rect) bool { return false }).Style(s.Position(s.Absolute), s.Size(s.Fill), s.Overflow(s.Clip)).Draw(func(p *ui.Painter, r ui.Rect) {
					if !a.cfg.Peek().Player.DanmakuEnabled || c.Status.Peek() != player.Playing || c.AudioOnly.Peek() {
						return
					}
					p.AnimationFrame()
					now := time.Now()
					if pos := c.Position.Peek(); pos != sample || sampled.IsZero() {
						sample, sampled = pos, now
					}
					// Smooth out mpv's discrete time-pos notifications, without drifting on stalls.
					pos := sample.Seconds() + min(.15, now.Sub(sampled).Seconds())*c.Rate.Peek()
					n := max(1, int(r.H/32))
					first := sort.Search(len(items), func(i int) bool { return items[i].TimeSec >= pos-8 })
					if len(tracks) != n || pos < last-.2 || next < first || pos-last > 8 {
						tracks = make([]bullet, n)
						next = first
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
						life := 7.5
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
							tracks[lane] = bullet{p.ShapeText(item.Text, style, 0), item.TimeSec, item.TimeSec + life, item.Mode, item.Color}
							break
						}
					}
					alpha := float32(a.cfg.Peek().Player.DanmakuOpacity)
					for i, t := range tracks {
						if t.layout == nil || pos < t.start || pos >= t.end {
							continue
						}
						width := t.layout.Width
						x := (r.W - width) / 2
						if t.mode <= 3 {
							x = r.W - (r.W+width)*float32((pos-t.start)/7.5)
						}
						x += r.X
						y := r.Y + float32(i)*32 + 3
						p.TextColored(t.layout, x+1, y+1, s.RGBA(0, 0, 0, .85*alpha), nil)
						p.TextColored(t.layout, x, y, s.RGBA(uint8(t.color>>16), uint8(t.color>>8), uint8(t.color), alpha), nil)
					}
				})
			})
		})
	})
}
