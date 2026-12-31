//go:build windows && (amd64 || arm64)

package mpv

import (
	"errors"
	"log"
	"runtime"
	"time"
	"unsafe"

	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"
)

func (b *Backend) createRenderer(api string) error {
	name := append([]byte(api), 0)
	params := []param{{apiType, unsafe.Pointer(&name[0])}, {}, {}}
	path := "sw-bgra"
	if api == "d3d11" {
		// mpv_d3d11_init_params contains one ID3D11Device*.
		params[1] = param{d3dInit, unsafe.Pointer(&b.gpu.dev)}
		path = "d3d11-shared"
	}
	var ctx uintptr
	code := b.lib.createRender(&ctx, b.handle, &params[0])
	runtime.KeepAlive(&ctx)
	runtime.KeepAlive(params)
	runtime.KeepAlive(name)
	runtime.KeepAlive(b.gpu)
	if err := b.lib.check("create "+api, code); err != nil {
		return err
	}
	b.render = ctx
	b.mu.Lock()
	b.diag.RenderPath = path
	b.mu.Unlock()
	b.lib.callback(ctx, updateCallback, b.id)
	return nil
}

func (b *Backend) freeRenderer() {
	if b.render != 0 {
		b.lib.callback(b.render, 0, 0)
		b.lib.freeRender(b.render)
		b.render = 0
	}
}

func (b *Backend) fallback(cause error) error {
	log.Printf("mpv: switching to software BGRA: %v", cause)
	disableErr := b.property("vid", "no")
	b.mu.Lock()
	b.invalidateFrame()
	b.picture = ui.VideoPicture{}
	b.hasFrame = false
	b.diag.RenderPath = ""
	b.mu.Unlock()
	b.freeRenderer()
	if b.gpu != nil {
		b.gpu.close()
		b.gpu = nil
	}
	if disableErr != nil {
		return disableErr
	}
	if err := b.createRenderer("sw"); err != nil {
		return err
	}
	if err := b.property("hwdec", "no"); err != nil {
		return err
	}
	return b.property("vid", "auto")
}

func alignViewport(v int) int {
	if v < 64 {
		return v
	}
	return (v + 31) &^ 31
}

func dimensions(w, h, viewW, viewH int) (int, int) {
	if w <= 0 || h <= 0 {
		return 0, 0
	}
	capW, capH := 3840, 2160
	if viewW > 1 && viewH > 1 {
		capW = min(capW, alignViewport(viewW))
		capH = min(capH, alignViewport(viewH))
	}
	scale := max(1, float64(w)/float64(capW), float64(h)/float64(capH))
	return max(1, int(float64(w)/scale+0.5)), max(1, int(float64(h)/scale+0.5))
}

func (b *Backend) skipFrame() {
	var skip int32 = 1
	var block int32
	params := []param{
		{skipRendering, unsafe.Pointer(&skip)},
		{blockForTarget, unsafe.Pointer(&block)},
		{},
	}
	_ = b.lib.render(b.render, &params[0])
	runtime.KeepAlive(params)
	runtime.KeepAlive(&skip)
	runtime.KeepAlive(&block)
	b.lib.swap(b.render)
}

type frameCadence struct {
	stats       player.FrameStats
	start, last time.Time
	frames      int
	gap         time.Duration
}

// Called with mu held. Do not count pauses, seeks, or hidden windows as stalls.
func (b *Backend) resetCadence() {
	b.cadence = frameCadence{}
	b.diag.FrameStats = player.FrameStats{}
	b.diag.RenderFPS, b.diag.MaxFrameGap = 0, 0
}

func (b *Backend) recordPicture(timer player.FrameTimer, now time.Time) {
	c := &b.cadence
	if c.start.IsZero() {
		c.start, c.last = now, now
		return
	}
	c.frames++
	c.stats.Record(timer, now, now.Sub(c.last) > c.gap)
	c.gap = max(c.gap, now.Sub(c.last))
	c.last = now
	if elapsed := now.Sub(c.start); elapsed >= time.Second {
		b.diag.RenderFPS = float64(c.frames) / elapsed.Seconds()
		b.diag.MaxFrameGap = c.gap
		b.diag.FrameStats = c.stats
		*c = frameCadence{start: now, last: now}
	}
}

// invalidateFrame runs under mu. A draw that crossed a source, seek or
// visibility change may finish, but cannot replace the displayed picture.
func (b *Backend) invalidateFrame() {
	b.frameEpoch++
	b.completed = nil
	b.pendingPicture = ui.VideoPicture{}
}

// Preloaders already run off-thread. Software pictures borrow a mutable
// pixel slice and must stay synchronous with their consumer. Called under mu.
func (b *Backend) asyncRender() bool {
	return b.onFrame != nil && b.diag.RenderPath == "d3d11-shared"
}

// Once the window is attached, route mpv notifications straight to the
// worker. The UI only needs a wake when a picture is ready or state changes.
func (b *Backend) requestFrame() {
	b.mu.Lock()
	if b.draws != nil && b.wake != nil && b.asyncRender() && !b.diag.AudioOnly {
		b.queueDraw()
		b.mu.Unlock()
		return
	}
	b.mu.Unlock()
	b.notify()
}

// Called with mu held. One outstanding request covers all newer frames.
func (b *Backend) queueDraw() {
	select {
	case b.draws <- struct{}{}:
	default:
	}
}

func (b *Backend) Frame(time.Time) (ui.VideoPicture, bool, bool) {
	if !b.enter() {
		return ui.VideoPicture{}, false, false
	}
	b.mu.Lock()
	b.wakePending = false
	observer := b.onFrame
	if b.asyncRender() {
		changed := b.completed != nil
		if changed {
			if !b.paused && !b.buffering && !b.ended && !b.videoHidden {
				b.cadence.stats.Pickup(b.completedAt)
			}
			b.presented, b.completed = b.completed, nil
			b.picture, b.pendingPicture = b.pendingPicture, ui.VideoPicture{}
			b.hasFrame = true
		}
		pic, ok := b.picture, b.hasFrame
		if b.dirty || !changed {
			if b.draws == nil {
				b.draws = make(chan struct{}, 1)
				go b.renderLoop(b.draws)
			}
			b.queueDraw()
		}
		b.mu.Unlock()
		b.opMu.RUnlock()
		observer()
		return pic, changed, ok
	}
	b.mu.Unlock()
	if observer != nil {
		defer observer()
	}
	defer b.opMu.RUnlock()
	return b.renderFrame(false)
}

// One worker per active D3D engine. Publish only the newest ready frame,
// even when the window misses a tick. Never queue a backlog of pictures.
func (b *Backend) renderLoop(draws <-chan struct{}) {
	for range draws {
		if !b.enter() {
			return
		}
		b.mu.Lock()
		if !b.asyncRender() {
			b.dirty = true
			b.mu.Unlock()
			b.opMu.RUnlock()
			continue
		}
		b.dirty = false
		b.mu.Unlock()
		_, changed, _ := b.renderFrame(true)
		b.mu.Lock()
		wake := b.wake
		notify := changed && b.completed != nil && wake != nil && !b.wakePending
		if notify {
			b.wakePending = true
		}
		b.mu.Unlock()
		b.opMu.RUnlock()
		if notify {
			wake()
		}
	}
}

func (b *Backend) renderFrame(async bool) (ui.VideoPicture, bool, bool) {
	timer := player.StartFrameTimer()
	b.frameMu.Lock()
	timer.FrameLocked()
	defer b.frameMu.Unlock()
	b.mu.Lock()
	timer.StateLocked()
	epoch := b.frameEpoch
	var presented, pending *slot
	if async {
		// Frame can promote pending to presented while the GPU is drawing.
		presented, pending = b.presented, b.completed
	}
	current, hasFrame := b.picture, b.hasFrame
	hidden := b.videoHidden
	force := b.forceRedraw
	b.forceRedraw = false
	ready := b.active && b.loaded && !b.diag.AudioOnly && b.failure == nil
	w, h := dimensions(b.diag.Width, b.diag.Height, b.viewW, b.viewH)
	b.mu.Unlock()
	if !ready || w == 0 || b.render == 0 {
		return ui.VideoPicture{}, false, false
	}
	due := b.lib.update(b.render)&1 != 0
	if hidden {
		if due {
			b.skipFrame()
		}
		return current, false, hasFrame
	}
	if !due && !force {
		return current, false, hasFrame
	}
	var pic ui.VideoPicture
	var err error
	if b.gpu != nil {
		pic, err = b.gpu.draw(b, w, h, presented, pending, &timer)
		if err != nil {
			if errors.Is(err, errAcquireTimeout) {
				b.acquireTimeouts++
				// update() consumed the notification. Advance the video clock
				// and request another draw even if this was a paused seek.
				if due {
					b.skipFrame()
				}
				b.mu.Lock()
				if due && !b.paused && !b.buffering && !b.ended {
					b.cadence.stats.SkipTexture()
				}
				b.forceRedraw = true
				b.mu.Unlock()
				time.AfterFunc(8*time.Millisecond, b.notify)
				return current, false, hasFrame
			}
			b.fail(b.fallback(err))
			return ui.VideoPicture{}, false, false
		}
	} else {
		pic, err = b.drawSoftware(w, h, &timer)
		if err != nil {
			b.fail(err)
			return ui.VideoPicture{}, false, false
		}
	}
	b.lib.swap(b.render)
	b.acquireTimeouts = 0
	b.mu.Lock()
	if epoch != b.frameEpoch {
		b.mu.Unlock()
		return ui.VideoPicture{}, false, false
	}
	if async {
		// Measure from the first missed pickup, not the last replacement.
		if b.completed == nil {
			b.completedAt = timer.ReadyAt()
		} else {
			b.cadence.stats.Superseded++
		}
		b.completed = b.gpu.drawn
		b.pendingPicture = pic
	} else {
		if b.gpu != nil {
			b.presented = b.gpu.drawn
		}
		b.picture = pic
		b.hasFrame = true
	}
	if due && !b.paused && !b.buffering && !b.ended {
		b.recordPicture(timer, time.Now())
	}
	b.diag.RenderWidth = w
	b.diag.RenderHeight = h
	b.mu.Unlock()
	return pic, true, true
}

func (b *Backend) drawSoftware(w, h int, timer *player.FrameTimer) (ui.VideoPicture, error) {
	// Align both pointer and stride for libswscale's SIMD paths.
	stride := uintptr((4*w + 63) &^ 63)
	n := int(stride) * h
	if len(b.pixels) < n+63 {
		b.pixels = make([]byte, n+63)
	}
	offset := int(-uintptr(unsafe.Pointer(&b.pixels[0])) & 63)
	pix := b.pixels[offset : offset+n]
	size := [2]int32{int32(w), int32(h)}
	format := [5]byte{'b', 'g', 'r', '0', 0}
	var block int32
	params := []param{
		{swSize, unsafe.Pointer(&size)}, {swFormat, unsafe.Pointer(&format)},
		{swStride, unsafe.Pointer(&stride)}, {swPointer, unsafe.Pointer(&pix[0])},
		{blockForTarget, unsafe.Pointer(&block)}, {},
	}
	timer.BeginRender()
	code := b.lib.render(b.render, &params[0])
	timer.EndRender()
	runtime.KeepAlive(params)
	runtime.KeepAlive(pix)
	runtime.KeepAlive(b.pixels)
	runtime.KeepAlive(&size)
	runtime.KeepAlive(&format)
	runtime.KeepAlive(&stride)
	runtime.KeepAlive(&block)
	if err := b.lib.check("render sw", code); err != nil {
		return ui.VideoPicture{}, err
	}
	// bgr0's padding byte is unspecified. MyGo expects opaque BGRA.
	for i := 3; i < len(pix); i += 4 {
		pix[i] = 255
	}
	return video.PictureBGRA(pix, int(stride), w, h), nil
}

// trimHidden detaches reconstructible targets only. Never hold the backend
// mutex during COM calls or wait for a busy compositor on the UI thread.
func (b *Backend) trimHidden(generation uint64) {
	if !b.enter() {
		return
	}
	defer b.opMu.RUnlock()
	b.frameMu.Lock()
	b.mu.Lock()
	if !b.videoHidden || b.hiddenGen != generation {
		b.mu.Unlock()
		b.frameMu.Unlock()
		return
	}
	b.picture = ui.VideoPicture{}
	b.completed, b.presented = nil, nil
	b.hasFrame = false
	b.pixels = nil
	b.diag.RenderWidth, b.diag.RenderHeight = 0, 0
	b.mu.Unlock()
	var old device
	if d := b.gpu; d != nil {
		old.ring, old.retired = d.ring, d.retired
		d.drawn = nil
		d.ring, d.retired, d.next = [textureSlots]slot{}, [textureSlots]slot{}, 0
	}
	b.frameMu.Unlock()
	for i := range old.ring {
		old.ring[i].releaseIdle()
		old.retired[i].releaseIdle()
	}
}
