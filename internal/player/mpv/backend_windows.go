//go:build windows && (amd64 || arm64)

package mpv

import (
	"errors"
	"log"
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"
)

var _ player.Backend = (*Backend)(nil)

// One permanent callback trampoline for all players. Never retain Go pointers
// in libmpv or call back into mpv from its render notification.
var (
	callbacks      sync.Map
	serial         atomic.Uint64
	updateCallback = windows.NewCallback(func(id uintptr) uintptr {
		if v, ok := callbacks.Load(id); ok {
			v.(*Backend).notify()
		}
		return 0
	})
)

type Backend struct {
	lib                *library
	handle, render, id uintptr
	gpu                *device
	pixels             []byte
	picture            ui.VideoPicture
	hasFrame           bool
	onFrame            func()
	closeOnce          sync.Once
	done               chan struct{}
	closing            atomic.Bool
	closeErr           error
	defaultAgent       string

	mu                                     sync.Mutex
	wake                                   func()
	diag                                   player.Diagnostics
	pos, duration                          time.Duration
	live, loaded, buffering, ended, active bool
	failure                                error
}

func New(cfg Config) (*Backend, error) {
	l, err := openLibrary(cfg.LibraryPath)
	if err != nil {
		return nil, err
	}
	b := &Backend{lib: l, id: uintptr(serial.Add(1)), diag: player.Diagnostics{BackendName: "libmpv", HWDec: "none"}}
	ok := false
	defer func() {
		if !ok {
			b.Close()
		}
	}()
	b.handle = l.create()
	if b.handle == 0 {
		return nil, errors.New("mpv_create failed")
	}
	if cfg.HWDec == "" {
		cfg.HWDec = "d3d11va,auto"
	}
	for k, v := range map[string]string{
		"vo": "libmpv", "hwdec": cfg.HWDec, "hwdec-codecs": "all", "keep-open": "yes", "idle": "yes",
		"audio-pitch-correction": "yes", "ytdl": "no", "osc": "no", "osd-level": "0",
		"input-default-bindings": "no", "input-vo-keyboard": "no", "pause": "yes",
	} {
		if err := l.check(k, l.option(b.handle, k, v)); err != nil {
			return nil, err
		}
	}
	if err := l.check("initialize", l.initialize(b.handle)); err != nil {
		return nil, err
	}
	if agent := l.getString(b.handle, "user-agent"); agent != nil {
		b.defaultAgent = windows.BytePtrToString(agent)
		l.free(agent)
	}
	callbacks.Store(b.id, b)
	b.gpu, err = newDevice()
	if err == nil {
		err = b.createRenderer("d3d11")
	}
	if err != nil {
		log.Printf("mpv: D3D11 unavailable (%v), using software BGRA", err)
		if b.gpu != nil {
			b.gpu.close()
			b.gpu = nil
		}
		if err = b.createRenderer("sw"); err != nil {
			return nil, err
		}
		if err = b.property("hwdec", "no"); err != nil {
			return nil, err
		}
	}
	for i, p := range properties {
		if err := l.check(p.name, l.observe(b.handle, uint64(i+1), p.name, p.format)); err != nil {
			return nil, err
		}
	}
	b.done = make(chan struct{})
	go b.events()
	ok = true
	return b, nil
}

func (b *Backend) Engine() ui.VideoEngine { return b }

func (b *Backend) SetOnFrame(f func()) { b.onFrame = f }

func (b *Backend) SetWake(f func()) {
	b.mu.Lock()
	b.wake = f
	active := b.active
	b.mu.Unlock()
	// A paused first frame may already be waiting before the window attaches.
	if active && f != nil {
		f()
	}
}

func (b *Backend) notify() {
	b.mu.Lock()
	wake := b.wake
	b.mu.Unlock()
	if wake != nil {
		wake()
	}
}

func (b *Backend) Interval() time.Duration { return 0 }

func (b *Backend) Diagnostics() player.Diagnostics {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.diag
}

func (b *Backend) Size() (int, int) { d := b.Diagnostics(); return dimensions(d.Width, d.Height) }

func (b *Backend) Position() time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.pos
}

func (b *Backend) Duration() time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.live {
		return 0
	}
	return b.duration
}

func (b *Backend) State() (ui.VideoState, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case b.failure != nil:
		return ui.VideoFailed, b.failure
	case b.ended:
		return ui.VideoEnded, nil
	case b.buffering:
		return ui.VideoBuffering, nil
	case b.loaded && (b.hasFrame || b.diag.AudioOnly):
		return ui.VideoReady, nil
	default:
		return ui.VideoLoading, nil
	}
}

func (b *Backend) property(k, v string) error { return b.lib.check(k, b.lib.setString(b.handle, k, v)) }

func (b *Backend) fail(err error) {
	if err != nil {
		b.mu.Lock()
		b.failure = err
		b.mu.Unlock()
		b.notify()
	}
}

func (b *Backend) Play() { b.fail(b.property("pause", "no")) }

func (b *Backend) Pause() { b.fail(b.property("pause", "yes")) }

func (b *Backend) SetMuted(v bool) {
	b.fail(b.property("mute", map[bool]string{true: "yes", false: "no"}[v]))
}

func (b *Backend) SetLoop(v bool) {
	b.fail(b.property("loop-file", map[bool]string{true: "inf", false: "no"}[v]))
}

func number(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func (b *Backend) SetRate(v float64) {
	if v <= 0 {
		v = 1
	}
	b.fail(b.property("speed", number(v)))
}

func (b *Backend) SetVolume(v float64) {
	b.fail(b.property("volume", number(math.Round(min(1, max(0, v))*10000)/100)))
}

func (b *Backend) Seek(t time.Duration) {
	b.mu.Lock()
	if !b.active || b.live {
		b.mu.Unlock()
		return
	}
	b.pos = max(0, t)
	b.ended = false
	loaded, pos := b.loaded, b.pos
	b.mu.Unlock()
	if loaded {
		b.fail(b.command("seek", number(pos.Seconds()), "absolute+exact"))
	} else {
		b.fail(b.property("start", number(pos.Seconds())))
	}
}

func (b *Backend) SetAudioOnly(v bool) {
	if b.Diagnostics().AudioOnly == v {
		return
	}
	if err := b.property("vid", map[bool]string{true: "no", false: "auto"}[v]); err != nil {
		b.fail(err)
		return
	}
	b.mu.Lock()
	b.diag.AudioOnly = v
	b.hasFrame = false
	b.mu.Unlock()
	b.notify()
}

// Pass lists as mpv_node arrays so commas in cookies and path separators in
// signed URLs are literal. An empty array clears the previous source's list.
type node struct {
	value  unsafe.Pointer
	format int32
}
type nodeList struct {
	count  int32
	values *node
	keys   **byte
}

func (b *Backend) setList(name string, values []string) error {
	nodes := make([]node, len(values))
	for i, s := range values {
		p, err := windows.BytePtrFromString(s)
		if err != nil {
			return err
		}
		nodes[i] = node{unsafe.Pointer(p), 1}
	}
	list := nodeList{count: int32(len(nodes)), values: unsafe.SliceData(nodes)}
	n := node{unsafe.Pointer(&list), 7}
	return b.lib.check(name, b.lib.set(b.handle, name, 6, unsafe.Pointer(&n)))
}

func (b *Backend) Load(src player.MediaSource) error {
	if b.closing.Load() {
		return errors.New("mpv closed")
	}
	b.Stop()
	if src.PathOrURL == "" {
		return errors.New("mpv: empty media path")
	}
	var fields, audio []string
	agent, referrer := b.defaultAgent, ""
	for k, v := range src.Headers {
		if k == "" || strings.ContainsAny(k, ": \t") || strings.ContainsAny(k+v, "\r\n\x00") {
			return errors.New("mpv: invalid HTTP header")
		}
		switch strings.ToLower(k) {
		case "user-agent":
			agent = v
		case "referer", "referrer":
			referrer = v
		default:
			fields = append(fields, k+": "+v)
		}
	}
	if src.AudioURL != "" {
		audio = append(audio, src.AudioURL)
	}
	if err := b.property("user-agent", agent); err != nil {
		return err
	}
	if err := b.property("referrer", referrer); err != nil {
		return err
	}
	if err := b.setList("http-header-fields", fields); err != nil {
		return err
	}
	if err := b.setList("audio-files", audio); err != nil {
		return err
	}
	if err := b.property("pause", "yes"); err != nil {
		return err
	}
	start := "none"
	if src.StartAt > 0 && src.Kind != player.KindLive {
		start = number(src.StartAt.Seconds())
	}
	if err := b.property("start", start); err != nil {
		return err
	}
	b.mu.Lock()
	b.active = true
	b.live = src.Kind == player.KindLive
	b.pos, b.duration = src.StartAt, src.Duration
	b.mu.Unlock()
	err := b.command("loadfile", src.PathOrURL, "replace")
	b.fail(err)
	return err
}

func (b *Backend) Stop() {
	if b.closing.Load() {
		return
	}
	b.mu.Lock()
	active := b.active
	b.active, b.loaded, b.buffering, b.ended, b.hasFrame = false, false, false, false, false
	b.pos, b.duration, b.failure = 0, 0, nil
	b.diag = player.Diagnostics{BackendName: "libmpv", RenderPath: b.diag.RenderPath, AudioOnly: b.diag.AudioOnly, HWDec: "none"}
	b.mu.Unlock()
	if active {
		b.fail(b.command("stop"))
	}
}

func (b *Backend) Close() error {
	b.closeOnce.Do(func() {
		b.closing.Store(true)
		b.SetWake(nil)
		callbacks.Delete(b.id)
		if b.done != nil {
			b.lib.wakeup(b.handle)
			<-b.done
		}
		b.freeRenderer()
		if b.handle != 0 {
			b.lib.terminate(b.handle)
			b.handle = 0
		}
		if b.gpu != nil {
			b.gpu.close()
			b.gpu = nil
		}
		b.picture = ui.VideoPicture{}
		b.pixels = nil
		b.onFrame = nil
		b.closeErr = windows.FreeLibrary(b.lib.dll)
	})
	return b.closeErr
}
