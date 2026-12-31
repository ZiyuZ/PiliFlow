//go:build !release

package player

import "time"

// FrameStats is published alongside the one-second submission cadence.
// The duration of Frame includes lock waits, update, render and swap.
type FrameStats struct {
	GapAt        time.Time
	MaxWork      time.Duration
	WorkAt       time.Time
	TextureSkips int
}

func StartFrameTimer() time.Time { return time.Now() }

func (s *FrameStats) Record(start, now time.Time, longestGap bool) {
	if longestGap {
		s.GapAt = now
	}
	if work := now.Sub(start); work > s.MaxWork {
		s.MaxWork = work
		s.WorkAt = now
	}
}

func (s *FrameStats) SkipTexture() { s.TextureSkips++ }
