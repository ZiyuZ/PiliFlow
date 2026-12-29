package player

import (
	"math"
	"testing"
	"time"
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
