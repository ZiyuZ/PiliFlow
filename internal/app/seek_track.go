package app

import (
	"fmt"
	"math"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/danmaku"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/sponsorblock"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type seekTrack struct {
	preview        func() bool
	marks          func() []store.Bookmark
	timeline       *timelineView
	ctrl           *player.Controller
	chapters       func() []bili.VideoChapter
	snapEnabled    func() bool
	snapped        *ui.Signal[float64]
	snapStart      time.Time
	timelineDrops  func() []danmaku.AirdropPoint
	seek           func(time.Duration)
	undoAdvance    func()
	canUndoAdvance func() bool
	interval       *ui.Signal[loopRange]
}

const seekHeight = 26

// Use a small magnetic zone around chapter ticks and a wider exit zone.
// Cap the time span on long videos, keeping the nearest pixel reachable.
func snapChapter(chapters []bili.VideoChapter, at, duration, width, held float64) (bili.VideoChapter, bool) {
	if at <= 0 || at >= duration || width <= 0 {
		return bili.VideoChapter{}, false
	}
	perPixel := duration / width
	radius := min(5*perPixel, max(3, perPixel/2))
	var hit bili.VideoChapter
	nearest := math.Inf(1)
	for _, ch := range chapters {
		if ch.From <= 0 || ch.From >= duration {
			continue
		}
		delta := math.Abs(ch.From - at)
		if delta < nearest || delta == nearest && ch.From == held {
			nearest, hit = delta, ch
		}
	}
	if hit.From == held {
		radius *= 8.0 / 5
	}
	return hit, nearest <= radius
}

func (a *seekTrack) render(p theme.Palette, hidden func() bool) {
	c := a.ctrl
	ctx := ui.Current()
	a.snapped = ui.NewSignal(0.0)
	a.timelineDrops = ui.NewMemoFunc(a.timelineDrops, nil).Get
	progress := ui.NewSignal(0.0)
	second := ui.NewSignal(time.Duration(0))
	var dragging bool
	type timeline struct {
		position, duration time.Duration
		hidden             bool
	}
	ui.Watch(func() timeline {
		if hidden() {
			return timeline{hidden: true}
		}
		pos, d := c.Progress.Get(), c.Duration.Get()
		// Keep scrubbing precise. During normal playback only the
		// displayed second needs to advance the control.
		if c.Status.Get() == player.Playing && pos < d {
			pos = pos.Truncate(time.Second)
		}
		return timeline{pos, d, false}
	}, func(v, _ timeline) {
		if v.hidden || dragging {
			return
		}
		second.Set(v.position.Truncate(time.Second))
		if v.duration <= 0 {
			progress.Set(0)
			return
		}
		progress.Set(float64(v.position) / float64(v.duration))
	})
	hoverText, hoverSec, hovering := ui.NewSignal(""), ui.NewSignal(0.0), ui.NewSignal(false)
	withHeat := ui.NewMemo(func() bool { return hasHeat(a.timeline.heat.Get(), c.Duration.Get()) })
	height := s.Of(s.Height(seekHeight), s.When(withHeat.Get, s.Height(seekHeight+heatExtraHeight)))
	timestamp := s.Of(theme.Micro, theme.Tabular, s.NoShrink(true), s.MinWidth(42), s.When(func() bool { return c.Duration.Get() >= time.Hour }, s.MinWidth(54)), s.When(withHeat.Get, s.MarginTop(heatExtraHeight)))
	ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(func() string { return stamp(second.Get()) }).Style(timestamp, s.TextColor(p.Text))
		var inside bool
		clearHover := func() {
			a.snapped.Set(0)
			hovering.Set(false)
		}
		ui.Box().OnHover(func(in bool) {
			inside = in
			if !in && !dragging {
				clearHover()
			}
		}).Style(s.Width(0), s.Grow(1), s.MinWidth(0), height).Children(func() {
			bar := track(progress, p, a, hidden).Label("播放进度").Style(s.Width(s.Fill), height)
			var pointerX float32
			preview := func(x float32, precise bool) {
				pointerX = x
				width := max(1, bar.Bounds().W)
				duration := c.Duration.Peek().Seconds()
				if duration <= 0 {
					clearHover()
					return
				}
				sec := float64(min(1, max(0, x/width))) * duration
				chapters := a.chapters()
				var label string
				var snapped float64
				if !precise && a.snapEnabled() {
					if ch, ok := snapChapter(chapters, sec, duration, float64(width), a.snapped.Peek()); ok {
						sec, snapped = ch.From, ch.From
						label = stamp(seconds(sec)) + " · 章节起点"
						if ch.Content != "" {
							label = stamp(seconds(sec)) + " · " + ch.Content
						}
					}
				}
				if snapped != 0 && snapped != a.snapped.Peek() {
					a.snapStart = ctx.Now()
				}
				a.snapped.Set(snapped)
				if snapped == 0 {
					label = chapterHoverLabel(sec, duration, chapters, a.timelineDrops())
					nearest := 4 * duration / float64(width)
					for _, mark := range a.marks() {
						if delta := math.Abs(float64(mark.Second) - sec); delta <= nearest {
							nearest = delta
							label = stamp(time.Duration(mark.Second)*time.Second) + " · 书签 " + mark.Note
						}
					}
				}
				if dragging && x < -12 && a.canUndoAdvance() {
					label = "← 松开返回上一个视频"
				}
				hoverText.Set(label)
				hoverSec.Set(sec)
				hovering.Set(true)
				a.timeline.requestShots()
			}
			var lastSeek time.Duration
			seekPointer := func() {
				if !hovering.Peek() || c.Duration.Peek() <= 0 {
					return
				}
				sec := hoverSec.Peek()
				progress.Set(sec / c.Duration.Peek().Seconds())
				target := seconds(sec)
				second.Set(target.Truncate(time.Second))
				if target != lastSeek {
					lastSeek = target
					a.seek(target)
				}
			}
			bar.OnChange(func() {
				if dragging {
					seekPointer()
					return
				}
				// Keyboard and accessibility adjustments retain their original step.
				a.seek(time.Duration(progress.Peek() * float64(c.Duration.Peek())))
			})
			bar.OnPointer(func(e ui.PointerEvent) {
				switch e.Kind {
				case ui.PointerPress, ui.PointerMove:
					if e.Button != 0 {
						return
					}
					if e.Kind == ui.PointerPress {
						dragging = true
						lastSeek = -1
					}
					preview(e.X, e.Mods&ui.Shift != 0)
					// SliderBase skips OnChange when the raw pixel did not move.
					if a.snapped.Peek() != 0 {
						seekPointer()
					}
				case ui.PointerRelease, ui.PointerCancel:
					dragging = false
					if !inside || e.Kind == ui.PointerCancel {
						clearHover()
					}
					if e.Kind == ui.PointerRelease && e.Button == 0 && e.X < -12 {
						a.undoAdvance()
					}
				}
			})
			bar.OnPointerMove(func(x, y float32) {
				if !dragging {
					preview(x, ctx.Modifiers()&ui.Shift != 0)
				}
			})
			ui.Watch(func() bool { return ctx.Modifiers()&ui.Shift != 0 }, func(precise, _ bool) {
				if hovering.Peek() {
					preview(pointerX, precise)
					if dragging {
						seekPointer()
					}
				}
			})
			barSize := bar.Size()
			ui.Show(hovering.Get, func() {
				pill := ui.Column().Label("进度预览")
				size := pill.Size()
				pill.Style(theme.FadeMotion(), s.Position(s.Absolute), s.Bottom(func() float32 { return barSize.Get().Height + 6 }), s.MaxWidth(func() float32 { return max(1, min(218, barSize.Get().Width)) }), s.Left(func() float32 {
					width, w := barSize.Get().Width, size.Get().Width
					return max(0, min(width-w, width*float32(hoverSec.Get()/max(.001, c.Duration.Get().Seconds()))-w/2))
				}), s.Background(s.RGBA(20, 22, 29, .97)), s.Align(s.Center), s.Gap(5), s.Radius(theme.RadiusMD), s.Padding(6, 9), s.BorderWidth(1), s.BorderColor(p.OverlayBorder)).Children(func() {
					a.timeline.preview(hoverSec.Get)
					ui.Text(hoverText.Get).Style(theme.Caption, theme.Tabular, s.TextColor(p.Text), s.MaxLines(1))
				})
			})
		})
		ui.Text(func() string {
			label := stamp(c.Duration.Get())
			if a.preview() {
				return "试看 " + label
			}
			return label
		}).Style(timestamp, s.TextColor(p.TextMuted))
	})
}
func chapterHoverLabel(sec, durationSec float64, chapters []bili.VideoChapter, drops []danmaku.AirdropPoint) string {
	ts := stamp(seconds(sec))
	for _, pt := range drops {
		if pt.Category == sponsorblock.Highlight && math.Abs(sec-pt.TriggerSec) <= max(1., durationSec*.004) {
			return fmt.Sprintf("%s · 精彩时刻 %s", ts, stamp(seconds(pt.TriggerSec)))
		}
	}
	for _, pt := range drops {
		if pt.Category != "" {
			if sec >= pt.TriggerSec && sec < pt.TargetSec {
				return fmt.Sprintf("%s · %s → %s", ts, pt.Label, stamp(seconds(pt.TargetSec)))
			}
			continue
		}
		if math.Abs(sec-pt.TriggerSec) <= max(3., durationSec*.015) {
			return fmt.Sprintf("%s · 空降 → %s", ts, stamp(seconds(pt.TargetSec)))
		}
	}
	for i := len(chapters) - 1; i >= 0; i-- {
		ch := chapters[i]
		if ch.From <= sec && (ch.To <= ch.From || sec < ch.To) && ch.Content != "" {
			return fmt.Sprintf("%s · %s", ts, ch.Content)
		}
	}
	return ts
}

// Keep the full hit area while only painting a fine line and thumb.
func track(value *ui.Signal[float64], p theme.Palette, a *seekTrack, hidden func() bool) ui.Element {
	over := ui.NewSignal(false)
	var heatPath ui.Path
	var knob theme.SliderThumb
	el := ui.SliderBase(value, 0, 1).OnHover(over.Set).Style(s.Height(22), s.Cursor(s.CursorPointer))
	el.Draw(func(b *ui.Painter, r ui.Rect) {
		h, thumb := float32(3), float32(4)
		if over.Peek() {
			h, thumb = 5, 6
		}
		mid := r.Y + r.H/2
		if a != nil {
			mid = r.Y + r.H - seekHeight/2
		}
		fill := r.W * float32(value.Peek())
		b.Fill(ui.Rect{X: r.X, Y: mid - h/2, W: r.W, H: h}, p.Text.Alpha(.24), h/2)
		if a != nil {
			end := a.ctrl.Buffered.Peek()
			if width := r.W*float32(end) - fill; width > 0 {
				b.Fill(ui.Rect{X: r.X + fill, Y: mid - h/2, W: width, H: h}, p.Text.Alpha(.52), h/2)
			}
		}
		b.Fill(ui.Rect{X: r.X, Y: mid - h/2, W: fill, H: h}, p.Accent, h/2)
		if a != nil {
			if duration := a.ctrl.Duration.Peek(); duration > 0 {
				d := duration.Seconds()
				paintHeat(b, &heatPath, r, mid, p, a.timeline.heat.Peek(), duration)
				if interval := a.interval.Peek(); interval.set {
					x := r.X + r.W*float32(interval.from.Seconds()/d)
					color := s.Hex("#FFD574")
					b.Fill(ui.Rect{X: x - 1, Y: mid + 4, W: 2, H: 7}, color, 1)
					if interval.to > interval.from {
						end := r.X + r.W*float32(interval.to.Seconds()/d)
						b.Fill(ui.Rect{X: x, Y: mid + 9, W: end - x, H: 2}, color, 1)
						b.Fill(ui.Rect{X: end - 1, Y: mid + 4, W: 2, H: 7}, color, 1)
					}
				}
				for _, pt := range a.timelineDrops() {
					if pt.TriggerSec >= 0 && pt.TriggerSec < d {
						if pt.Category != "" {
							x := r.X + r.W*float32(pt.TriggerSec/d)
							color := communityKinds[pt.Category].color
							if pt.Category == sponsorblock.Highlight {
								b.Fill(ui.Rect{X: x - 2, Y: mid - 5, W: 4, H: 10}, color, 2)
								continue
							}
							width := min(r.X+r.W-x, max(float32(2), r.W*float32((min(d, pt.TargetSec)-pt.TriggerSec)/d)))
							b.Fill(ui.Rect{X: x, Y: mid - h/2, W: width, H: h}, color, h/2)
							continue
						}
						b.Fill(ui.Rect{X: r.X + r.W*float32(pt.TriggerSec/d) - 1.5, Y: mid - 4, W: 3, H: 8}, s.RGBA(255, 185, 64, .9), 1)
					}
				}
				for _, mark := range a.marks() {
					if float64(mark.Second) > d {
						continue
					}
					x := r.X + r.W*float32(float64(mark.Second)/d)
					b.Fill(ui.Rect{X: x - 2, Y: mid - 6, W: 4, H: 12}, s.Hex("#52E4BA"), 2)
				}
				for _, ch := range a.chapters() {
					if ch.From > 0 && ch.From < d {
						x := r.X + r.W*float32(ch.From/d)
						if ch.From == a.snapped.Peek() {
							if !theme.ReduceMotion.Peek() && !b.ReduceMotion() {
								t := max(0, float32(b.Now().Sub(a.snapStart))/float32(180*time.Millisecond))
								if t < 1 {
									radius := 5 + 7*t*(2-t)
									b.Fill(ui.Rect{X: x - radius, Y: mid - radius, W: 2 * radius, H: 2 * radius}, p.Accent.Alpha(.44*(1-t)), radius)
									b.AnimationFrame()
								}
							}
							b.Fill(ui.Rect{X: x - 5, Y: mid - 10, W: 10, H: 20}, p.Accent.Alpha(.32), 5)
							b.Fill(ui.Rect{X: x - 2, Y: mid - 8, W: 4, H: 16}, p.Text, 2)
						} else {
							b.Fill(ui.Rect{X: x - 1, Y: mid - 4, W: 2, H: 8}, p.Text.Alpha(.78), 1)
						}
					}
				}
			}
		}
		knob.Paint(b, r.X+fill, mid, thumb*2, thumb*2, p.Text)
	})
	ui.Effect(func() {
		if hidden() {
			return
		}
		if a != nil {
			a.snapped.Get()
			a.chapters()
			a.timeline.heat.Get()
			a.interval.Get()
			a.timelineDrops()
			a.ctrl.Duration.Get()
			a.ctrl.Buffered.Get()
			a.marks()
		}
		value.Get()
		over.Get()
		el.Repaint()
	})
	return el
}
