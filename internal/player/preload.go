package player

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Prepared has a single owner. The worker hands it to the UI only when the
// countdown commits. It has no callbacks into the visible VideoPlayer.
type Prepared struct {
	slot *poolSlot
	opts RenderOptions
	wake chan struct{}
}

// Preloader snapshots settings on the UI thread. Construct the native engine,
// open the streams and render the first paused frame on the worker.
func (c *Controller) Preloader() func(MediaSource) *Prepared {
	p, ok := c.backend.(*PoolBackend)
	if !ok || c.closed || p.maxSlots < 2 {
		return nil
	}
	create, factory := p.native, p.factory
	opts, w, h := p.opts, p.viewW, p.viewH
	return func(src MediaSource) *Prepared {
		s := &poolSlot{}
		if create != nil {
			b, err := create(opts)
			if err != nil || b == nil {
				return nil
			}
			s.backend = b
		} else {
			s.backend = factory()
		}
		if setter, ok := s.backend.(viewportSetter); ok {
			setter.SetRenderViewport(w, h)
		}
		eng := s.backend.Engine()
		eng.Pause()
		if err := s.backend.Load(src); err != nil {
			_ = s.backend.Close()
			return nil
		}
		s.src, s.loaded = src, true
		wake := make(chan struct{}, 1)
		eng.SetWake(func() {
			select {
			case wake <- struct{}{}:
			default:
			}
		})
		return &Prepared{slot: s, opts: opts, wake: wake}
	}
}

func (m *Prepared) Wake() <-chan struct{} { return m.wake }
func (m *Prepared) Frame()                { m.slot.backend.Engine().Frame(time.Now()) }
func (m *Prepared) Close() {
	if m.slot != nil {
		_ = m.slot.backend.Close()
	}
}
func (m *Prepared) Ready() bool {
	state, _ := m.slot.backend.Engine().State()
	return state == ui.VideoReady
}
func (m *Prepared) Failed() bool {
	state, _ := m.slot.backend.Engine().State()
	return state == ui.VideoFailed
}

// Use the reservation created by ActivateSlot. A failed speculative load must
// leave the normal cold-start path available.
func (c *Controller) PlayPrepared(src MediaSource, m *Prepared) bool {
	p, ok := c.backend.(*PoolBackend)
	if !ok || c.closed || p.active == nil || p.active.key != src.ID || p.active.loaded {
		return false
	}
	m.slot.src.ID = src.ID
	if !mediaSourceEqual(src, m.slot.src) {
		// Preferences or the resolved URL changed during the countdown.
		// Reuse the initialized engine for the caller's normal Load.
		if p.active.backend == nil {
			m.slot.backend.Stop()
			m.slot.loaded, m.slot.src = false, MediaSource{}
			p.adopt(src, m)
		}
		return false
	}
	p.eng.adopting = true
	defer func() { p.eng.adopting = false }()
	return c.load(src, true, m) == nil
}

func (p *PoolBackend) adopt(src MediaSource, m *Prepared) {
	old := p.active
	p.detach(old)
	p.release(old.backend)
	p.release(old.reuse)
	next := m.slot
	m.slot = nil
	next.key = src.ID
	p.slots[0], p.active = next, next
	p.eng.republish = next.loaded
	p.configure(next.backend, m.opts)
	p.attach(next)
	p.eng.fireWake()
}
