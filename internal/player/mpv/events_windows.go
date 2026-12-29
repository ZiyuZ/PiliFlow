//go:build windows && (amd64 || arm64)

package mpv

import (
	"time"
	"unsafe"

	"github.com/ZiyuZ/PiliFlow/internal/player"
	"golang.org/x/sys/windows"
)

const (
	formatString = 1
	formatFlag   = 3
	formatInt    = 4
	formatDouble = 5
	formatNode   = 6
	formatMap    = 8
)

var properties = []struct {
	name   string
	format int32
	wake   bool
}{
	{"time-pos", formatDouble, true},
	{"duration", formatDouble, true},
	{"paused-for-cache", formatFlag, true},
	{"eof-reached", formatFlag, true},
	{"width", formatInt, true},
	{"height", formatInt, true},
	{"container-fps", formatDouble, false},
	{"estimated-vf-fps", formatDouble, false},
	{"frame-drop-count", formatInt, false},
	{"decoder-frame-drop-count", formatInt, false},
	{"demuxer-cache-state", formatNode, false},
	{"cache-speed", formatInt, false},
	{"cache-buffering-state", formatInt, true},
	{"video-bitrate", formatDouble, false},
	{"video-codec", formatString, true},
	{"hwdec-current", formatString, true},
	{"current-ao", formatString, false},
}

const audioRetryDelay = 400 * time.Millisecond

type audioRoute struct {
	initialized bool // first device list is a baseline, shared across loads
	changed     bool // reconnect once on resume, including a warm background tab
	missing     bool // mpv kept the audio track on its null output
	retryAt     time.Time
}

type propertyEvent struct {
	name   *byte
	format int32
	data   unsafe.Pointer
}

// Copy values before wait_event invalidates the event's native memory.
func (b *Backend) events() {
	defer close(b.done)
	timeout := -1.0
	for !b.closing.Load() {
		e := b.lib.wait(b.handle, timeout)
		if e.id == 1 {
			return
		}
		b.eventMu.Lock()
		// mpv can report FILE_LOADED even when opening audio-files failed.
		// Track selection is complete here, including for paused preloads.
		// Keep the native query outside mu so it cannot block frame readers.
		missingAudio := false
		if e.id == 8 && b.expectAudio {
			var id int64
			missingAudio = b.lib.get(b.handle, "current-tracks/audio/id", formatInt, unsafe.Pointer(&id)) < 0 || id <= 0
		}
		b.mu.Lock()
		wake := b.applyEvent(e)
		missingAudio = missingAudio && b.active && b.started && b.failure == nil
		if missingAudio {
			b.failure = player.ErrAudioUnavailable
		}
		timeout = b.nextAudioRetry()
		b.mu.Unlock()
		if missingAudio {
			_ = b.property("pause", "yes")
		}
		b.eventMu.Unlock()
		if wake {
			b.notify()
		}
	}
}

// Coalesce device changes and a missing output into one delayed attempt.
func (b *Backend) nextAudioRetry() float64 {
	if !b.audioRoute.retryAt.IsZero() {
		if remaining := time.Until(b.audioRoute.retryAt); remaining > 0 {
			return remaining.Seconds()
		}
		b.audioRoute.retryAt = time.Time{}
		if b.active && b.started && b.loaded && !b.paused && b.audioRoute.missing && !b.closing.Load() {
			b.reloadAudioOutput()
		}
	}
	return -1
}

// START_FILE and END_FILE carry an entry ID. Other events belong to the
// interval between them. Never count starts: replaced loads may never start.
func (b *Backend) applyEvent(e *event) bool {
	if e.id == 22 && e.user == 0 { // audio-device-list
		if b.audioRoute.initialized && b.active && b.started {
			b.audioRoute.changed = b.paused
			b.audioRoute.retryAt = time.Now().Add(audioRetryDelay)
		}
		b.audioRoute.initialized = true
		return false
	}
	if !b.active {
		return false
	}
	if e.id == 6 {
		b.started = e.data != nil && *(*int64)(e.data) == b.entryID
		return false
	}
	if !b.started {
		return false
	}
	shouldWake := true
	switch e.id {
	case 7: // END_FILE
		end := (*endFile)(e.data)
		if end == nil || end.playlistID != b.entryID {
			return false
		}
		b.started = false
		b.diag.Seeking = false
		if end.reason == 4 {
			b.failure = b.lib.check("playback", end.code)
		} else if end.reason == 0 {
			b.ended = true
		}
	case 8: // FILE_LOADED
		b.loaded = true
	case 20: // SEEK: decoding the target frame need not trigger paused-for-cache.
		if b.loaded && !b.live {
			b.diag.Seeking = true
			b.resetCadence()
		}
	case 21: // PLAYBACK_RESTART, including a seek while paused
		b.diag.Seeking = false
	case 22: // PROPERTY_CHANGE
		shouldWake = false
		if e.user > 0 && e.user <= uint64(len(properties)) {
			p := (*propertyEvent)(e.data)
			prop := properties[e.user-1]
			if prop.name == "eof-reached" && !b.loaded {
				return false
			}
			if prop.name == "demuxer-cache-state" {
				var state *node
				if p.format == formatNode {
					state = (*node)(p.data)
				}
				end, duration, eof := cacheState(state)
				changed := eof != b.diag.CacheEOF || b.paused && (end != b.diag.CacheEndSec || duration != b.diag.CacheDurationSec)
				b.diag.CacheEndSec, b.diag.CacheDurationSec, b.diag.CacheEOF = end, duration, eof
				return changed
			}
			if prop.name == "cache-speed" {
				// While stalled there may be no frame or position events to refresh the HUD.
				b.diag.CacheSpeedKnown = p.format == prop.format && p.data != nil
				b.diag.CacheSpeedBps = 0
				if b.diag.CacheSpeedKnown {
					b.diag.CacheSpeedBps = *(*int64)(p.data)
				}
				return b.buffering || b.diag.Seeking || !b.loaded || !b.hasFrame && !b.diag.AudioOnly
			}
			if p.format == prop.format && p.data != nil {
				b.changed(prop.name, p.data)
				shouldWake = prop.wake
				if prop.name == "time-pos" && !b.paused && !b.cadence.last.IsZero() && time.Since(b.cadence.last) < 50*time.Millisecond {
					// The render notification samples position too. Keep time
					// updates for audio-only playback and stalls.
					shouldWake = false
				}
			}
		}
	}
	return shouldWake
}

// Read the current demuxer range as one snapshot. "eof-cached" can refer
// to a different range after seeking, whereas "eof" belongs to the reader.
func cacheState(state *node) (end, duration float64, eof bool) {
	if state == nil || state.format != formatMap || state.value == nil {
		return
	}
	list := (*nodeList)(state.value)
	keys := unsafe.Slice(list.keys, list.count)
	values := unsafe.Slice(list.values, list.count)
	for i, key := range keys {
		v := &values[i]
		switch v.format {
		case formatDouble:
			switch windows.BytePtrToString(key) {
			case "cache-end":
				end = *(*float64)(unsafe.Pointer(&v.value))
			case "cache-duration":
				duration = *(*float64)(unsafe.Pointer(&v.value))
			}
		case formatFlag:
			if windows.BytePtrToString(key) == "eof" {
				eof = *(*int32)(unsafe.Pointer(&v.value)) != 0
			}
		}
	}
	return
}

func (b *Backend) changed(k string, p unsafe.Pointer) {
	switch k {
	case "time-pos":
		b.pos = time.Duration(*(*float64)(p) * float64(time.Second))
	case "duration":
		b.duration = time.Duration(*(*float64)(p) * float64(time.Second))
	case "paused-for-cache":
		v := *(*int32)(p) != 0
		b.buffering = v
		if v {
			b.resetCadence()
		}
		b.diag.PausedForCache = v
	case "eof-reached":
		b.ended = *(*int32)(p) != 0
		if b.ended {
			b.diag.Seeking = false
		}
	case "width":
		b.diag.Width = int(*(*int64)(p))
	case "height":
		b.diag.Height = int(*(*int64)(p))
	case "container-fps":
		b.diag.FPS = *(*float64)(p)
	case "estimated-vf-fps":
		b.diag.ActualFPS = *(*float64)(p)
	case "frame-drop-count":
		b.diag.DroppedFrames = int(*(*int64)(p))
	case "decoder-frame-drop-count":
		b.diag.DecoderDroppedFrames = int(*(*int64)(p))
	case "cache-buffering-state":
		b.diag.BufferingPct = int(*(*int64)(p))
	case "video-bitrate":
		b.diag.VideoBitrateBps = *(*float64)(p)
	case "video-codec":
		b.diag.VideoCodec = windows.BytePtrToString(*(**byte)(p))
	case "hwdec-current":
		b.diag.HWDec = windows.BytePtrToString(*(**byte)(p))
	case "current-ao":
		// Autoplay can resume before mpv opens its output. In that case
		// Play couldn't see the null device and no hotplug event is needed.
		missing := windows.BytePtrToString(*(**byte)(p)) == "null"
		if missing && !b.audioRoute.missing && !b.paused {
			b.audioRoute.retryAt = time.Now().Add(audioRetryDelay)
		}
		b.audioRoute.missing = missing
	}
}
