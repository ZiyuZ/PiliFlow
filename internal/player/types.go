// Package player defines PiliFlow's backend-agnostic playback contract.
//
// The application uses libmpv through Controller and MediaSource. Tests
// and UI prototypes can supply a MockBackend without loading a native engine.
package player

import (
	"fmt"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/mediacache"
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
	Buffer      *mediacache.Video // shared compressed tracks, independent of the player slot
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

// StutterKind classifies the current playback health for live and VOD streams.
type StutterKind uint8

const (
	StutterNone StutterKind = iota
	StutterNetwork
	StutterLocal
)

// Diagnostics reports how the active backend is playing, for the
// developer diagnostics overlay.
type Diagnostics struct {
	FrameStats
	BackendName          string // "mock", "libmpv", ...
	EngineVersion        string // engine-reported version, when available
	RenderPath           string // "d3d11-shared", "bgra-fallback", "mock-canvas", ...
	HWDec                string // "d3d11va", "none", ...
	VideoCodec           string
	Width                int
	Height               int
	RenderWidth          int
	RenderHeight         int
	FPS                  float64
	ActualFPS            float64
	RenderFPS            float64 // pictures submitted per wall-clock second
	MaxFrameGap          time.Duration
	DroppedFrames        int
	DecoderDroppedFrames int
	RecentDrops          int
	CacheDurationSec     float64
	CacheEndSec          float64 // absolute media timestamp of the buffered end
	CacheEOF             bool    // demuxer reached the end, playback may still be running
	CacheSpeedBps        int64
	CacheSpeedKnown      bool
	BufferingPct         int
	PausedForCache       bool
	Seeking              bool
	VideoBitrateBps      float64
	AudioOnly            bool
	VideoHidden          bool
}

// StutterDiagnosis separates network starvation from local decode/render drops.
func (d Diagnostics) StutterDiagnosis(live bool, status BackendStatus, rate float64) (StutterKind, string) {
	switch status {
	case Paused:
		return StutterNone, "已暂停"
	case Ended:
		return StutterNone, "播放结束"
	case Idle:
		return StutterNone, "未播放"
	case Error:
		return StutterNone, "播放出错"
	}
	if d.Seeking {
		return StutterNone, "正在跳转，等待恢复播放"
	}
	if d.PausedForCache {
		if d.BufferingPct > 0 && d.BufferingPct < 100 {
			return StutterNetwork, fmt.Sprintf("网络缓冲不足（%d%%）", d.BufferingPct)
		}
		return StutterNetwork, "网络缓冲不足"
	}
	if d.BufferingPct > 0 && d.BufferingPct < 100 {
		return StutterNetwork, fmt.Sprintf("网络缓冲中（%d%%）", d.BufferingPct)
	}
	if live && d.CacheDurationSec > 0 && d.CacheDurationSec < 0.6 && d.CacheSpeedBps > 0 && d.VideoBitrateBps > 0 && float64(d.CacheSpeedBps*8) < d.VideoBitrateBps*0.75 {
		return StutterNetwork, "视频下载速度较慢"
	}
	if status == Loading || status == Buffering {
		return StutterNone, "正在加载"
	}
	if d.AudioOnly || d.VideoHidden {
		return StutterNone, "仅音频播放"
	}
	if rate > 0 && rate < 1 {
		d.FPS *= rate
	}
	if d.RecentDrops >= 3 {
		return StutterLocal, "解码或渲染时出现掉帧"
	}
	if d.MaxFrameGap >= 100*time.Millisecond && d.FPS >= 20 && d.CacheDurationSec >= 1 {
		return StutterLocal, "画面更新间隔过长"
	}
	if d.FPS >= 15 && d.ActualFPS > 0 && d.ActualFPS < d.FPS*0.80 && (!live || d.CacheDurationSec >= 1.0) {
		return StutterLocal, "渲染帧率偏低"
	}
	return StutterNone, "正常"
}
