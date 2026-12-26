package player

import (
	"math"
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
