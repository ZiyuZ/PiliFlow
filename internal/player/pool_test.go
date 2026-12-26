package player

import (
	"testing"
	"time"
)

type poolTestBackend struct {
	*MockBackend
	eng *MockEngine
	clk *testClock

	loadCount  int
	stopCount  int
	closeCount int

	hwdecModes   []string
	qualityModes []string
}

func (b *poolTestBackend) Load(src MediaSource) error {
	b.loadCount++
	return b.MockBackend.Load(src)
}

func (b *poolTestBackend) Stop() {
	b.stopCount++
	b.MockBackend.Stop()
}

func (b *poolTestBackend) Close() error {
	b.closeCount++
	return b.MockBackend.Close()
}

func (b *poolTestBackend) SetHWDec(mode string) error {
	b.hwdecModes = append(b.hwdecModes, mode)
	return nil
}

func (b *poolTestBackend) SetRenderQuality(mode string) error {
	b.qualityModes = append(b.qualityModes, mode)
	return nil
}

func newPoolRig(maxSlots int) (*PoolBackend, *[]*poolTestBackend, *testClock) {
	clk := &testClock{t: time.Unix(1_700_000_000, 0)}
	var all []*poolTestBackend
	pool := NewPoolBackend(maxSlots, func() Backend {
		b := NewMockBackend()
		b.engine.now = clk.Now
		tb := &poolTestBackend{MockBackend: b, eng: b.engine, clk: clk}
		all = append(all, tb)
		return tb
	})
	return pool, &all, clk
}

func poolVOD(id string, dur time.Duration) MediaSource {
	return MediaSource{ID: id, Title: id, Kind: KindVOD, Duration: dur, AspectRatio: 16.0 / 9.0}
}

func TestReactivateCurrentSlotPreservesIntent(t *testing.T) {
	p, _, _ := newPoolRig(2)
	c := NewController(p)
	defer c.Close()
	if err := c.Load(poolVOD("same", time.Minute)); err != nil {
		t.Fatal(err)
	}
	if !c.ActivateSlot("same") || c.Status.Peek() != Playing || !c.playing {
		t.Fatal(c.Status.Peek())
	}
	c.Pause()
	if !c.ActivateSlot("same") || c.Status.Peek() != Paused || c.playing {
		t.Fatal(c.Status.Peek())
	}
}

func TestPoolRepublishesStoppedFrameOnce(t *testing.T) {
	pool, _, clk := newPoolRig(2)
	defer pool.Close()
	eng := pool.Engine()
	for _, id := range []string{"a", "b"} {
		if err := pool.Load(poolVOD(id, time.Minute)); err != nil {
			t.Fatal(err)
		}
		eng.Seek(time.Minute)
		if _, changed, ok := eng.Frame(clk.Now()); !ok || !changed {
			t.Fatal("missing first picture", id)
		}
	}
	if !pool.Activate("a") {
		t.Fatal("lost warm slot")
	}
	for _, want := range []bool{true, false} {
		if _, changed, ok := eng.Frame(clk.Now()); !ok || changed != want {
			t.Fatal("republish", changed, ok, want)
		}
	}
}

type slowCloseBackend struct {
	*MockBackend
	release chan struct{}
}

func (b *slowCloseBackend) Close() error {
	<-b.release
	return b.MockBackend.Close()
}

func TestBackgroundDropDoesNotWaitForDecoder(t *testing.T) {
	release := make(chan struct{})
	pool := NewPoolBackend(2, func() Backend { return &slowCloseBackend{NewMockBackend(), release} })
	defer pool.Close()
	defer close(release)
	for _, key := range []string{"a", "b"} {
		if err := pool.Load(poolVOD(key, time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan struct{})
	go func() { pool.Drop("a"); close(done) }()
	select {
	case <-done:
		if pool.HasSlot("a") || pool.ActiveSource().ID != "b" {
			t.Fatal("drop changed active slot")
		}
	case <-time.After(time.Second):
		t.Fatal("background close blocked the caller")
	}
}

func TestPoolWarmSwitchPreservesPosition(t *testing.T) {
	pool, all, clk := newPoolRig(3)
	defer pool.Close()

	var wakes, frames int
	pool.Engine().SetWake(func() { wakes++ })
	pool.Engine().(frameObserver).SetOnFrame(func() { frames++ })

	if err := pool.Load(poolVOD("a", 60*time.Second)); err != nil {
		t.Fatal(err)
	}
	pool.Engine().Play()
	clk.Advance(5 * time.Second)
	if got := pool.Engine().Position(); got != 5*time.Second {
		t.Fatalf("A position = %v, want 5s", got)
	}
	if _, _, ok := pool.Engine().Frame(clk.Now()); !ok {
		t.Fatal("Frame returned no picture while A active")
	}

	if pool.Activate("b") {
		t.Fatal("Activate(b) should miss")
	}
	if !pool.HasSlot("a") || pool.HasSlot("b") {
		t.Fatalf("after miss: HasSlot(a)=%v HasSlot(b)=%v", pool.HasSlot("a"), pool.HasSlot("b"))
	}
	a := (*all)[0]
	a.eng.mu.Lock()
	aPaused := !a.eng.wantPlay
	aWake, aFrame := a.eng.wake, a.eng.onFrame
	a.eng.mu.Unlock()
	if !aPaused {
		t.Fatal("A should be paused when switching away")
	}
	if aWake != nil || aFrame != nil {
		t.Fatalf("outgoing slot callbacks not cleared: wake=%v onFrame=%v", aWake != nil, aFrame != nil)
	}
	aPos := a.Engine().Position()
	if aPos != 5*time.Second {
		t.Fatalf("A position while backgrounded = %v, want 5s", aPos)
	}

	if err := pool.Load(poolVOD("b", 60*time.Second)); err != nil {
		t.Fatal(err)
	}
	if pool.ActiveSource().ID != "b" {
		t.Fatalf("ActiveSource = %q, want b", pool.ActiveSource().ID)
	}
	pool.Engine().Play()
	clk.Advance(2 * time.Second)
	if got := pool.Engine().Position(); got != 2*time.Second {
		t.Fatalf("B position = %v, want 2s", got)
	}
	if wakes == 0 || frames == 0 {
		t.Fatalf("callbacks did not fire: wakes=%d frames=%d", wakes, frames)
	}

	// Returning to A hits the warm slot without reloading and keeps B paused.
	if !pool.Activate("a") {
		t.Fatal("Activate(a) should hit warm slot")
	}
	if !pool.HasSlot("b") {
		t.Fatal("B should remain warm after switching back to A")
	}
	if got := pool.Engine().Position(); got != 5*time.Second {
		t.Fatalf("A position after warm hit = %v, want 5s", got)
	}
	if a.loadCount != 1 {
		t.Fatalf("A was reloaded: loadCount=%d, want 1", a.loadCount)
	}
	if pool.ActiveSource().ID != "a" {
		t.Fatalf("ActiveSource after hit = %q, want a", pool.ActiveSource().ID)
	}
	b := (*all)[1]
	b.eng.mu.Lock()
	bPaused := !b.eng.wantPlay
	bWake, bFrame := b.eng.wake, b.eng.onFrame
	b.eng.mu.Unlock()
	if !bPaused {
		t.Fatal("B should be paused after switching to A")
	}
	if bWake != nil || bFrame != nil {
		t.Fatalf("B callbacks not cleared: wake=%v onFrame=%v", bWake != nil, bFrame != nil)
	}
	if got := b.Engine().Position(); got != 2*time.Second {
		t.Fatalf("B position while backgrounded = %v, want 2s", got)
	}
	a.eng.mu.Lock()
	aActiveWake, aActiveFrame := a.eng.wake, a.eng.onFrame
	a.eng.mu.Unlock()
	if aActiveWake == nil || aActiveFrame == nil {
		t.Fatal("A callbacks were not re-attached on warm hit")
	}

	// And back to B preserves its exact position too.
	if !pool.Activate("b") {
		t.Fatal("Activate(b) should hit warm slot")
	}
	if got := pool.Engine().Position(); got != 2*time.Second {
		t.Fatalf("B position after warm hit = %v, want 2s", got)
	}
	if b.loadCount != 1 {
		t.Fatalf("B was reloaded: loadCount=%d, want 1", b.loadCount)
	}
}

func TestPoolLRUEvictionKeepsTouchedSlot(t *testing.T) {
	pool, all, _ := newPoolRig(3)
	defer pool.Close()
	for _, id := range []string{"a", "b", "c"} {
		if err := pool.Load(poolVOD(id, 60*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if pool.SlotCount() != 3 {
		t.Fatalf("SlotCount = %d, want 3", pool.SlotCount())
	}
	// Touch A so B becomes the least-recently-used inactive slot.
	if !pool.Activate("a") {
		t.Fatal("Activate(a) should hit")
	}
	if err := pool.Load(poolVOD("d", 60*time.Second)); err != nil {
		t.Fatal(err)
	}
	if pool.SlotCount() != 3 {
		t.Fatalf("SlotCount after eviction = %d, want 3", pool.SlotCount())
	}
	if len(*all) != 3 {
		t.Fatalf("factory created %d backends, want 3 (evicted backend should be reused)", len(*all))
	}
	if !pool.HasSlot("a") || !pool.HasSlot("c") || !pool.HasSlot("d") {
		t.Fatalf("expected A, C, D warm: a=%v c=%v d=%v", pool.HasSlot("a"), pool.HasSlot("c"), pool.HasSlot("d"))
	}
	if pool.HasSlot("b") {
		t.Fatal("B should have been evicted as LRU")
	}
	b := (*all)[1]
	if b.stopCount != 1 {
		t.Fatalf("evicted B stopCount = %d, want 1", b.stopCount)
	}
	if b.loadCount != 2 {
		t.Fatalf("reused B backend loadCount = %d, want 2", b.loadCount)
	}
	if pool.ActiveSource().ID != "d" {
		t.Fatalf("ActiveSource = %q, want d", pool.ActiveSource().ID)
	}
}

func TestPoolSetMaxSlotsShrinksInactiveSlots(t *testing.T) {
	pool, all, clk := newPoolRig(3)
	defer pool.Close()
	for _, id := range []string{"a", "b", "c"} {
		if err := pool.Load(poolVOD(id, 60*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if !pool.Activate("a") {
		t.Fatal("Activate(a) should hit")
	}
	pool.Engine().Play()
	clk.Advance(1 * time.Second)
	posBefore := pool.Engine().Position()

	pool.SetMaxSlots(1)
	pool.closing.Wait()
	if pool.SlotCount() != 1 {
		t.Fatalf("SlotCount after SetMaxSlots(1) = %d, want 1", pool.SlotCount())
	}
	if !pool.HasSlot("a") || pool.HasSlot("b") || pool.HasSlot("c") {
		t.Fatalf("wrong surviving slots: a=%v b=%v c=%v", pool.HasSlot("a"), pool.HasSlot("b"), pool.HasSlot("c"))
	}
	a, b, c := (*all)[0], (*all)[1], (*all)[2]
	if b.closeCount != 1 || c.closeCount != 1 {
		t.Fatalf("inactive close counts = b:%d c:%d, want 1/1", b.closeCount, c.closeCount)
	}
	if a.closeCount != 0 {
		t.Fatalf("active A was closed: %d", a.closeCount)
	}
	clk.Advance(1 * time.Second)
	if got := pool.Engine().Position(); got != posBefore+time.Second {
		t.Fatalf("active slot stopped playing after shrink: pos=%v want %v", got, posBefore+time.Second)
	}
	a.eng.mu.Lock()
	wantPlay := a.eng.wantPlay
	a.eng.mu.Unlock()
	if !wantPlay {
		t.Fatal("active A lost its playing state after SetMaxSlots")
	}

	// Clamp behavior.
	pool.SetMaxSlots(0)
	if pool.maxSlots != 1 {
		t.Fatalf("SetMaxSlots(0) clamped to %d, want 1", pool.maxSlots)
	}
	pool.SetMaxSlots(99)
	if pool.maxSlots != 5 {
		t.Fatalf("SetMaxSlots(99) clamped to %d, want 5", pool.maxSlots)
	}
	if p := NewPoolBackend(0, nil); p.maxSlots != 3 {
		t.Fatalf("NewPoolBackend(0) maxSlots = %d, want 3", p.maxSlots)
	}
	if p := NewPoolBackend(-2, nil); p.maxSlots != 3 {
		t.Fatalf("NewPoolBackend(-2) maxSlots = %d, want 3", p.maxSlots)
	}
	if p := NewPoolBackend(9, nil); p.maxSlots != 5 {
		t.Fatalf("NewPoolBackend(9) maxSlots = %d, want 5", p.maxSlots)
	}
}

func TestPoolCloseClosesAllLiveSlots(t *testing.T) {
	pool, all, _ := newPoolRig(3)
	for _, id := range []string{"a", "b", "c"} {
		if err := pool.Load(poolVOD(id, 60*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}
	for i, b := range *all {
		if b.closeCount != 1 {
			t.Fatalf("backend %d closeCount = %d, want 1", i, b.closeCount)
		}
	}
	if pool.SlotCount() != 0 {
		t.Fatalf("SlotCount after Close = %d, want 0", pool.SlotCount())
	}
	if err := pool.Close(); err != nil {
		t.Fatal(err)
	}
	for i, b := range *all {
		if b.closeCount != 1 {
			t.Fatalf("backend %d closed again on second Close: %d", i, b.closeCount)
		}
	}
}
