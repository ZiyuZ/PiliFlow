//go:build windows && (amd64 || arm64)

package mpv

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"unsafe"

	"github.com/ZiyuZ/PiliFlow/internal/mediacache"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"golang.org/x/sys/windows"
)

// stream_cb.h: the cookie is an integer handle, never a Go pointer.
// No callback may invoke libmpv. Cancel may race a blocking read.
type streamInfo struct{ cookie, read, seek, size, close, cancel uintptr }

type cachedSource struct {
	video, audio string
	src          player.MediaSource
}

func (b *Backend) cachedSource(src player.MediaSource) player.MediaSource {
	base := fmt.Sprintf("piliflow://%d/", serial.Add(1))
	tracks := &cachedSource{base + "video.m4s", base + "audio.m4s", src}
	b.mu.Lock()
	b.tracks = tracks
	b.mu.Unlock()
	src.PathOrURL = tracks.video
	if src.AudioURL != "" {
		src.AudioURL = tracks.audio
	}
	return src
}

type mediaReader struct {
	*mediacache.Reader
	owner  *Backend
	source *cachedSource
	audio  bool
}

var readers sync.Map

func reader(cookie uintptr) *mediaReader {
	r, _ := readers.Load(cookie)
	return r.(*mediaReader)
}

var openStream = windows.NewCallback(func(id uintptr, uri *byte, info *streamInfo) uintptr {
	const failed = ^uintptr(12) // MPV_ERROR_LOADING_FAILED (-13)
	value, ok := callbacks.Load(id)
	if !ok {
		return failed
	}
	b := value.(*Backend)
	b.mu.Lock()
	t := b.tracks
	b.mu.Unlock()
	if t == nil {
		return failed
	}
	var raw string
	switch windows.BytePtrToString(uri) {
	case t.video:
		raw = t.src.PathOrURL
	case t.audio:
		raw = t.src.AudioURL
	}
	if raw == "" {
		return failed
	}
	cookie := uintptr(serial.Add(1))
	readers.Store(cookie, &mediaReader{t.src.Buffer.Open(context.Background(), raw, t.src.Headers), b, t, raw == t.src.AudioURL})
	*info = streamInfo{cookie, readStream, seekStream, sizeStream, closeStream, cancelStream}
	return 0
})

var readStream = windows.NewCallback(func(cookie uintptr, dst *byte, size uintptr) uintptr {
	r := reader(cookie)
	n, err := r.Read(unsafe.Slice(dst, size))
	if err == io.EOF {
		return 0
	}
	if err != nil {
		// A failed read can look like an early EOF to a demuxer. Let the
		// existing route recovery handle it, never advance to the next tab.
		if !errors.Is(err, context.Canceled) {
			b := r.owner
			b.mu.Lock()
			if b.tracks == r.source {
				b.failure = errors.New("音视频数据读取失败")
				if r.audio {
					b.failure = player.ErrAudioUnavailable
				}
			}
			b.mu.Unlock()
			b.notify()
		}
		return ^uintptr(0)
	}
	return uintptr(n)
})

var seekStream = windows.NewCallback(func(cookie, offset uintptr) uintptr {
	if int64(offset) < 0 {
		return ^uintptr(0)
	}
	reader(cookie).SetPosition(int64(offset))
	return offset
})

var sizeStream = windows.NewCallback(func(cookie uintptr) uintptr {
	if n := reader(cookie).Size(); n > 0 {
		return uintptr(n)
	}
	return ^uintptr(17) // MPV_ERROR_UNSUPPORTED until the first read
})

var cancelStream = windows.NewCallback(func(cookie uintptr) uintptr {
	if r, ok := readers.Load(cookie); ok {
		r.(*mediaReader).Cancel()
	}
	return 0
})

var closeStream = windows.NewCallback(func(cookie uintptr) uintptr {
	if r, ok := readers.LoadAndDelete(cookie); ok {
		r.(*mediaReader).Close()
	}
	return 0
})
