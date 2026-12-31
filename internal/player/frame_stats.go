package player

import (
	"sync/atomic"
	"time"
)

// All pooled renderers share the application's diagnostic setting.
var frameTiming atomic.Bool

func EnableFrameTiming(enabled bool) { frameTiming.Store(enabled) }

// FrameStats is published alongside the one-second submission cadence.
// Phase durations describe the same slowest frame, not independent peaks.
type FrameStats struct {
	GapAt                                   time.Time
	MaxWork                                 time.Duration
	WorkAt                                  time.Time
	TextureSkips                            int
	BeforeRender, NativeRender, AfterRender time.Duration
}

type FrameTimer struct{ start, render, submit time.Time }

func StartFrameTimer() FrameTimer {
	if !frameTiming.Load() {
		return FrameTimer{}
	}
	return FrameTimer{start: time.Now()}
}
func (t *FrameTimer) BeginRender() {
	if !t.start.IsZero() {
		t.render = time.Now()
	}
}
func (t *FrameTimer) EndRender() {
	if !t.start.IsZero() {
		t.submit = time.Now()
	}
}

func (s *FrameStats) Record(t FrameTimer, now time.Time, longestGap bool) {
	if t.start.IsZero() {
		return
	}
	if longestGap {
		s.GapAt = now
	}
	if work := now.Sub(t.start); work > s.MaxWork {
		s.MaxWork = work
		s.WorkAt = now
		s.BeforeRender = t.render.Sub(t.start)
		s.NativeRender = t.submit.Sub(t.render)
		s.AfterRender = now.Sub(t.submit)
	}
}

func (s *FrameStats) SkipTexture() {
	if frameTiming.Load() {
		s.TextureSkips++
	}
}
