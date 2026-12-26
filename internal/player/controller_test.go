package player

import (
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestBufferedEnd(t *testing.T) {
	c := NewController(NewMockBackend())
	defer c.Close()
	for _, tc := range [][3]float64{{60, 100, .6}, {101, 100, 1}, {0, 100, 0}, {15, 0, 0}, {math.NaN(), 40, 0}} {
		c.Duration.Set(time.Duration(tc[1]) * time.Second)
		c.syncBuffer(Diagnostics{CacheEndSec: tc[0]})
		if got := c.Buffered.Peek(); got != tc[2] {
			t.Fatal(tc, got)
		}
	}
	c.Duration.Set(100 * time.Second)
	for _, remaining := range []float64{10, 9.75, 9.5, 9.25, 9, 0} {
		c.syncBuffer(Diagnostics{CacheDurationSec: remaining, CacheEndSec: 99.96, CacheEOF: true})
		if got := c.Buffered.Peek(); got != 1 {
			t.Fatal("buffer retreated at EOF", got)
		}
	}
	c.syncBuffer(Diagnostics{CacheEndSec: 30})
	if c.Buffered.Peek() != .3 {
		t.Fatal("stale buffered end after seeking to another range")
	}
}

type testClock struct {
	t time.Time
}

func (c *testClock) Now() time.Time          { return c.t }
func (c *testClock) Advance(d time.Duration) { c.t = c.t.Add(d) }

func newMockRig() (*MockBackend, *MockEngine, *testClock) {
	b := NewMockBackend()
	clk := &testClock{t: time.Unix(1_700_000_000, 0)}
	b.engine.now = clk.Now
	return b, b.engine, clk
}

func near(t *testing.T, got, want, tol time.Duration, what string) {
	t.Helper()
	diff := got - want
	if diff < 0 {
		diff = -diff
	}
	if diff > tol {
		t.Fatalf("%s = %v, want %v (tolerance %v)", what, got, want, tol)
	}
}

type viewportSpy struct {
	Backend
	hidden bool
	w, h   int
}

func (s *viewportSpy) SetVideoHidden(v bool)      { s.hidden = v }
func (s *viewportSpy) SetRenderViewport(w, h int) { s.w, s.h = w, h }
func TestWarmViewportDeferred(t *testing.T) {
	p := NewPoolBackend(2, func() Backend { return &viewportSpy{Backend: NewMockBackend()} })
	defer p.Close()
	p.SetRenderViewport(640, 360)
	if err := p.Load(MediaSource{ID: "a", Duration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	first := p.active.backend.(*viewportSpy)
	if err := p.Load(MediaSource{ID: "b", Duration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	second := p.active.backend.(*viewportSpy)
	p.SetRenderViewport(960, 540)
	if first.w != 640 || !first.hidden || second.hidden || second.w != 960 {
		t.Fatal(first, second)
	}
	if !p.Activate("a") || first.hidden || first.w != 960 || !second.hidden {
		t.Fatal(first, second)
	}
}

func TestResumeCannotReplayBetweenFrames(t *testing.T) {
	b, engine, clk := newMockRig()
	ctrl := NewController(b)
	defer ctrl.Close()
	if err := ctrl.Load(MediaSource{Duration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	engine.Play()
	clk.Advance(time.Minute)
	if ctrl.Status.Peek() != Playing {
		t.Fatal("test requires a stale playing signal")
	}
	ctrl.Resume()
	if ctrl.Status.Peek() != Ended || ctrl.Position.Peek() != time.Minute {
		t.Fatal("resume rewound a finished source")
	}
	ctrl.Play()
	if ctrl.Position.Peek() != 0 || ctrl.Status.Peek() != Playing {
		t.Fatal("explicit play did not restart")
	}
}

func TestProgressUpdatesWithinBucketAfterSeek(t *testing.T) {
	b, _, _ := newMockRig()
	c := NewController(b)
	defer c.Close()
	if err := c.Load(MediaSource{ID: "seek", PathOrURL: "mock://vod", Duration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	for _, at := range []time.Duration{100 * time.Millisecond, 125 * time.Millisecond, 90 * time.Millisecond} {
		c.Seek(at)
		if c.Progress.Peek() != at {
			t.Fatal(c.Progress.Peek(), at)
		}
	}
}

func TestControllerLoadVODAndLive(t *testing.T) {
	b, eng, clk := newMockRig()
	ctrl := NewController(b)
	defer ctrl.Close()

	vod := MediaSource{
		ID:          "bv1vod",
		Title:       "Mock VOD",
		Author:      "Tester",
		Kind:        KindVOD,
		PathOrURL:   "mock://vod",
		Headers:     map[string]string{"Referer": "https://www.bilibili.com"},
		Duration:    10 * time.Second,
		StartAt:     2 * time.Second,
		AspectRatio: 16.0 / 9.0,
	}
	if err := ctrl.Load(vod); err != nil {
		t.Fatalf("Load VOD: %v", err)
	}
	if got := ctrl.Source.Peek().ID; got != vod.ID {
		t.Fatalf("Source.ID = %q, want %q", got, vod.ID)
	}
	if st := ctrl.Status.Peek(); st != Playing {
		t.Fatalf("Status after Load = %v, want Playing", st)
	}
	if got := ctrl.Duration.Peek(); got != 10*time.Second {
		t.Fatalf("Duration = %v, want 10s", got)
	}
	if got := ctrl.Position.Peek(); got != 2*time.Second {
		t.Fatalf("Position = %v, want StartAt 2s", got)
	}
	diag := ctrl.Diag.Peek()
	if diag.BackendName != "mock" || diag.RenderPath != "mock-canvas" || diag.Width != 640 || diag.Height != 360 || diag.AudioOnly {
		t.Fatalf("Diag = %+v, want 640x360 mock canvas", diag)
	}
	if w, h := eng.Size(); w != 640 || h != 360 {
		t.Fatalf("engine Size = %dx%d, want 640x360", w, h)
	}

	// First Frame delivers the pre-rendered picture once; the same clock
	// position afterwards is not a new picture.
	if _, changed, ok := eng.Frame(clk.Now()); !ok || !changed {
		t.Fatalf("first Frame = (changed=%v, ok=%v), want (true, true)", changed, ok)
	}
	if _, changed, ok := eng.Frame(clk.Now()); !ok || changed {
		t.Fatalf("second Frame = (changed=%v, ok=%v), want (false, true)", changed, ok)
	}

	// Pause/play and seek clamping.
	ctrl.Pause()
	if st := ctrl.Status.Peek(); st != Paused {
		t.Fatalf("Status after Pause = %v, want Paused", st)
	}
	ctrl.Seek(20 * time.Second)
	if got := ctrl.Position.Peek(); got != 10*time.Second {
		t.Fatalf("Seek past end: Position = %v, want 10s", got)
	}
	if st := ctrl.Status.Peek(); st != Paused {
		t.Fatalf("Status after paused seek = %v, want Paused", st)
	}
	ctrl.Seek(-5 * time.Second)
	if got := ctrl.Position.Peek(); got != 0 {
		t.Fatalf("Seek before start: Position = %v, want 0", got)
	}
	ctrl.Play()
	if st := ctrl.Status.Peek(); st != Playing {
		t.Fatalf("Status after Play = %v, want Playing", st)
	}
	ctrl.Seek(4 * time.Second)
	ctrl.SeekRelative(3 * time.Second)
	if got := ctrl.Position.Peek(); got != 7*time.Second {
		t.Fatalf("SeekRelative +3s: Position = %v, want 7s", got)
	}
	ctrl.SeekRelative(10 * time.Second)
	if got := ctrl.Position.Peek(); got != 10*time.Second {
		t.Fatalf("SeekRelative clamp: Position = %v, want 10s", got)
	}
	ctrl.TogglePlay()
	if st := ctrl.Status.Peek(); st != Paused {
		t.Fatalf("TogglePlay from playing = %v, want Paused", st)
	}
	ctrl.TogglePlay()
	if st := ctrl.Status.Peek(); st != Playing {
		t.Fatalf("TogglePlay from paused = %v, want Playing", st)
	}

	// Volume, mute and rate signals stay clamped/normalized.
	ctrl.SetVolume(0.35)
	if got := ctrl.Volume.Peek(); got != 0.35 {
		t.Fatalf("Volume = %v, want 0.35", got)
	}
	ctrl.SetVolume(2)
	if got := ctrl.Volume.Peek(); got != 1 {
		t.Fatalf("Volume clamp high = %v, want 1", got)
	}
	ctrl.ToggleMute()
	if !ctrl.Muted.Peek() {
		t.Fatal("ToggleMute did not mute")
	}
	ctrl.ToggleMute()
	if ctrl.Muted.Peek() {
		t.Fatal("ToggleMute did not unmute")
	}
	ctrl.SetRate(1.5)
	if got := ctrl.Rate.Peek(); got != 1.5 {
		t.Fatalf("Rate = %v, want 1.5", got)
	}
	ctrl.SetRate(0)
	if got := ctrl.Rate.Peek(); got != 1 {
		t.Fatalf("Rate fallback = %v, want 1", got)
	}

	// Live sources have no duration and ignore seeks, but respect aspect.
	live := MediaSource{
		ID:          "live1",
		Title:       "Mock Live",
		Kind:        KindLive,
		PathOrURL:   "mock://live",
		Duration:    99 * time.Second,
		StartAt:     3 * time.Second,
		AspectRatio: 9.0 / 16.0,
	}
	if err := ctrl.Load(live); err != nil {
		t.Fatalf("Load Live: %v", err)
	}
	if st := ctrl.Status.Peek(); st != Playing {
		t.Fatalf("Status after Live Load = %v, want Playing", st)
	}
	if got := ctrl.Duration.Peek(); got != 0 {
		t.Fatalf("Live Duration = %v, want 0", got)
	}
	if got := ctrl.Position.Peek(); got != 0 {
		t.Fatalf("Live Position = %v, want 0", got)
	}
	if diag := ctrl.Diag.Peek(); diag.Width != 360 || diag.Height != 640 {
		t.Fatalf("portrait Diag = %dx%d, want 360x640", diag.Width, diag.Height)
	}
	ctrl.Seek(5 * time.Second)
	ctrl.SeekRelative(4 * time.Second)
	if got := ctrl.Position.Peek(); got != 0 {
		t.Fatalf("Live Seek changed Position to %v, want no-op 0", got)
	}

	// Stopping unloads media cleanly and returns to Idle.
	ctrl.Stop()
	if st := ctrl.Status.Peek(); st != Idle {
		t.Fatalf("Status after Stop = %v, want Idle", st)
	}
	if got := ctrl.Position.Peek(); got != 0 {
		t.Fatalf("Position after Stop = %v, want 0", got)
	}
	if w, h := eng.Size(); w != 0 || h != 0 {
		t.Fatalf("engine Size after Stop = %dx%d, want 0x0", w, h)
	}
}

func TestControllerLoopAndScreenshot(t *testing.T) {
	b, eng, _ := newMockRig()
	ctrl := NewController(b)
	defer ctrl.Close()

	if ctrl.Loop.Peek() {
		t.Fatal("Loop should default to false")
	}
	ctrl.SetLoop(true)
	if !ctrl.Loop.Peek() {
		t.Fatal("SetLoop(true) did not update Loop signal")
	}
	eng.mu.Lock()
	loopOn := eng.loop
	eng.mu.Unlock()
	if !loopOn {
		t.Fatal("SetLoop(true) did not reach mock engine")
	}

	src := MediaSource{ID: "loop-src", Kind: KindVOD, Duration: 5 * time.Second, AspectRatio: 16.0 / 9.0}
	if err := ctrl.Load(src); err != nil {
		t.Fatalf("Load: %v", err)
	}
	eng.mu.Lock()
	loopAfterLoad := eng.loop
	eng.mu.Unlock()
	if !loopAfterLoad {
		t.Fatal("loop state was not reapplied after Load")
	}
	if !ctrl.Loop.Peek() {
		t.Fatal("Loop signal lost across Load")
	}
	ctrl.SetLoop(false)
	if ctrl.Loop.Peek() {
		t.Fatal("SetLoop(false) did not update Loop signal")
	}

	// Screenshot of a loaded mock source produces a valid PNG.
	shot := filepath.Join(t.TempDir(), "nested", "frame.png")
	if err := ctrl.Screenshot(shot); err != nil {
		t.Fatalf("Screenshot: %v", err)
	}
	f, err := os.Open(shot)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(f)
	f.Close()
	if err != nil {
		t.Fatalf("screenshot is not a valid PNG: %v", err)
	}
	if bounds := img.Bounds(); bounds.Dx() != 640 || bounds.Dy() != 360 {
		t.Fatalf("screenshot bounds = %v, want 640x360", bounds)
	}

	// A fresh mock backend without media still writes a dark fallback PNG.
	empty := NewMockBackend()
	defer empty.Close()
	fallback := filepath.Join(t.TempDir(), "fallback.png")
	if err := empty.Screenshot(fallback); err != nil {
		t.Fatalf("fallback Screenshot: %v", err)
	}
	ff, err := os.Open(fallback)
	if err != nil {
		t.Fatal(err)
	}
	fimg, err := png.Decode(ff)
	ff.Close()
	if err != nil {
		t.Fatalf("fallback screenshot invalid: %v", err)
	}
	if bounds := fimg.Bounds(); bounds.Dx() != 320 || bounds.Dy() != 180 {
		t.Fatalf("fallback bounds = %v, want 320x180", bounds)
	}
}

type hwdecBackend struct {
	*MockBackend
	modes []string
	err   error
}

func (b *hwdecBackend) SetHWDec(mode string) error {
	b.modes = append(b.modes, mode)
	return b.err
}

func TestControllerAndHybridHWDec(t *testing.T) {
	b := &hwdecBackend{MockBackend: NewMockBackend()}
	ctrl := NewController(b)
	defer ctrl.Close()
	ctrl.SetHWDec("no")
	ctrl.SetHWDec("auto")
	if len(b.modes) != 2 || b.modes[0] != "no" || b.modes[1] != "auto" {
		t.Fatalf("controller hwdec modes = %v", b.modes)
	}

	var real *hwdecBackend
	h := NewHybridBackend(NewMockBackend(), func() (Backend, error) {
		real = &hwdecBackend{MockBackend: NewMockBackend()}
		return real, nil
	})
	defer h.Close()
	if err := h.SetHWDec("no"); err != nil {
		t.Fatal(err)
	}
	if real != nil {
		t.Fatal("real backend created too early")
	}
	if err := h.Load(MediaSource{ID: "real", PathOrURL: "file:///sample.mp4"}); err != nil {
		t.Fatal(err)
	}
	if real == nil || len(real.modes) != 1 || real.modes[0] != "no" {
		t.Fatalf("stored hwdec not applied after lazy init: %+v", real)
	}
	if err := h.SetHWDec("auto"); err != nil {
		t.Fatal(err)
	}
	if len(real.modes) != 2 || real.modes[1] != "auto" {
		t.Fatalf("hwdec not forwarded to initialized backend: %v", real.modes)
	}
}

func TestControllerBackgroundAudioOnly(t *testing.T) {
	b, eng, _ := newMockRig()
	ctrl := NewController(b)
	defer ctrl.Close()

	tt := ui.NewTesterWith(func() {
		ui.Video(ctrl.VideoPlayer()).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill))
	}, 320, 180, ui.TesterOptions{})
	defer tt.Close()
	eng.mu.Lock()
	eng.now = tt.Now
	eng.mu.Unlock()

	src := MediaSource{ID: "vod-audio", Kind: KindVOD, Duration: 60 * time.Second, AspectRatio: 16.0 / 9.0}
	if err := ctrl.Load(src); err != nil {
		t.Fatalf("Load: %v", err)
	}
	tt.Frame()
	if st := ctrl.Status.Peek(); st != Playing {
		t.Fatalf("Status = %v, want Playing", st)
	}
	tt.Advance(2 * time.Second)
	near(t, ctrl.Position.Peek(), 2*time.Second, 120*time.Millisecond, "Position after 2s")
	renderedPlaying := eng.rendered
	if renderedPlaying <= 1 {
		t.Fatalf("rendered frames = %d, want animation frames while playing", renderedPlaying)
	}

	// Audio-only keeps the clock running but renders no new frames.
	ctrl.SetAudioOnly(true)
	if !ctrl.AudioOnly.Peek() || !ctrl.Diag.Peek().AudioOnly {
		t.Fatal("AudioOnly signals did not turn on")
	}
	tt.Frame()
	renderedAudio := eng.rendered
	posBefore := eng.Position()
	tt.Advance(3 * time.Second)
	near(t, eng.Position(), posBefore+3*time.Second, 120*time.Millisecond, "audio clock while AudioOnly")
	if eng.rendered != renderedAudio {
		t.Fatalf("audio-only rendered %d frames, want 0", eng.rendered-renderedAudio)
	}
	if st := ctrl.Status.Peek(); st != Playing {
		t.Fatalf("Status while AudioOnly = %v, want Playing", st)
	}

	// Turning video back on renders at the current audio position.
	ctrl.SetAudioOnly(false)
	if ctrl.AudioOnly.Peek() || ctrl.Diag.Peek().AudioOnly {
		t.Fatal("AudioOnly signals did not turn off")
	}
	tt.Advance(100 * time.Millisecond)
	if eng.rendered <= renderedAudio {
		t.Fatalf("rendered frames after AudioOnly off = %d, want increase over %d", eng.rendered, renderedAudio)
	}
	near(t, ctrl.Position.Peek(), eng.Position(), 50*time.Millisecond, "Position signal synced after AudioOnly off")
	renderedResumed := eng.rendered
	tt.Advance(1 * time.Second)
	if eng.rendered <= renderedResumed {
		t.Fatalf("rendered frames while resumed = %d, want animation frames", eng.rendered)
	}
	near(t, ctrl.Position.Peek(), 6*time.Second, 180*time.Millisecond, "Position after background interval")

	// Pause stops both the clock and frame rendering.
	ctrl.Pause()
	if st := ctrl.Status.Peek(); st != Paused {
		t.Fatalf("Status after Pause = %v, want Paused", st)
	}
	tt.Frame()
	pausedPos := eng.Position()
	pausedRendered := eng.rendered
	tt.Advance(1 * time.Second)
	if eng.Position() != pausedPos {
		t.Fatalf("paused Position advanced from %v to %v", pausedPos, eng.Position())
	}
	if eng.rendered != pausedRendered {
		t.Fatalf("paused engine rendered %d frames, want 0", eng.rendered-pausedRendered)
	}
}

func TestControllerSwitchSourceAndAttachment(t *testing.T) {
	b, eng, _ := newMockRig()
	ctrl := NewController(b)
	defer ctrl.Close()

	showVideo := ui.NewSignal(true)
	tt := ui.NewTesterWith(func() {
		ui.Show(showVideo, func() {
			ui.Video(ctrl.VideoPlayer()).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill))
		})
	}, 320, 180, ui.TesterOptions{})
	defer tt.Close()
	eng.mu.Lock()
	eng.now = tt.Now
	eng.mu.Unlock()

	srcA := MediaSource{ID: "a", Title: "A", Kind: KindVOD, Duration: 30 * time.Second, AspectRatio: 16.0 / 9.0}
	if err := ctrl.Load(srcA); err != nil {
		t.Fatalf("Load A: %v", err)
	}
	tt.Frame()
	tt.Advance(2 * time.Second)
	near(t, ctrl.Position.Peek(), 2*time.Second, 120*time.Millisecond, "A Position")

	// Loading another source replaces the timeline, size and state cleanly.
	srcB := MediaSource{ID: "b", Title: "B", Kind: KindVOD, Duration: 8 * time.Second, StartAt: 1 * time.Second, AspectRatio: 9.0 / 16.0}
	if err := ctrl.Load(srcB); err != nil {
		t.Fatalf("Load B: %v", err)
	}
	if got := ctrl.Source.Peek().ID; got != "b" {
		t.Fatalf("Source after switch = %q, want b", got)
	}
	if got := ctrl.Position.Peek(); got != 1*time.Second {
		t.Fatalf("B Position = %v, want 1s", got)
	}
	if got := ctrl.Duration.Peek(); got != 8*time.Second {
		t.Fatalf("B Duration = %v, want 8s", got)
	}
	if diag := ctrl.Diag.Peek(); diag.Width != 360 || diag.Height != 640 {
		t.Fatalf("B Diag = %dx%d, want portrait 360x640", diag.Width, diag.Height)
	}
	tt.Frame()
	tt.Advance(1 * time.Second)
	near(t, ctrl.Position.Peek(), 2*time.Second, 120*time.Millisecond, "B Position after 1s")

	// Detaching the Video (switching to another tab) keeps background audio
	// playing without rendering frames; reattaching resumes drawing.
	showVideo.Set(false)
	tt.Frame()
	renderedDetached := eng.rendered
	detachedPos := eng.Position()
	tt.Advance(1 * time.Second)
	if eng.Position() <= detachedPos {
		t.Fatalf("detached engine stopped advancing: %v -> %v", detachedPos, eng.Position())
	}
	if eng.rendered != renderedDetached {
		t.Fatalf("detached engine rendered %d frames, want 0", eng.rendered-renderedDetached)
	}
	showVideo.Set(true)
	tt.Frame()
	renderedAttached := eng.rendered
	tt.Advance(200 * time.Millisecond)
	if eng.rendered <= renderedAttached {
		t.Fatalf("reattached engine rendered no frames (%d)", eng.rendered)
	}
	near(t, ctrl.Position.Peek(), eng.Position(), 60*time.Millisecond, "Position after reattach")

	// A short source reaches Ended, and TogglePlay restarts it from 0.
	srcC := MediaSource{ID: "c", Title: "C", Kind: KindVOD, Duration: 2 * time.Second, AspectRatio: 21.0 / 9.0}
	if err := ctrl.Load(srcC); err != nil {
		t.Fatalf("Load C: %v", err)
	}
	if diag := ctrl.Diag.Peek(); diag.Width != 640 || diag.Height != 274 {
		t.Fatalf("C Diag = %dx%d, want 640x274 ultrawide", diag.Width, diag.Height)
	}
	tt.Frame()
	tt.Advance(3 * time.Second)
	if st := ctrl.Status.Peek(); st != Ended {
		t.Fatalf("Status after end = %v, want Ended", st)
	}
	if got := ctrl.Position.Peek(); got != 2*time.Second {
		t.Fatalf("Ended Position = %v, want 2s", got)
	}
	ctrl.TogglePlay()
	if st := ctrl.Status.Peek(); st != Playing {
		t.Fatalf("Status after replay = %v, want Playing", st)
	}
	tt.Frame()
	tt.Advance(1 * time.Second)
	near(t, ctrl.Position.Peek(), 1*time.Second, 120*time.Millisecond, "Replay Position")

	// Loading a different source after Ended must keep its own StartAt
	// instead of letting the stale Ended state rewind it to 0.
	tt.Advance(2 * time.Second)
	if st := ctrl.Status.Peek(); st != Ended {
		t.Fatalf("Status after second end = %v, want Ended", st)
	}
	srcD := MediaSource{ID: "d", Title: "D", Kind: KindVOD, Duration: 10 * time.Second, StartAt: 3 * time.Second, AspectRatio: 16.0 / 9.0}
	if err := ctrl.Load(srcD); err != nil {
		t.Fatalf("Load D: %v", err)
	}
	if got := ctrl.Position.Peek(); got != 3*time.Second {
		t.Fatalf("D Position after ended->load = %v, want StartAt 3s", got)
	}
	if st := ctrl.Status.Peek(); st != Playing {
		t.Fatalf("D Status = %v, want Playing", st)
	}
	tt.Frame()
	tt.Advance(1 * time.Second)
	near(t, ctrl.Position.Peek(), 4*time.Second, 120*time.Millisecond, "D Position after 1s")
}

type diagnosticsBackend struct {
	*MockBackend
	diag Diagnostics
}

func (b *diagnosticsBackend) Diagnostics() Diagnostics { return b.diag }

func TestVideoSizeAndDiagnosticsThrottle(t *testing.T) {
	b := &diagnosticsBackend{NewMockBackend(), Diagnostics{Width: 640, Height: 360, FPS: 24}}
	c := NewController(b)
	defer c.Close()
	if got := c.VideoSize.Peek(); got != (VideoSize{640, 360}) {
		t.Fatal(got)
	}
	if err := c.Load(MediaSource{Duration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 60; i++ {
		b.diag.FPS = 24 + float64(i)
		c.sync()
	}
	if got := c.Diag.Peek().FPS; got != 24 {
		t.Fatalf("FPS escaped throttle: %v", got)
	}
	b.diag.Width, b.diag.Height = 1280, 720
	c.sync()
	if got := c.VideoSize.Peek(); got != (VideoSize{1280, 720}) || c.Diag.Peek() != b.diag {
		t.Fatalf("resize delayed: %v %+v", got, c.Diag.Peek())
	}
	b.diag.FPS = 30
	c.Pause()
	if c.Diag.Peek() != b.diag {
		t.Fatal("status change delayed")
	}
	b.diag.FPS = 60
	c.lastDiagAt = time.Now().Add(-250 * time.Millisecond)
	c.sync()
	if c.Diag.Peek() != b.diag {
		t.Fatal("stale diagnostics after throttle interval")
	}
	b.diag.FPS = 50
	c.SetRenderQuality("lite")
	if c.Diag.Peek() != b.diag {
		t.Fatal("quality change delayed")
	}
}

type closeOrderEngine struct {
	*MockEngine
	calls []string
}

func (e *closeOrderEngine) SetOnFrame(f func()) {
	if f == nil {
		e.calls = append(e.calls, "observer")
	}
	e.MockEngine.SetOnFrame(f)
}
func (e *closeOrderEngine) SetWake(f func()) {
	if f == nil {
		e.calls = append(e.calls, "wake")
	}
	e.MockEngine.SetWake(f)
}
func (e *closeOrderEngine) Close() error {
	e.calls = append(e.calls, "engine")
	return e.MockEngine.Close()
}

type closeOrderBackend struct {
	*MockBackend
	eng *closeOrderEngine
}

func (b *closeOrderBackend) Engine() ui.VideoEngine { return b.eng }
func (b *closeOrderBackend) Close() error {
	b.eng.calls = append(b.eng.calls, "backend")
	return nil
}

func TestControllerCloseOrder(t *testing.T) {
	mock := NewMockBackend()
	eng := &closeOrderEngine{MockEngine: mock.engine}
	c := NewController(&closeOrderBackend{mock, eng})
	eng.calls = nil
	for range 2 {
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(eng.calls, []string{"observer", "wake", "engine", "backend"}) {
		t.Fatalf("close order: %v", eng.calls)
	}
}

func TestControllerPoolWarmSwitchRestoresPositionAndSettings(t *testing.T) {
	pool, all, clk := newPoolRig(3)
	ctrl := NewController(pool)
	defer ctrl.Close()

	srcA := MediaSource{ID: "a", Title: "A", Kind: KindVOD, Duration: 60 * time.Second, AspectRatio: 16.0 / 9.0}
	srcB := MediaSource{ID: "b", Title: "B", Kind: KindVOD, Duration: 60 * time.Second, AspectRatio: 16.0 / 9.0}
	if err := ctrl.Load(srcA); err != nil {
		t.Fatalf("Load A: %v", err)
	}
	if !ctrl.HasWarmSlot("a") {
		t.Fatal("A should be warm after Load")
	}
	pool.Engine().Play()
	clk.Advance(3 * time.Second)
	ctrl.sync()
	near(t, ctrl.Position.Peek(), 3*time.Second, time.Millisecond, "A position")

	// Loading B directly creates/activates its own slot and keeps A warm.
	if err := ctrl.Load(srcB); err != nil {
		t.Fatalf("Load B: %v", err)
	}
	if !ctrl.HasWarmSlot("b") || !ctrl.HasWarmSlot("a") {
		t.Fatalf("warm slots after Load B: a=%v b=%v", ctrl.HasWarmSlot("a"), ctrl.HasWarmSlot("b"))
	}
	if ctrl.Status.Peek() != Playing {
		t.Fatalf("Status after Load B = %v, want Playing", ctrl.Status.Peek())
	}
	pool.Engine().Play()
	clk.Advance(2 * time.Second)
	ctrl.sync()
	near(t, ctrl.Position.Peek(), 2*time.Second, time.Millisecond, "B position")

	// Change playback settings while B is active; they must follow us to A.
	ctrl.SetVolume(0.35)
	ctrl.ToggleMute()
	ctrl.SetRate(1.5)
	ctrl.SetLoop(true)

	if !ctrl.ActivateSlot("a") {
		t.Fatal("ActivateSlot(a) should hit warm slot")
	}
	if got := ctrl.Source.Peek().ID; got != "a" {
		t.Fatalf("Source after warm switch = %q, want a", got)
	}
	if st := ctrl.Status.Peek(); st != Paused {
		t.Fatalf("Status after warm switch = %v, want Paused", st)
	}
	near(t, ctrl.Position.Peek(), 3*time.Second, time.Millisecond, "A restored position")
	if ctrl.ErrText.Peek() != "" {
		t.Fatalf("ErrText = %q, want empty", ctrl.ErrText.Peek())
	}
	a := (*all)[0]
	b := (*all)[1]
	if a.loadCount != 1 {
		t.Fatalf("A reloaded on warm hit: loadCount=%d", a.loadCount)
	}
	aPos := a.Engine().Position()
	a.eng.mu.Lock()
	aVol, aMuted, aRate, aLoop, aWantPlay := a.eng.volume, a.eng.muted, a.eng.rate, a.eng.loop, a.eng.wantPlay
	a.eng.mu.Unlock()
	if aPos != 3*time.Second {
		t.Fatalf("A engine position = %v, want 3s", aPos)
	}
	if aVol != 0.35 || !aMuted || aRate != 1.5 || !aLoop {
		t.Fatalf("A settings = vol:%v muted:%v rate:%v loop:%v", aVol, aMuted, aRate, aLoop)
	}
	if aWantPlay {
		t.Fatal("A should stay paused after warm activation")
	}
	b.eng.mu.Lock()
	bPaused := !b.eng.wantPlay
	bWake, bFrame := b.eng.wake, b.eng.onFrame
	b.eng.mu.Unlock()
	if !bPaused {
		t.Fatal("B should be paused while A is active")
	}
	if bWake != nil || bFrame != nil {
		t.Fatal("B callbacks should be detached while A is active")
	}

	// Resuming A continues from the preserved position.
	ctrl.Play()
	pool.Engine().Play()
	clk.Advance(1 * time.Second)
	ctrl.sync()
	near(t, ctrl.Position.Peek(), 4500*time.Millisecond, time.Millisecond, "A position after resume at 1.5x")

	// Returning to B restores its exact position and keeps settings in sync.
	if !ctrl.ActivateSlot("b") {
		t.Fatal("ActivateSlot(b) should hit warm slot")
	}
	if got := ctrl.Source.Peek().ID; got != "b" {
		t.Fatalf("Source = %q, want b", got)
	}
	if st := ctrl.Status.Peek(); st != Paused {
		t.Fatalf("B status after warm switch = %v, want Paused", st)
	}
	near(t, ctrl.Position.Peek(), 2*time.Second, time.Millisecond, "B restored position")
	if b.loadCount != 1 {
		t.Fatalf("B reloaded on warm hit: loadCount=%d", b.loadCount)
	}
	b.eng.mu.Lock()
	bVol, bMuted, bRate, bLoop := b.eng.volume, b.eng.muted, b.eng.rate, b.eng.loop
	b.eng.mu.Unlock()
	if bVol != 0.35 || !bMuted || bRate != 1.5 || !bLoop {
		t.Fatalf("B settings after reactivation = vol:%v muted:%v rate:%v loop:%v", bVol, bMuted, bRate, bLoop)
	}
}

func TestControllerPoolLRUAndDropAndShrink(t *testing.T) {
	pool, all, clk := newPoolRig(3)
	ctrl := NewController(pool)
	defer ctrl.Close()

	for _, id := range []string{"a", "b", "c"} {
		if err := ctrl.Load(poolVOD(id, 60*time.Second)); err != nil {
			t.Fatalf("Load %s: %v", id, err)
		}
	}
	if pool.SlotCount() != 3 {
		t.Fatalf("SlotCount = %d, want 3", pool.SlotCount())
	}
	if !ctrl.ActivateSlot("a") {
		t.Fatal("ActivateSlot(a) should hit")
	}
	// A is MRU, B is LRU; loading D evicts B while keeping A, C, D.
	if err := ctrl.Load(poolVOD("d", 60*time.Second)); err != nil {
		t.Fatal(err)
	}
	if !ctrl.HasWarmSlot("a") || !ctrl.HasWarmSlot("c") || !ctrl.HasWarmSlot("d") {
		t.Fatalf("warm after eviction: a=%v c=%v d=%v", ctrl.HasWarmSlot("a"), ctrl.HasWarmSlot("c"), ctrl.HasWarmSlot("d"))
	}
	if ctrl.HasWarmSlot("b") {
		t.Fatal("B should have been evicted")
	}
	if b := (*all)[1]; b.stopCount != 1 {
		t.Fatalf("evicted B stopCount = %d, want 1", b.stopCount)
	}

	// DropSlot removes a warm slot immediately and closes it off-thread.
	c := (*all)[2]
	ctrl.DropSlot("c")
	pool.closing.Wait()
	if ctrl.HasWarmSlot("c") || c.closeCount != 1 {
		t.Fatalf("DropSlot(c): has=%v closeCount=%d", ctrl.HasWarmSlot("c"), c.closeCount)
	}

	// SetMaxSlots(1) closes inactive warm A while leaving active D playing.
	pool.Engine().Play()
	clk.Advance(1 * time.Second)
	before := pool.Engine().Position()
	ctrl.SetMaxSlots(1)
	pool.closing.Wait()
	if pool.SlotCount() != 1 || ctrl.HasWarmSlot("a") || !ctrl.HasWarmSlot("d") {
		t.Fatalf("after SetMaxSlots(1): slots=%d a=%v d=%v", pool.SlotCount(), ctrl.HasWarmSlot("a"), ctrl.HasWarmSlot("d"))
	}
	a := (*all)[0]
	if a.closeCount != 1 {
		t.Fatalf("inactive A closeCount = %d, want 1", a.closeCount)
	}
	clk.Advance(1 * time.Second)
	if got := pool.Engine().Position(); got <= before {
		t.Fatalf("active D stopped playing after shrink: %v -> %v", before, got)
	}
}

func TestControllerPoolMethodsNoopOnPlainBackend(t *testing.T) {
	b, _, _ := newMockRig()
	ctrl := NewController(b)
	defer ctrl.Close()
	if ctrl.ActivateSlot("x") {
		t.Fatal("ActivateSlot should be false on non-pool backend")
	}
	if ctrl.HasWarmSlot("x") {
		t.Fatal("HasWarmSlot should be false on non-pool backend")
	}
	ctrl.DropSlot("x")
	ctrl.SetMaxSlots(2)
	if err := ctrl.Load(poolVOD("plain", 10*time.Second)); err != nil {
		t.Fatal(err)
	}
	if ctrl.Status.Peek() != Playing {
		t.Fatalf("plain backend broken after pool no-ops: %v", ctrl.Status.Peek())
	}
}

func TestStutterDiagnosis(t *testing.T) {
	if kind, _ := (Diagnostics{FPS: 60, ActualFPS: 59.8, CacheDurationSec: 3.2}).StutterDiagnosis(true); kind != StutterNone {
		t.Fatalf("healthy stream = %v, want StutterNone", kind)
	}
	if kind, _ := (Diagnostics{PausedForCache: true, BufferingPct: 40}).StutterDiagnosis(true); kind != StutterNetwork {
		t.Fatalf("paused-for-cache = %v, want StutterNetwork", kind)
	}
	if kind, _ := (Diagnostics{BufferingPct: 65}).StutterDiagnosis(false); kind != StutterNetwork {
		t.Fatalf("buffering pct = %v, want StutterNetwork", kind)
	}
	if kind, _ := (Diagnostics{CacheDurationSec: 0.3, CacheSpeedBps: 200_000, VideoBitrateBps: 4_000_000}).StutterDiagnosis(true); kind != StutterNetwork {
		t.Fatalf("slow live download = %v, want StutterNetwork", kind)
	}
	if kind, _ := (Diagnostics{CacheDurationSec: 3.0, RecentDrops: 5}).StutterDiagnosis(true); kind != StutterLocal {
		t.Fatalf("recent drops = %v, want StutterLocal", kind)
	}
	if kind, _ := (Diagnostics{FPS: 60, ActualFPS: 38, CacheDurationSec: 2.5}).StutterDiagnosis(true); kind != StutterLocal {
		t.Fatalf("low actual fps = %v, want StutterLocal", kind)
	}
}
