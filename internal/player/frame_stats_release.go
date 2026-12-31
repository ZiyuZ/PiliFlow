//go:build release

package player

import "time"

type FrameStats struct{}

type FrameTimer struct{}

func StartFrameTimer() FrameTimer                      { return FrameTimer{} }
func (*FrameTimer) BeginRender()                       {}
func (*FrameTimer) EndRender()                         {}
func (*FrameStats) Record(FrameTimer, time.Time, bool) {}
func (*FrameStats) SkipTexture()                       {}
