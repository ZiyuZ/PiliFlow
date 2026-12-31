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
	TextureBypasses                         int
	Superseded                              int
	BeforeRender, NativeRender, AfterRender time.Duration
	FrameLock, StateLock, TextureWait       time.Duration
	PickupWait                              time.Duration
	PickupAt                                time.Time
}

type FrameTimer struct {
	start, render, submit, locked, state, acquire time.Time
	textureWait                                   time.Duration
	busyTextures                                  int
}

func (t *FrameTimer) BusyTexture() { t.busyTextures++ }

func (t *FrameTimer) FrameLocked() {
	if !t.start.IsZero() {
		t.locked = time.Now()
	}
}
func (t *FrameTimer) StateLocked() {
	if !t.start.IsZero() {
		t.state = time.Now()
	}
}
func (t *FrameTimer) BeginAcquire() {
	if !t.start.IsZero() {
		t.acquire = time.Now()
	}
}
func (t *FrameTimer) EndAcquire() {
	if !t.start.IsZero() {
		t.textureWait += time.Since(t.acquire)
	}
}

func (s *FrameStats) Pickup(ready time.Time) {
	if ready.IsZero() || !frameTiming.Load() {
		return
	}
	if wait := time.Since(ready); wait > s.PickupWait {
		s.PickupWait, s.PickupAt = wait, ready
	}
}

func (t *FrameTimer) ReadyAt() time.Time {
	if t.start.IsZero() {
		return time.Time{}
	}
	return time.Now()
}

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
	s.TextureBypasses += t.busyTextures
	if longestGap {
		s.GapAt = now
	}
	if work := now.Sub(t.start); work > s.MaxWork {
		s.MaxWork = work
		s.WorkAt = now
		s.BeforeRender = t.render.Sub(t.start)
		s.NativeRender = t.submit.Sub(t.render)
		s.AfterRender = now.Sub(t.submit)
		s.FrameLock = t.locked.Sub(t.start)
		s.StateLock = t.state.Sub(t.locked)
		s.TextureWait = t.textureWait
	}
}

func (s *FrameStats) SkipTexture() {
	if frameTiming.Load() {
		s.TextureSkips++
	}
}
