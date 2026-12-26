package player

import (
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

// HybridBackend routes real media (non-empty PathOrURL) to a lazily created
// real backend (such as libmpv) while keeping MockBackend for simulated
// catalog cards that have no underlying file or stream.
type HybridBackend struct {
	mock                  Backend
	realFactory           func() (Backend, error)
	real                  Backend
	initErr               error
	nativeOnly, simulated bool

	active        Backend
	audioOnly     bool
	videoHidden   bool
	viewW, viewH  int
	hwdec         string
	renderQuality string
	eng           *hybridEngine
}

var ErrEngineUnavailable = errors.New("播放引擎初始化失败")

// NewNativeBackend rejects missing sources and never plays simulated media.
func NewNativeBackend(factory func() (Backend, error)) *HybridBackend {
	h := NewHybridBackend(nil, factory)
	h.nativeOnly = true
	return h
}

// NewHybridBackend creates a backend that delegates mock sources to mock and
// real local/network media to realFactory (created lazily on first real load).
func NewHybridBackend(mock Backend, realFactory func() (Backend, error)) *HybridBackend {
	if mock == nil {
		mock = NewMockBackend()
	}
	h := &HybridBackend{
		mock:        mock,
		realFactory: realFactory,
		active:      mock,
	}
	h.eng = &hybridEngine{
		h:      h,
		volume: 1,
		rate:   1,
	}
	return h
}

func (h *HybridBackend) Engine() ui.VideoEngine { return h.eng }

func (h *HybridBackend) ensureReal() Backend {
	if h.real != nil {
		return h.real
	}
	if h.initErr != nil || h.realFactory == nil {
		return nil
	}
	b, err := h.realFactory()
	return h.installReal(b, err)
}

func (h *HybridBackend) installReal(b Backend, err error) Backend {
	if err != nil || b == nil {
		h.initErr = ErrEngineUnavailable
		if err != nil {
			h.initErr = fmt.Errorf("%w · %v", ErrEngineUnavailable, err)
		}
		log.Printf("player: %v", h.initErr)
		return nil
	}
	h.initErr = nil
	h.real = b
	if h.hwdec != "" {
		if setter, ok := b.(hwdecSetter); ok {
			if err := setter.SetHWDec(h.hwdec); err != nil {
				log.Printf("player: applying hardware decode mode %q: %v", h.hwdec, err)
			}
		}
	}
	if h.renderQuality != "" {
		if setter, ok := b.(renderQualitySetter); ok {
			if err := setter.SetRenderQuality(h.renderQuality); err != nil {
				log.Printf("player: applying render quality %q: %v", h.renderQuality, err)
			}
		}
	}
	if h.viewW > 0 && h.viewH > 0 {
		if setter, ok := b.(viewportSetter); ok {
			setter.SetRenderViewport(h.viewW, h.viewH)
		}
	}
	if setter, ok := b.(videoVisibilitySetter); ok {
		setter.SetVideoHidden(h.videoHidden)
	}
	return b
}

func (h *HybridBackend) Load(src MediaSource) error {
	target := h.mock
	if src.PathOrURL != "" {
		target = h.ensureReal()
		if target == nil {
			if h.initErr != nil {
				return h.initErr
			}
			return ErrEngineUnavailable
		}
	} else if h.nativeOnly {
		return errors.New("缺少可播放的视频地址")
	}
	h.simulated = src.PathOrURL == ""
	if h.active != target {
		h.active.Engine().SetWake(nil)
		if obs, ok := h.active.Engine().(frameObserver); ok {
			obs.SetOnFrame(nil)
		}
		h.active.Stop()
		h.active = target
		h.eng.syncChild(target.Engine())
	}
	target.SetAudioOnly(h.audioOnly)
	err := target.Load(src)
	h.eng.fireWake()
	return err
}

func (h *HybridBackend) Stop() {
	h.active.Stop()
	h.simulated = false
	h.eng.fireWake()
}

func (h *HybridBackend) SetAudioOnly(on bool) {
	h.audioOnly = on
	h.active.SetAudioOnly(on)
}

// SetHWDec remembers the desired hardware decoding mode and forwards it to
// the real backend once it has been created.
func (h *HybridBackend) SetHWDec(mode string) error {
	h.hwdec = mode
	if h.real == nil {
		return nil
	}
	if setter, ok := h.real.(hwdecSetter); ok {
		return setter.SetHWDec(mode)
	}
	return nil
}

// SetRenderQuality remembers the desired rendering quality preset and forwards
// it to the real backend once initialized.
func (h *HybridBackend) SetRenderQuality(mode string) error {
	h.renderQuality = mode
	if h.real == nil {
		return nil
	}
	if setter, ok := h.real.(renderQualitySetter); ok {
		return setter.SetRenderQuality(mode)
	}
	return nil
}

// SetRenderViewport remembers the viewport pixel size and forwards it to the
// real backend once initialized.
func (h *HybridBackend) SetRenderViewport(w, hgt int) {
	h.viewW, h.viewH = w, hgt
	if h.real == nil {
		return
	}
	if setter, ok := h.real.(viewportSetter); ok {
		setter.SetRenderViewport(w, hgt)
	}
}

// SetVideoHidden remembers visibility and forwards it to the active/real backend.
func (h *HybridBackend) SetVideoHidden(hidden bool) {
	h.videoHidden = hidden
	if h.real != nil {
		if setter, ok := h.real.(videoVisibilitySetter); ok {
			setter.SetVideoHidden(hidden)
		}
	}
}

func (h *HybridBackend) Diagnostics() Diagnostics {
	if h.active == h.mock && !h.simulated {
		return Diagnostics{}
	}
	return h.active.Diagnostics()
}

// Screenshot forwards to the backend currently handling playback.
func (h *HybridBackend) Screenshot(path string) error {
	if s, ok := h.active.(screenshotter); ok {
		return s.Screenshot(path)
	}
	return errors.New("player: screenshot unsupported")
}

func (h *HybridBackend) Close() error {
	var firstErr error
	if h.real != nil {
		if err := h.real.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
		h.real = nil
	}
	if h.mock != nil {
		if err := h.mock.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

type hybridEngine struct {
	h       *HybridBackend
	wakeMu  sync.Mutex
	wake    func()
	onFrame func()

	loop   bool
	rate   float64
	volume float64
	muted  bool
}

var (
	_ ui.VideoEngine = (*hybridEngine)(nil)
	_ frameObserver  = (*hybridEngine)(nil)
)

func (e *hybridEngine) cur() ui.VideoEngine { return e.h.active.Engine() }

func (e *hybridEngine) syncChild(child ui.VideoEngine) {
	e.wakeMu.Lock()
	wake := e.wake
	onFrame := e.onFrame
	e.wakeMu.Unlock()

	child.SetWake(wake)
	if obs, ok := child.(frameObserver); ok {
		obs.SetOnFrame(onFrame)
	}
	child.SetLoop(e.loop)
	child.SetRate(e.rate)
	child.SetVolume(e.volume)
	child.SetMuted(e.muted)
}

func (e *hybridEngine) fireWake() {
	e.wakeMu.Lock()
	wake := e.wake
	e.wakeMu.Unlock()
	if wake != nil {
		wake()
	}
}

func (e *hybridEngine) SetWake(wake func()) {
	e.wakeMu.Lock()
	e.wake = wake
	e.wakeMu.Unlock()
	e.cur().SetWake(wake)
}

func (e *hybridEngine) SetOnFrame(fn func()) {
	e.wakeMu.Lock()
	e.onFrame = fn
	e.wakeMu.Unlock()
	if obs, ok := e.cur().(frameObserver); ok {
		obs.SetOnFrame(fn)
	}
}

func (e *hybridEngine) Frame(t time.Time) (ui.VideoPicture, bool, bool) { return e.cur().Frame(t) }
func (e *hybridEngine) Interval() time.Duration                         { return e.cur().Interval() }
func (e *hybridEngine) State() (ui.VideoState, error)                   { return e.cur().State() }
func (e *hybridEngine) Size() (int, int)                                { return e.cur().Size() }
func (e *hybridEngine) Duration() time.Duration                         { return e.cur().Duration() }
func (e *hybridEngine) Position() time.Duration                         { return e.cur().Position() }
func (e *hybridEngine) Play()                                           { e.cur().Play() }
func (e *hybridEngine) Pause()                                          { e.cur().Pause() }
func (e *hybridEngine) Seek(d time.Duration)                            { e.cur().Seek(d) }
func (e *hybridEngine) SetLoop(on bool)                                 { e.loop = on; e.cur().SetLoop(on) }
func (e *hybridEngine) SetRate(r float64)                               { e.rate = r; e.cur().SetRate(r) }
func (e *hybridEngine) SetVolume(v float64)                             { e.volume = v; e.cur().SetVolume(v) }
func (e *hybridEngine) SetMuted(on bool)                                { e.muted = on; e.cur().SetMuted(on) }
func (e *hybridEngine) Close() error                                    { return e.h.Close() }
