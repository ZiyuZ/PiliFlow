//go:build windows && (amd64 || arm64)

package mpv

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	formatString = 1
	formatFlag   = 3
	formatInt    = 4
	formatDouble = 5
)

var properties = []struct {
	name   string
	format int32
}{
	{"time-pos", formatDouble}, {"duration", formatDouble}, {"paused-for-cache", formatFlag},
	{"eof-reached", formatFlag}, {"width", formatInt}, {"height", formatInt},
	{"container-fps", formatDouble}, {"frame-drop-count", formatInt},
	{"video-codec", formatString}, {"hwdec-current", formatString},
}

type propertyEvent struct {
	name   *byte
	format int32
	data   unsafe.Pointer
}

// Copy values before wait_event invalidates the event's native memory.
func (b *Backend) events() {
	defer close(b.done)
	for !b.closing.Load() {
		e := b.lib.wait(b.handle, -1)
		if e.id == 1 {
			return
		}
		b.mu.Lock()
		if !b.active {
			b.mu.Unlock()
			continue
		}
		switch e.id {
		case 7: // END_FILE
			end := (*endFile)(e.data)
			if end.reason == 4 {
				b.failure = b.lib.check("playback", end.code)
			} else if end.reason == 0 {
				b.ended = true
			}
		case 8: // FILE_LOADED
			b.loaded = true
		case 22: // PROPERTY_CHANGE
			if e.user > 0 && e.user <= uint64(len(properties)) {
				p := (*propertyEvent)(e.data)
				prop := properties[e.user-1]
				if p.format == prop.format && p.data != nil {
					b.changed(prop.name, p.data)
				}
			}
		}
		b.mu.Unlock()
		b.notify()
	}
}

func (b *Backend) changed(k string, p unsafe.Pointer) {
	switch k {
	case "time-pos":
		b.pos = time.Duration(*(*float64)(p) * float64(time.Second))
	case "duration":
		b.duration = time.Duration(*(*float64)(p) * float64(time.Second))
	case "paused-for-cache":
		b.buffering = *(*int32)(p) != 0
	case "eof-reached":
		b.ended = *(*int32)(p) != 0
	case "width":
		b.diag.Width = int(*(*int64)(p))
	case "height":
		b.diag.Height = int(*(*int64)(p))
	case "container-fps":
		b.diag.FPS = *(*float64)(p)
	case "frame-drop-count":
		b.diag.DroppedFrames = int(*(*int64)(p))
	case "video-codec":
		b.diag.VideoCodec = windows.BytePtrToString(*(**byte)(p))
	case "hwdec-current":
		b.diag.HWDec = windows.BytePtrToString(*(**byte)(p))
	}
}
