package player

import (
	"errors"
	"fmt"
	"log"
	"slices"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	defaultPoolSlots = 3
	minPoolSlots     = 1
	maxPoolSlots     = 5
)

type poolSlot struct {
	key     string
	backend Backend // nil while a native engine is being created
	reuse   Backend // detached LRU engine awaiting a worker-side stop
	initErr error
	loaded  bool
	src     MediaSource
}

// PoolBackend keeps up to maxSlots loaded playback backends alive and
// switches between them by key using an LRU eviction policy. A single
// stable poolEngine is handed to ui.VideoPlayer and delegates to whichever
// slot is currently active, so switching warm tabs never recreates the
// player or re-buffers media.
type PoolBackend struct {
	tuning       Tuning
	detached     bool
	maxSlots     int
	factory      func() Backend
	native       func(RenderOptions) (Backend, error)
	slots        []*poolSlot // MRU first
	active       *poolSlot
	closing      sync.WaitGroup
	audioOnly    bool
	videoHidden  bool
	viewW, viewH int
	opts         RenderOptions
	eng          *poolEngine
}

var (
	_ Backend               = (*PoolBackend)(nil)
	_ hwdecSetter           = (*PoolBackend)(nil)
	_ renderQualitySetter   = (*PoolBackend)(nil)
	_ screenshotter         = (*PoolBackend)(nil)
	_ viewportSetter        = (*PoolBackend)(nil)
	_ videoVisibilitySetter = (*PoolBackend)(nil)
)

var ErrEngineUnavailable = errors.New("播放引擎初始化失败")

type RenderOptions struct {
	HWDec         string
	RenderQuality string
	Preview       bool // silent, short-lived cover playback outside the tab pool
}

// PreviewFactory snapshots the constructor so the worker never touches the pool.
func (c *Controller) PreviewFactory() func() (Backend, error) {
	p, ok := c.backend.(*PoolBackend)
	if !ok || c.closed || p.native == nil {
		return nil
	}
	create := p.native
	return func() (Backend, error) { return create(RenderOptions{Preview: true}) }
}

// NewNativePool reserves slots immediately. ColdSlot and Preloader build their
// native engines off the UI thread, using the preferences at request time.
func NewNativePool(factory func(RenderOptions) (Backend, error)) *PoolBackend {
	p := &PoolBackend{maxSlots: defaultPoolSlots, native: factory}
	p.eng = &poolEngine{p: p, volume: 1, rate: 1}
	return p
}

// NewPoolBackend is for inexpensive, synchronously created engines.
func NewPoolBackend(maxSlots int, factory func() Backend) *PoolBackend {
	p := NewNativePool(nil)
	if maxSlots > 0 {
		p.maxSlots = clampPoolSlots(maxSlots)
	}
	if factory == nil {
		factory = func() Backend { return NewMockBackend() }
	}
	p.factory = factory
	return p
}

func clampPoolSlots(n int) int {
	return min(max(n, minPoolSlots), maxPoolSlots)
}

func (p *PoolBackend) Engine() ui.VideoEngine { return p.eng }

// Only update options changed while the worker was creating this engine.
// Slots already in the pool receive changes directly from the setters.
func (p *PoolBackend) configure(b Backend, previous RenderOptions) {
	if setter, ok := b.(hwdecSetter); ok && p.opts.HWDec != previous.HWDec {
		if err := setter.SetHWDec(p.opts.HWDec); err != nil {
			log.Printf("player: applying hardware decode mode %q: %v", p.opts.HWDec, err)
		}
	}
	if setter, ok := b.(renderQualitySetter); ok && p.opts.RenderQuality != previous.RenderQuality {
		if err := setter.SetRenderQuality(p.opts.RenderQuality); err != nil {
			log.Printf("player: applying render quality %q: %v", p.opts.RenderQuality, err)
		}
	}
}

func (p *PoolBackend) detach(s *poolSlot) {
	if s == nil || s.backend == nil {
		return
	}
	if setter, ok := s.backend.(videoVisibilitySetter); ok {
		setter.SetVideoHidden(true)
	}
	eng := s.backend.Engine()
	eng.SetWake(nil)
	if obs, ok := eng.(frameObserver); ok {
		obs.SetOnFrame(nil)
	}
}

// Activate leaves the active slot at index zero. The opposite end is
// therefore always safe to reclaim, even when the budget is one.
func (p *PoolBackend) Activate(key string) bool {
	var target *poolSlot
	for _, s := range p.slots {
		if key != "" && s.key == key && s.loaded {
			target = s
			break
		}
	}
	if target != nil && target == p.active {
		return true
	}
	if p.active != nil && p.active.backend != nil {
		p.active.backend.Engine().Pause()
		p.detach(p.active)
	}
	if target == nil {
		target = p.reserve(key)
	}
	i := slices.Index(p.slots, target)
	copy(p.slots[1:i+1], p.slots[:i])
	p.slots[0] = target
	p.active = target
	p.eng.republish = target.loaded
	p.attach(target)
	p.eng.fireWake()
	return target.loaded
}

func (p *PoolBackend) reserve(key string) *poolSlot {
	var slot *poolSlot
	for _, s := range p.slots {
		if !s.loaded {
			slot = s
			break
		}
	}
	if slot == nil && key == "" {
		slot = p.active
	}
	if slot == nil {
		if len(p.slots) == p.maxSlots {
			slot = p.slots[len(p.slots)-1]
		} else {
			slot = &poolSlot{}
			if p.factory != nil {
				slot.backend = p.factory()
				p.configure(slot.backend, RenderOptions{})
			}
			p.slots = append(p.slots, slot)
		}
	}
	if slot.loaded && p.native != nil {
		// Stop can wait for the old demuxer. Reuse the native instance on
		// the same worker that would otherwise construct a new one.
		slot.reuse, slot.backend = slot.backend, nil
	} else if slot.loaded {
		slot.backend.Stop()
	}
	*slot = poolSlot{key: key, backend: slot.backend, reuse: slot.reuse}
	return slot
}

// ColdSlot hands the worker an immutable factory and returns an installer
// for the UI thread. A dropped or reassigned reservation rejects late results.
func (c *Controller) ColdSlot() (func() (Backend, error), func(Backend, error) bool) {
	p, ok := c.backend.(*PoolBackend)
	if !ok || c.closed || p.native == nil || p.active == nil || p.active.backend != nil {
		return nil, nil
	}
	slot, key := p.active, p.active.key
	create, opts := p.native, p.opts
	reuse := slot.reuse
	slot.reuse = nil
	return func() (Backend, error) {
			if reuse != nil {
				reuse.Stop()
				return reuse, nil
			}
			return create(opts)
		}, func(b Backend, err error) bool {
			if c.closed || p.active != slot || slot.key != key || slot.backend != nil {
				return false
			}
			if err != nil || b == nil {
				slot.initErr = ErrEngineUnavailable
				if err != nil {
					slot.initErr = fmt.Errorf("%w · %v", ErrEngineUnavailable, err)
				}
				return true
			}
			slot.backend, slot.initErr = b, nil
			p.configure(b, opts)
			p.attach(slot)
			return true
		}
}

func (p *PoolBackend) attach(s *poolSlot) {
	if s == nil || s.backend == nil {
		return
	}
	eng := s.backend.Engine()
	p.eng.wakeMu.Lock()
	wake := p.eng.wake
	onFrame := p.eng.onFrame
	loop := p.eng.loop
	rate := p.eng.rate
	volume := p.eng.volume
	muted := p.eng.muted
	p.eng.wakeMu.Unlock()
	eng.SetWake(wake)
	if obs, ok := eng.(frameObserver); ok {
		obs.SetOnFrame(onFrame)
	}
	if backend, ok := s.backend.(tuner); ok {
		backend.SetTuning(p.tuning)
	}
	eng.SetLoop(loop)
	eng.SetRate(rate)
	eng.SetVolume(volume)
	eng.SetMuted(muted)
	if setter, ok := s.backend.(viewportSetter); ok {
		setter.SetRenderViewport(p.viewW, p.viewH)
	}
	if setter, ok := s.backend.(videoVisibilitySetter); ok {
		setter.SetVideoHidden(p.videoHidden)
	}
	s.backend.SetAudioOnly(p.audioOnly)
}

// Load loads src into the active slot, activating a slot keyed by src.ID
// first when the active slot belongs to another source or none exists.
func (p *PoolBackend) Load(src MediaSource) error {
	if p.active == nil || p.active.key != src.ID {
		p.Activate(src.ID)
	}
	target := p.active
	if target.initErr != nil {
		return target.initErr
	}
	if target.backend == nil {
		return ErrEngineUnavailable
	}
	err := target.backend.Load(src)
	if err == nil {
		target.loaded = true
		target.src = src
	} else {
		target.loaded = false
		target.src = MediaSource{}
	}
	p.eng.fireWake()
	return err
}

// ActiveSource returns the source loaded into the active slot (zero when
// the active slot is unloaded).
func (p *PoolBackend) ActiveSource() MediaSource {
	if p.active == nil || !p.active.loaded {
		return MediaSource{}
	}
	return p.active.src
}

// HasSlot reports whether key is loaded and warm in the pool.
func (p *PoolBackend) HasSlot(key string) bool {
	if key == "" {
		return false
	}
	for _, s := range p.slots {
		if s.key == key && s.loaded {
			return true
		}
	}
	return false
}

// Drop removes key from the pool. Dropping the only slot stops and recycles
// it in place. Inactive slots have already been paused and detached by
// Activate. Release their native resources off the UI thread.
func (p *PoolBackend) Drop(key string) {
	idx := slices.IndexFunc(p.slots, func(s *poolSlot) bool { return s.key == key })
	if idx < 0 {
		return
	}
	s := p.slots[idx]
	if len(p.slots) == 1 && s == p.active {
		p.Stop()
		s.key, s.initErr = "", nil
		return
	}
	p.retire(idx)
}

func (p *PoolBackend) retire(idx int) {
	s := p.slots[idx]
	p.slots = slices.Delete(p.slots, idx, idx+1)
	if s == p.active {
		p.detach(s)
		p.active = nil
		if s.backend != nil {
			s.backend.Engine().Pause()
		}
	}
	p.release(s.backend)
	p.release(s.reuse)
}

func (p *PoolBackend) release(b Backend) {
	if b == nil {
		return
	}
	p.closing.Go(func() {
		if err := b.Close(); err != nil {
			log.Printf("player: closing retired slot: %v", err)
		}
	})
}

// SetMaxSlots updates the slot budget and immediately detaches LRU inactive
// slots until the live count is within budget.
func (p *PoolBackend) SetMaxSlots(n int) {
	p.maxSlots = clampPoolSlots(n)
	for len(p.slots) > p.maxSlots {
		p.retire(len(p.slots) - 1)
	}
}

// SlotCount returns the number of live slots in the pool.
func (p *PoolBackend) SlotCount() int { return len(p.slots) }

func (p *PoolBackend) SetAudioOnly(on bool) {
	p.audioOnly = on
	if p.active != nil && p.active.backend != nil {
		p.active.backend.SetAudioOnly(on)
	}
}

func (p *PoolBackend) Diagnostics() Diagnostics {
	if p.active == nil || p.active.backend == nil {
		return Diagnostics{}
	}
	return p.active.backend.Diagnostics()
}

// SetHWDec remembers mode and applies it to every live slot.
func (p *PoolBackend) SetHWDec(mode string) error {
	p.opts.HWDec = mode
	var firstErr error
	for _, s := range p.slots {
		if setter, ok := s.backend.(hwdecSetter); ok {
			if err := setter.SetHWDec(mode); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

// SetRenderQuality remembers mode and applies it to every live slot.
func (p *PoolBackend) SetRenderQuality(mode string) error {
	p.opts.RenderQuality = mode
	var firstErr error
	for _, s := range p.slots {
		if setter, ok := s.backend.(renderQualitySetter); ok {
			if err := setter.SetRenderQuality(mode); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

// SetRenderViewport remembers the visible viewport pixel dimensions and
// applies them to the active slot. Warm slots catch up in attach.
func (p *PoolBackend) SetRenderViewport(w, h int) {
	p.viewW, p.viewH = w, h
	if s := p.active; s != nil {
		if setter, ok := s.backend.(viewportSetter); ok {
			setter.SetRenderViewport(w, h)
		}
	}
}

// SetVideoHidden remembers visibility and forwards it to the active slot.
func (p *PoolBackend) SetVideoHidden(hidden bool) {
	p.videoHidden = hidden
	if p.active != nil && p.active.backend != nil {
		if setter, ok := p.active.backend.(videoVisibilitySetter); ok {
			setter.SetVideoHidden(hidden)
		}
	}
}

// Screenshot forwards to the active backend when it supports screenshots.
func (p *PoolBackend) Screenshot(path string) error {
	if p.active != nil && p.active.backend != nil {
		if s, ok := p.active.backend.(screenshotter); ok {
			return s.Screenshot(path)
		}
	}
	return errors.New("player: screenshot unsupported")
}

// Stop unloads the active slot only, leaving other warm slots intact.
func (p *PoolBackend) Stop() {
	if p.active == nil || p.active.backend == nil {
		return
	}
	p.active.backend.Stop()
	// Stopping the media does not relinquish the tab's reservation. In
	// particular, stream resolution can stop twice while ColdSlot is pending.
	// Drop or reassignment invalidates the reservation.
	p.active.loaded = false
	p.active.src = MediaSource{}
	p.eng.fireWake()
}

// Close closes every live slot and releases the pool.
func (p *PoolBackend) Close() error {
	if p.detached {
		return nil
	}
	return p.releaseSlots()
}

func (p *PoolBackend) releaseSlots() error {
	p.closing.Wait()
	var firstErr error
	for _, s := range p.slots {
		p.detach(s)
		if s.reuse != nil {
			if err := s.reuse.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		if s.backend != nil {
			if err := s.backend.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	p.slots = nil
	p.active = nil
	return firstErr
}

type poolEngine struct {
	p         *PoolBackend
	republish bool
	adopting  bool
	wakeMu    sync.Mutex
	wake      func()
	onFrame   func()

	loop   bool
	rate   float64
	volume float64
	muted  bool
}

var (
	_ ui.VideoEngine = (*poolEngine)(nil)
	_ frameObserver  = (*poolEngine)(nil)
)

func (e *poolEngine) cur() ui.VideoEngine {
	if e.p.active == nil || e.p.active.backend == nil {
		return nil
	}
	return e.p.active.backend.Engine()
}

func (e *poolEngine) fireWake() {
	e.wakeMu.Lock()
	wake := e.wake
	e.wakeMu.Unlock()
	if wake != nil {
		wake()
	}
}

func (e *poolEngine) SetWake(wake func()) {
	e.wakeMu.Lock()
	e.wake = wake
	e.wakeMu.Unlock()
	if cur := e.cur(); cur != nil {
		cur.SetWake(wake)
	}
}

func (e *poolEngine) SetOnFrame(fn func()) {
	e.wakeMu.Lock()
	e.onFrame = fn
	e.wakeMu.Unlock()
	if cur := e.cur(); cur != nil {
		if obs, ok := cur.(frameObserver); ok {
			obs.SetOnFrame(fn)
		}
	}
}

func (e *poolEngine) Frame(t time.Time) (ui.VideoPicture, bool, bool) {
	if cur := e.cur(); cur != nil {
		pic, changed, ok := cur.Frame(t)
		// A paused or ended slot may never produce another frame. Its last
		// picture is unchanged locally, but new to the shared VideoPlayer.
		if ok && e.republish {
			e.republish = false
			changed = true
		}
		return pic, changed, ok
	}
	return ui.VideoPicture{}, false, false
}

func (e *poolEngine) Interval() time.Duration {
	if cur := e.cur(); cur != nil {
		return cur.Interval()
	}
	return 0
}

func (e *poolEngine) State() (ui.VideoState, error) {
	if cur := e.cur(); cur != nil {
		return cur.State()
	}
	return ui.VideoLoading, nil
}

func (e *poolEngine) Size() (int, int) {
	if cur := e.cur(); cur != nil {
		return cur.Size()
	}
	return 0, 0
}

func (e *poolEngine) Duration() time.Duration {
	if cur := e.cur(); cur != nil {
		return cur.Duration()
	}
	return 0
}

func (e *poolEngine) Position() time.Duration {
	if cur := e.cur(); cur != nil {
		return cur.Position()
	}
	return 0
}

func (e *poolEngine) Play() {
	if cur := e.cur(); cur != nil {
		cur.Play()
	}
}

func (e *poolEngine) Pause() {
	if cur := e.cur(); cur != nil {
		cur.Pause()
	}
}

func (e *poolEngine) Seek(d time.Duration) {
	// VideoPlayer clears the previous tab's EOF by seeking on Play. The
	// prepared engine already has its first frame at the requested position.
	if e.adopting {
		return
	}
	if cur := e.cur(); cur != nil {
		cur.Seek(d)
	}
}

func (e *poolEngine) SetLoop(on bool) {
	e.wakeMu.Lock()
	e.loop = on
	e.wakeMu.Unlock()
	if cur := e.cur(); cur != nil {
		cur.SetLoop(on)
	}
}

func (e *poolEngine) SetRate(r float64) {
	e.wakeMu.Lock()
	e.rate = r
	e.wakeMu.Unlock()
	if cur := e.cur(); cur != nil {
		cur.SetRate(r)
	}
}

func (e *poolEngine) SetVolume(v float64) {
	e.wakeMu.Lock()
	e.volume = v
	e.wakeMu.Unlock()
	if cur := e.cur(); cur != nil {
		cur.SetVolume(v)
	}
}

func (e *poolEngine) SetMuted(on bool) {
	e.wakeMu.Lock()
	e.muted = on
	e.wakeMu.Unlock()
	if cur := e.cur(); cur != nil {
		cur.SetMuted(on)
	}
}

func (e *poolEngine) Close() error { return e.p.Close() }

func (p *PoolBackend) SetTuning(values Tuning) {
	p.tuning = values
	if p.active != nil {
		if backend, ok := p.active.backend.(tuner); ok {
			backend.SetTuning(values)
		}
	}
}
