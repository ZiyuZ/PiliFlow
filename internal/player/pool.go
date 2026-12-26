package player

import (
	"errors"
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
	backend Backend
	loaded  bool
	src     MediaSource
}

// PoolBackend keeps up to maxSlots loaded playback backends alive and
// switches between them by key using an LRU eviction policy. A single
// stable poolEngine is handed to ui.VideoPlayer and delegates to whichever
// slot is currently active, so switching warm tabs never recreates the
// player or re-buffers media.
type PoolBackend struct {
	detached      bool
	maxSlots      int
	factory       func() Backend
	slots         []*poolSlot // MRU first
	active        *poolSlot
	closing       sync.WaitGroup
	audioOnly     bool
	videoHidden   bool
	viewW, viewH  int
	hwdec         string
	renderQuality string
	eng           *poolEngine
}

var (
	_ Backend               = (*PoolBackend)(nil)
	_ hwdecSetter           = (*PoolBackend)(nil)
	_ renderQualitySetter   = (*PoolBackend)(nil)
	_ screenshotter         = (*PoolBackend)(nil)
	_ viewportSetter        = (*PoolBackend)(nil)
	_ videoVisibilitySetter = (*PoolBackend)(nil)
)

// NewPoolBackend creates an empty LRU keep-alive pool. maxSlots is clamped
// to 1..5 (0 or negative becomes 3). A nil factory defaults to MockBackend.
func NewPoolBackend(maxSlots int, factory func() Backend) *PoolBackend {
	if maxSlots <= 0 {
		maxSlots = defaultPoolSlots
	}
	maxSlots = clampPoolSlots(maxSlots)
	if factory == nil {
		factory = func() Backend { return NewMockBackend() }
	}
	p := &PoolBackend{
		maxSlots: maxSlots,
		factory:  factory,
	}
	p.eng = &poolEngine{
		p:      p,
		volume: 1,
		rate:   1,
	}
	return p
}

func clampPoolSlots(n int) int {
	if n < minPoolSlots {
		return minPoolSlots
	}
	if n > maxPoolSlots {
		return maxPoolSlots
	}
	return n
}

func (p *PoolBackend) Engine() ui.VideoEngine { return p.eng }

func (p *PoolBackend) newSlot(key string) *poolSlot {
	return &poolSlot{key: key, backend: p.factory()}
}

func (p *PoolBackend) applySettings(s *poolSlot) {
	if s == nil || s.backend == nil {
		return
	}
	if p.hwdec != "" {
		if setter, ok := s.backend.(hwdecSetter); ok {
			if err := setter.SetHWDec(p.hwdec); err != nil {
				log.Printf("player: applying hardware decode mode %q: %v", p.hwdec, err)
			}
		}
	}
	if p.renderQuality != "" {
		if setter, ok := s.backend.(renderQualitySetter); ok {
			if err := setter.SetRenderQuality(p.renderQuality); err != nil {
				log.Printf("player: applying render quality %q: %v", p.renderQuality, err)
			}
		}
	}
	if p.viewW > 0 && p.viewH > 0 {
		if setter, ok := s.backend.(viewportSetter); ok {
			setter.SetRenderViewport(p.viewW, p.viewH)
		}
	}
	if setter, ok := s.backend.(videoVisibilitySetter); ok {
		setter.SetVideoHidden(p.videoHidden)
	}
	s.backend.SetAudioOnly(p.audioOnly)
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

func (p *PoolBackend) moveToFront(s *poolSlot) {
	for i, cur := range p.slots {
		if cur == s {
			if i == 0 {
				return
			}
			copy(p.slots[1:i+1], p.slots[0:i])
			p.slots[0] = s
			return
		}
	}
}

func indexOfSlot(slots []*poolSlot, s *poolSlot) int {
	for i, cur := range slots {
		if cur == s {
			return i
		}
	}
	return -1
}

// Activate makes key the active slot. When a loaded slot for key exists it
// becomes active without reloading and Activate reports true (warm hit).
// Otherwise a new/reused slot becomes active, unloaded, and Activate
// reports false so the caller can Load into it.
func (p *PoolBackend) Activate(key string) bool {
	if key != "" {
		var found *poolSlot
		for _, s := range p.slots {
			if s.key == key && s.loaded {
				found = s
				break
			}
		}
		if found != nil {
			if found == p.active {
				p.moveToFront(found)
				return true
			}
			if p.active != nil {
				p.active.backend.Engine().Pause()
				p.detach(p.active)
			}
			p.active = found
			p.eng.republish = true
			p.moveToFront(found)
			p.attach(found)
			p.applySettings(found)
			p.eng.fireWake()
			return true
		}
	}

	// Miss: pause and detach the outgoing active slot so it stays warm but
	// never emits frames or callbacks in the background.
	if p.active != nil {
		p.active.backend.Engine().Pause()
		p.detach(p.active)
	}

	var target *poolSlot
	for _, s := range p.slots {
		if !s.loaded {
			target = s
			break
		}
	}
	if target == nil && key == "" && p.active != nil {
		target = p.active
		target.backend.Stop()
		target.key = ""
		target.loaded = false
		target.src = MediaSource{}
	}
	if target == nil {
		if len(p.slots) < p.maxSlots {
			target = p.newSlot("")
			p.slots = append(p.slots, target)
		} else {
			victim := p.evictCandidate()
			if victim == nil {
				// maxSlots == 1 and the active slot is the only slot.
				victim = p.active
			}
			if victim != nil {
				if victim == p.active {
					victim.backend.Stop()
				} else {
					victim.backend.Stop()
					victim.loaded = false
					victim.src = MediaSource{}
				}
				p.detach(victim)
				target = victim
			}
		}
	}
	if target == nil {
		target = p.newSlot("")
		p.slots = append(p.slots, target)
	}
	target.key = key
	target.loaded = false
	target.src = MediaSource{}
	p.active = target
	p.eng.republish = false
	p.moveToFront(target)
	p.attach(target)
	p.applySettings(target)
	p.eng.fireWake()
	return false
}

func (p *PoolBackend) evictCandidate() *poolSlot {
	for i := len(p.slots) - 1; i >= 0; i-- {
		s := p.slots[i]
		if s != p.active {
			return s
		}
	}
	return nil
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
	eng.SetLoop(loop)
	eng.SetRate(rate)
	eng.SetVolume(volume)
	eng.SetMuted(muted)
}

// Load loads src into the active slot, activating a slot keyed by src.ID
// first when the active slot belongs to another source or none exists.
func (p *PoolBackend) Load(src MediaSource) error {
	if p.active == nil || p.active.key != src.ID {
		p.Activate(src.ID)
	}
	if p.active == nil {
		p.Activate(src.ID)
	}
	target := p.active
	if target == nil {
		return errors.New("player: no active pool slot")
	}
	err := target.backend.Load(src)
	if err == nil {
		target.loaded = true
		target.src = src
	} else {
		target.loaded = false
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
	idx := -1
	for i, s := range p.slots {
		if s.key == key {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	s := p.slots[idx]
	if len(p.slots) == 1 && s == p.active {
		s.backend.Stop()
		s.key = ""
		s.loaded = false
		s.src = MediaSource{}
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
		s.backend.Engine().Pause()
	}
	p.closing.Go(func() {
		if err := s.backend.Close(); err != nil {
			log.Printf("player: closing retired slot: %v", err)
		}
	})
}

// SetMaxSlots updates the slot budget and immediately detaches LRU inactive
// slots until the live count is within budget.
func (p *PoolBackend) SetMaxSlots(n int) {
	p.maxSlots = clampPoolSlots(n)
	for len(p.slots) > p.maxSlots {
		victim := p.evictCandidate()
		if victim == nil {
			break
		}
		idx := indexOfSlot(p.slots, victim)
		if idx < 0 {
			break
		}
		p.retire(idx)
	}
}

// SlotCount returns the number of live slots in the pool.
func (p *PoolBackend) SlotCount() int { return len(p.slots) }

func (p *PoolBackend) SetAudioOnly(on bool) {
	p.audioOnly = on
	if p.active != nil {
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
	p.hwdec = mode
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
	p.renderQuality = mode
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
// applies them to the active slot. Warm slots catch up in applySettings.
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
	if p.active == nil {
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
