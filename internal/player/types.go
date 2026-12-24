// Package player defines PiliFlow's backend-agnostic playback contract.
//
// Business and UI code depend on Controller and MediaSource, never on a
// concrete engine. MockBackend implements the contract with an animated
// BGRA canvas for UI prototyping; a libmpv backend plugs into the same
// Backend and ui.VideoEngine interfaces later.
package player

import (
	"fmt"
	"time"
)

// MediaKind distinguishes on-demand videos from live streams.
type MediaKind uint8

const (
	// KindVOD is a seekable video with a known duration.
	KindVOD MediaKind = iota
	// KindLive is a live stream: it has no duration and cannot be sought.
	KindLive
)

func (k MediaKind) String() string {
	switch k {
	case KindVOD:
		return "vod"
	case KindLive:
		return "live"
	default:
		return fmt.Sprintf("kind(%d)", uint8(k))
	}
}

// MediaSource describes one piece of media handed to a Backend.
type MediaSource struct {
	ID          string
	Title       string
	Author      string
	Kind        MediaKind
	PathOrURL   string
	AudioURL    string            // separate DASH audio stream, when present
	Headers     map[string]string // Referer, User-Agent, Cookie, ...
	Duration    time.Duration
	StartAt     time.Duration
	AspectRatio float32 // 16.0/9.0, 9.0/16.0, 21.0/9.0, ...
}

// BackendStatus is the controller-level playback state shown in the UI.
type BackendStatus uint8

const (
	Idle BackendStatus = iota
	Loading
	Playing
	Paused
	Buffering
	Ended
	Error
)

func (s BackendStatus) String() string {
	switch s {
	case Idle:
		return "idle"
	case Loading:
		return "loading"
	case Playing:
		return "playing"
	case Paused:
		return "paused"
	case Buffering:
		return "buffering"
	case Ended:
		return "ended"
	case Error:
		return "error"
	default:
		return fmt.Sprintf("status(%d)", uint8(s))
	}
}

// VideoSize isolates layout changes from frame statistics.
type VideoSize struct{ Width, Height int }

// Diagnostics reports how the active backend is playing, for the
// developer diagnostics overlay.
type Diagnostics struct {
	BackendName   string // "mock", "libmpv", ...
	EngineVersion string // engine-reported version, when available
	RenderPath    string // "d3d11-shared", "bgra-fallback", "mock-canvas", ...
	HWDec         string // "d3d11va", "none", ...
	VideoCodec    string
	Width         int
	Height        int
	FPS           float64
	DroppedFrames int
	AudioOnly     bool
}
