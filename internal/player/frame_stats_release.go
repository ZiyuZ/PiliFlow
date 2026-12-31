//go:build release

package player

import "time"

type FrameStats struct{}

func StartFrameTimer() time.Time                      { return time.Time{} }
func (*FrameStats) Record(time.Time, time.Time, bool) {}
func (*FrameStats) SkipTexture()                      {}
