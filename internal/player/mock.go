package player

import (
	"errors"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"
)

const (
	mockFPS      = 30.0
	mockLongSide = 640
)

// MockEngine is a pure-Go ui.VideoEngine that plays a clock-driven,
// animated cinema test frame into a small BGRA canvas. It has no sound
// and no goroutines: position is derived from the clock, frames are
// rendered only when Frame is called while video output is wanted.
type MockEngine struct {
	mu sync.Mutex

	// now is the clock; tests replace it with a deterministic one.
	now func() time.Time

	wake    func()
	onFrame func()

	closed bool
	loaded bool
	src    MediaSource
	state  ui.VideoState
	err    error

	w, h, stride int
	canvas       *mockCanvas
	bufs         [2][]byte
	shown        int // buffer index of the picture shown last, -1 none
	pictureReady bool
	delivered    bool
	dirty        bool
	lastRendered time.Duration
	rendered     uint64

	wantPlay  bool
	anchor    time.Time
	anchorPos time.Duration

	loop   bool
	rate   float64
	volume float64
	muted  bool

	audioOnly bool
}

var _ ui.VideoEngine = (*MockEngine)(nil)

// NewMockEngine returns an idle mock engine. Load it through MockBackend
// or its own load path before showing it.
func NewMockEngine() *MockEngine {
	return &MockEngine{
		now:    time.Now,
		state:  ui.VideoLoading,
		shown:  -1,
		rate:   1,
		volume: 1,
	}
}

func cloneSource(src MediaSource) MediaSource {
	if len(src.Headers) > 0 {
		headers := make(map[string]string, len(src.Headers))
		for k, v := range src.Headers {
			headers[k] = v
		}
		src.Headers = headers
	} else {
		src.Headers = nil
	}
	return src
}

func normalizeAspect(aspect float32) float32 {
	if math.IsNaN(float64(aspect)) || math.IsInf(float64(aspect), 0) || aspect <= 0 {
		return 16.0 / 9.0
	}
	if aspect < 0.2 {
		return 0.2
	}
	if aspect > 5 {
		return 5
	}
	return aspect
}

// mockDimensions picks an even, aspect-true frame size with a 640px long side.
func mockDimensions(aspect float32) (w, h int) {
	if aspect >= 1 {
		w = mockLongSide
		h = int(math.Round(float64(mockLongSide) / float64(aspect)))
	} else {
		h = mockLongSide
		w = int(math.Round(float64(mockLongSide) * float64(aspect)))
	}
	if w < 64 {
		w = 64
	}
	if h < 64 {
		h = 64
	}
	w &^= 1
	h &^= 1
	return w, h
}

// load replaces the current media and pre-renders its first frame.
func (e *MockEngine) load(src MediaSource) error {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return errors.New("player: mock engine is closed")
	}
	now := e.now()
	src = cloneSource(src)
	if src.StartAt < 0 || src.Kind == KindLive {
		src.StartAt = 0
	}
	if src.Kind == KindVOD && src.Duration > 0 && src.StartAt > src.Duration {
		src.StartAt = src.Duration
	}

	aspect := normalizeAspect(src.AspectRatio)
	w, h := mockDimensions(aspect)
	canvas := newMockCanvas(w, h)
	bufs := [2][]byte{make([]byte, w*h*4), make([]byte, w*h*4)}

	e.src = src
	e.loaded = true
	e.err = nil
	e.state = ui.VideoReady
	e.w, e.h, e.stride = w, h, w*4
	e.canvas = canvas
	e.bufs = bufs
	e.shown = -1
	e.pictureReady = false
	e.delivered = false
	e.dirty = false
	e.lastRendered = src.StartAt
	e.rendered = 0
	e.anchor = now
	e.anchorPos = src.StartAt
	e.wantPlay = false

	if !e.audioOnly {
		canvas.render(bufs[0], float32(src.StartAt.Seconds()))
		e.shown = 0
		e.pictureReady = true
		e.rendered = 1
	}
	wake := e.wake
	e.mu.Unlock()
	if wake != nil {
		wake()
	}
	return nil
}

func (e *MockEngine) stop() {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.loaded = false
	e.wantPlay = false
	e.err = nil
	e.state = ui.VideoLoading
	e.src = MediaSource{}
	e.w, e.h, e.stride = 0, 0, 0
	e.canvas = nil
	e.bufs = [2][]byte{}
	e.shown = -1
	e.pictureReady = false
	e.delivered = false
	e.dirty = false
	e.lastRendered = 0
	e.anchor = e.now()
	e.anchorPos = 0
	wake := e.wake
	e.mu.Unlock()
	if wake != nil {
		wake()
	}
}

func (e *MockEngine) advanceLocked(now time.Time) {
	if !e.loaded || e.src.Kind != KindVOD || e.src.Duration <= 0 {
		return
	}
	if !e.wantPlay || e.state != ui.VideoReady {
		return
	}
	elapsed := now.Sub(e.anchor)
	if elapsed < 0 {
		elapsed = 0
	}
	raw := e.anchorPos + time.Duration(float64(elapsed)*e.rate)
	dur := e.src.Duration
	if raw < dur {
		return
	}
	if e.loop {
		e.anchor = now
		e.anchorPos = raw % dur
		return
	}
	e.anchor = now
	e.anchorPos = dur
	e.state = ui.VideoEnded
}

func (e *MockEngine) positionLocked(now time.Time) time.Duration {
	if !e.loaded {
		return 0
	}
	e.advanceLocked(now)
	pos := e.anchorPos
	if e.wantPlay && e.state == ui.VideoReady {
		if elapsed := now.Sub(e.anchor); elapsed > 0 {
			pos += time.Duration(float64(elapsed) * e.rate)
		}
	}
	if pos < 0 {
		pos = 0
	}
	if e.src.Kind == KindVOD && e.src.Duration > 0 && pos > e.src.Duration {
		pos = e.src.Duration
	}
	return pos
}

// SetWake installs the window wake function, called when a picture or
// state becomes due.
func (e *MockEngine) SetWake(wake func()) {
	e.mu.Lock()
	e.wake = wake
	e.mu.Unlock()
}

// SetOnFrame installs an optional main-thread progress callback run from
// Frame (used by Controller to refresh its signals without a ticker).
func (e *MockEngine) SetOnFrame(fn func()) {
	e.mu.Lock()
	e.onFrame = fn
	e.mu.Unlock()
}

// Frame returns the picture due for the clock position. While paused it
// reuses the last picture; while audio-only it renders nothing at all.
func (e *MockEngine) Frame(time.Time) (ui.VideoPicture, bool, bool) {
	e.mu.Lock()
	if e.closed || !e.loaded {
		e.mu.Unlock()
		return ui.VideoPicture{}, false, false
	}
	now := e.now()
	e.advanceLocked(now)

	if e.audioOnly {
		if !e.pictureReady || e.shown < 0 {
			e.mu.Unlock()
			return ui.VideoPicture{}, false, false
		}
		pic := video.PictureBGRA(e.bufs[e.shown], e.stride, e.w, e.h)
		fn := e.onFrame
		e.mu.Unlock()
		if fn != nil {
			fn()
		}
		return pic, false, true
	}

	pos := e.positionLocked(now)
	if e.pictureReady && !e.dirty && pos == e.lastRendered {
		changed := !e.delivered
		e.delivered = true
		pic := video.PictureBGRA(e.bufs[e.shown], e.stride, e.w, e.h)
		fn := e.onFrame
		e.mu.Unlock()
		if fn != nil {
			fn()
		}
		return pic, changed, true
	}

	next := 0
	if e.shown >= 0 {
		next = 1 - e.shown
	}
	e.canvas.render(e.bufs[next], float32(pos.Seconds()))
	e.shown = next
	e.pictureReady = true
	e.delivered = true
	e.dirty = false
	e.lastRendered = pos
	e.rendered++

	pic := video.PictureBGRA(e.bufs[e.shown], e.stride, e.w, e.h)
	fn := e.onFrame
	e.mu.Unlock()
	if fn != nil {
		fn()
	}
	return pic, true, true
}

// Interval is the mock canvas's frame period, or 0 when there is nothing
// to draw (idle, ended, or backgrounded in audio-only mode).
func (e *MockEngine) Interval() time.Duration {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || !e.loaded || e.audioOnly {
		return 0
	}
	return time.Second / 30
}

// State reports MyGo's engine state.
func (e *MockEngine) State() (ui.VideoState, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ui.VideoEnded, nil
	}
	if !e.loaded {
		return ui.VideoLoading, e.err
	}
	e.advanceLocked(e.now())
	return e.state, e.err
}

// Size returns the canvas dimensions, 0x0 before a source is loaded.
func (e *MockEngine) Size() (int, int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || !e.loaded {
		return 0, 0
	}
	return e.w, e.h
}

// Duration is the VOD length; 0 for live streams and while idle.
func (e *MockEngine) Duration() time.Duration {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || !e.loaded || e.src.Kind == KindLive {
		return 0
	}
	return e.src.Duration
}

// Position is where playback stands now, clamped to the VOD duration.
func (e *MockEngine) Position() time.Duration {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || !e.loaded {
		return 0
	}
	return e.positionLocked(e.now())
}

// Play resumes or restarts playback.
func (e *MockEngine) Play() {
	e.mu.Lock()
	if e.closed || !e.loaded || e.state == ui.VideoFailed {
		e.mu.Unlock()
		return
	}
	if e.wantPlay && e.state == ui.VideoReady {
		e.mu.Unlock()
		return
	}
	now := e.now()
	if e.state == ui.VideoEnded {
		e.anchorPos = 0
		e.state = ui.VideoReady
	}
	e.anchor = now
	e.wantPlay = true
	wake := e.wake
	e.mu.Unlock()
	if wake != nil {
		wake()
	}
}

// Pause freezes the clock at the current position.
func (e *MockEngine) Pause() {
	e.mu.Lock()
	if e.closed || !e.loaded {
		e.mu.Unlock()
		return
	}
	now := e.now()
	changed := e.wantPlay
	if e.wantPlay && e.state == ui.VideoReady {
		e.anchorPos = e.positionLocked(now)
	}
	e.anchor = now
	e.wantPlay = false
	wake := e.wake
	e.mu.Unlock()
	if changed && wake != nil {
		wake()
	}
}

// Seek jumps to d, clamped to [0, Duration]. Live streams ignore seeks.
func (e *MockEngine) Seek(d time.Duration) {
	e.mu.Lock()
	if e.closed || !e.loaded || e.src.Kind == KindLive || e.state == ui.VideoFailed {
		e.mu.Unlock()
		return
	}
	if d < 0 {
		d = 0
	}
	if e.src.Duration > 0 && d > e.src.Duration {
		d = e.src.Duration
	}
	e.anchor = e.now()
	e.anchorPos = d
	if e.state == ui.VideoEnded {
		e.state = ui.VideoReady
	}
	e.dirty = true
	wake := e.wake
	e.mu.Unlock()
	if wake != nil {
		wake()
	}
}

// SetLoop wraps playback at the end instead of stopping.
func (e *MockEngine) SetLoop(loop bool) {
	e.mu.Lock()
	e.loop = loop
	changed := false
	if loop && e.state == ui.VideoEnded {
		e.state = ui.VideoReady
		e.anchor = e.now()
		e.anchorPos = 0
		changed = true
	}
	wake := e.wake
	e.mu.Unlock()
	if changed && wake != nil {
		wake()
	}
}

// SetRate changes the playback clock speed without jumping position.
func (e *MockEngine) SetRate(r float64) {
	if r <= 0 {
		r = 1
	}
	e.mu.Lock()
	if e.loaded {
		now := e.now()
		e.anchorPos = e.positionLocked(now)
		e.anchor = now
	}
	e.rate = r
	e.mu.Unlock()
}

// SetVolume accepts 0..1; the mock has no audio output.
func (e *MockEngine) SetVolume(v float64) {
	if v < 0 {
		v = 0
	}
	if v > 1 {
		v = 1
	}
	e.mu.Lock()
	e.volume = v
	e.mu.Unlock()
}

// SetMuted silences the (silent) mock audio.
func (e *MockEngine) SetMuted(m bool) {
	e.mu.Lock()
	e.muted = m
	e.mu.Unlock()
}

// SetAudioOnly stops rendering video frames while the audio clock keeps
// running. Turning it off wakes the window to draw the current position.
func (e *MockEngine) SetAudioOnly(on bool) {
	e.mu.Lock()
	if e.closed || e.audioOnly == on {
		e.mu.Unlock()
		return
	}
	e.audioOnly = on
	if !on {
		e.dirty = true
	}
	wake := e.wake
	e.mu.Unlock()
	if wake != nil {
		wake()
	}
}

// AudioOnly reports whether background audio-only mode is active.
func (e *MockEngine) AudioOnly() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.audioOnly
}

// Diagnostics reports the mock canvas as the render path.
func (e *MockEngine) Diagnostics() Diagnostics {
	e.mu.Lock()
	defer e.mu.Unlock()
	d := Diagnostics{
		BackendName: "mock",
		RenderPath:  "mock-canvas",
		HWDec:       "none",
		VideoCodec:  "mock-bgra",
		FPS:         mockFPS,
		AudioOnly:   e.audioOnly,
	}
	if e.loaded && !e.closed {
		d.Width, d.Height = e.w, e.h
	}
	return d
}

// Close releases the frame buffers. It is safe to call from any goroutine.
func (e *MockEngine) Close() error {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return nil
	}
	e.closed = true
	e.loaded = false
	e.wantPlay = false
	e.src = MediaSource{}
	e.wake = nil
	e.onFrame = nil
	e.canvas = nil
	e.bufs = [2][]byte{}
	e.shown = -1
	e.pictureReady = false
	e.delivered = false
	e.w = 0
	e.h = 0
	e.stride = 0
	e.state = ui.VideoEnded
	e.mu.Unlock()
	return nil
}

// MockBackend adapts MockEngine to the Backend contract.
type MockBackend struct {
	engine *MockEngine
}

var _ Backend = (*MockBackend)(nil)

// NewMockBackend returns a fresh mock playback backend.
func NewMockBackend() *MockBackend {
	return &MockBackend{engine: NewMockEngine()}
}

// Engine returns the mock ui.VideoEngine.
func (b *MockBackend) Engine() ui.VideoEngine { return b.engine }

// Load replaces the current mock source.
func (b *MockBackend) Load(src MediaSource) error { return b.engine.load(src) }

// Stop unloads the current mock source.
func (b *MockBackend) Stop() { b.engine.stop() }

// SetAudioOnly toggles background audio-only mode.
func (b *MockBackend) SetAudioOnly(on bool) { b.engine.SetAudioOnly(on) }

// Diagnostics reports the mock backend's state.
func (b *MockBackend) Diagnostics() Diagnostics { return b.engine.Diagnostics() }

// Close releases the mock engine.
func (b *MockBackend) Close() error { return b.engine.Close() }

// Screenshot writes a valid PNG of the current mock frame (or a dark
// 320x180 fallback canvas when nothing has been rendered) to path.
func (b *MockBackend) Screenshot(path string) error { return b.engine.screenshot(path) }

func (e *MockEngine) screenshot(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return errors.New("player: empty screenshot path")
	}
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return errors.New("player: mock engine is closed")
	}
	var img *image.RGBA
	if e.loaded && e.shown >= 0 && e.w > 0 && e.h > 0 && e.shown < len(e.bufs) {
		buf := e.bufs[e.shown]
		if len(buf) >= e.w*e.h*4 {
			img = image.NewRGBA(image.Rect(0, 0, e.w, e.h))
			for y := 0; y < e.h; y++ {
				for x := 0; x < e.w; x++ {
					si := (y*e.w + x) * 4
					di := y*img.Stride + x*4
					img.Pix[di] = buf[si+2]
					img.Pix[di+1] = buf[si+1]
					img.Pix[di+2] = buf[si]
					img.Pix[di+3] = 255
				}
			}
		}
	}
	e.mu.Unlock()
	if img == nil {
		img = image.NewRGBA(image.Rect(0, 0, 320, 180))
		for i := 0; i < len(img.Pix); i += 4 {
			img.Pix[i] = 18
			img.Pix[i+1] = 20
			img.Pix[i+2] = 28
			img.Pix[i+3] = 255
		}
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// mockCanvas precomputes a dark cinema backdrop and draws a coral-pink
// flowing wave and breathing bloom over it with separable sine tables.
type mockCanvas struct {
	w, h     int
	xs, ys   []float32
	base     []byte
	c1s, c1c []float32
	c2s, c2c []float32
	r1s, r1c []float32
	r2s, r2c []float32
	cdx, rdy []float32
}

func newMockCanvas(w, h int) *mockCanvas {
	c := &mockCanvas{
		w: w, h: h,
		xs: make([]float32, w), ys: make([]float32, h),
		base: make([]byte, w*h*4),
		c1s:  make([]float32, w), c1c: make([]float32, w),
		c2s: make([]float32, w), c2c: make([]float32, w),
		r1s: make([]float32, h), r1c: make([]float32, h),
		r2s: make([]float32, h), r2c: make([]float32, h),
		cdx: make([]float32, w), rdy: make([]float32, h),
	}
	for x := range c.xs {
		c.xs[x] = (float32(x) + 0.5) / float32(w)
	}
	for y := range c.ys {
		c.ys[y] = (float32(y) + 0.5) / float32(h)
	}
	for y := 0; y < h; y++ {
		v := c.ys[y]
		for x := 0; x < w; x++ {
			u := c.xs[x]
			// Deep slate-to-ink vertical gradient with a cool top-left wash.
			gr := float32(9) + 10*v
			gg := float32(11) + 12*v
			gb := float32(18) + 20*v
			wash := (1 - u) * (1 - v)
			gr += 5 * wash
			gg += 5 * wash
			gb += 10 * wash
			dx := (u - 0.5) * 1.15
			dy := v - 0.5
			vig := 1 - (dx*dx+dy*dy)*0.62
			if vig < 0.42 {
				vig = 0.42
			} else if vig > 1 {
				vig = 1
			}
			i := (y*w + x) * 4
			c.base[i] = clampByte(gb * vig)
			c.base[i+1] = clampByte(gg * vig)
			c.base[i+2] = clampByte(gr * vig)
			c.base[i+3] = 255
		}
	}
	return c
}

func (c *mockCanvas) render(dst []byte, phase float32) {
	if len(dst) < c.w*c.h*4 {
		return
	}
	copy(dst, c.base)

	p1 := phase * 0.55
	p2 := phase * 0.34
	for x := 0; x < c.w; x++ {
		a1 := c.xs[x]*5.6 + p1
		c.c1s[x], c.c1c[x] = float32(math.Sin(float64(a1))), float32(math.Cos(float64(a1)))
		a2 := c.xs[x]*3.6 - p2
		c.c2s[x], c.c2c[x] = float32(math.Sin(float64(a2))), float32(math.Cos(float64(a2)))
	}
	for y := 0; y < c.h; y++ {
		b1 := c.ys[y]*3.2 + phase*0.22
		c.r1s[y], c.r1c[y] = float32(math.Sin(float64(b1))), float32(math.Cos(float64(b1)))
		b2 := c.ys[y]*4.6 + phase*0.18
		c.r2s[y], c.r2c[y] = float32(math.Sin(float64(b2))), float32(math.Cos(float64(b2)))
	}
	cx := 0.5 + 0.075*float32(math.Sin(float64(phase*0.21)))
	cy := 0.47 + 0.055*float32(math.Cos(float64(phase*0.17)))
	for x := range c.cdx {
		c.cdx[x] = c.xs[x] - cx
	}
	for y := range c.rdy {
		c.rdy[y] = c.ys[y] - cy
	}

	for y := 0; y < c.h; y++ {
		r1s, r1c := c.r1s[y], c.r1c[y]
		r2s, r2c := c.r2s[y], c.r2c[y]
		dy := c.rdy[y]
		dy2 := dy * dy * 1.18
		row := y * c.w * 4
		for x := 0; x < c.w; x++ {
			s1 := c.c1s[x]*r1c + c.c1c[x]*r1s
			if s1 < 0 {
				s1 = -s1
			}
			b1 := 1 - s1
			if b1 > 0 {
				b1 = b1 * b1 * b1
			} else {
				b1 = 0
			}
			s2 := c.c2s[x]*r2c + c.c2c[x]*r2s
			if s2 < 0 {
				s2 = -s2
			}
			b2 := 1 - s2*1.15
			if b2 > 0 {
				b2 = b2 * b2 * b2 * b2 * 0.9
			} else {
				b2 = 0
			}
			dx := c.cdx[x]
			bloom := 1 - (dx*dx+dy2)*2.25
			if bloom > 0 {
				bloom = bloom * bloom * bloom
			} else {
				bloom = 0
			}
			glow := b1*0.92 + bloom*0.55
			i := row + x*4
			dst[i] = clampAdd(dst[i], glow*146+b2*230)
			dst[i+1] = clampAdd(dst[i+1], glow*86+b2*66)
			dst[i+2] = clampAdd(dst[i+2], glow*225+b2*155)
		}
	}

	for i := 0; i < 14; i++ {
		fi := float32(i)
		speed := 0.045 + 0.018*float32(i%4)
		px := frac(0.08+0.84*frac(fi*0.6180339+phase*speed*0.35)) * float32(c.w)
		py := frac(0.12+0.76*frac(fi*0.371+phase*speed*0.22)) * float32(c.h)
		rad := 1.6 + float32(i%5)*1.1
		strength := 0.32 + 0.32*(0.5+0.5*float32(math.Sin(float64(phase*0.9+fi*1.7))))
		drawMote(dst, c.w, c.h, px, py, rad, strength)
	}
}

func drawMote(dst []byte, w, h int, cx, cy, rad, strength float32) {
	x0 := int(cx - rad)
	if x0 < 0 {
		x0 = 0
	}
	x1 := int(cx + rad)
	if x1 >= w {
		x1 = w - 1
	}
	y0 := int(cy - rad)
	if y0 < 0 {
		y0 = 0
	}
	y1 := int(cy + rad)
	if y1 >= h {
		y1 = h - 1
	}
	invR := 1 / rad
	for y := y0; y <= y1; y++ {
		dy := (float32(y) + 0.5 - cy) * invR
		for x := x0; x <= x1; x++ {
			dx := (float32(x) + 0.5 - cx) * invR
			d2 := dx*dx + dy*dy
			if d2 >= 1 {
				continue
			}
			f := (1 - d2) * (1 - d2) * strength
			i := (y*w + x) * 4
			dst[i] = clampAdd(dst[i], f*190)
			dst[i+1] = clampAdd(dst[i+1], f*170)
			dst[i+2] = clampAdd(dst[i+2], f*230)
		}
	}
}

func frac(x float32) float32 {
	return x - float32(math.Floor(float64(x)))
}

func clampByte(v float32) byte {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return byte(v)
}

func clampAdd(base byte, add float32) byte {
	v := float32(base) + add
	if v >= 255 {
		return 255
	}
	if v <= 0 {
		return 0
	}
	return byte(v)
}
