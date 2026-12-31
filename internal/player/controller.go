package player

import (
	"errors"
	"maps"
	"time"

	"github.com/egoist/mygo/ui"
)

func mediaSourceEqual(a, b MediaSource) bool {
	return a.ID == b.ID &&
		a.Buffer == b.Buffer &&
		a.Title == b.Title &&
		a.Author == b.Author &&
		a.Kind == b.Kind &&
		a.PathOrURL == b.PathOrURL &&
		a.AudioURL == b.AudioURL &&
		a.Duration == b.Duration &&
		a.StartAt == b.StartAt &&
		a.AspectRatio == b.AspectRatio &&
		maps.Equal(a.Headers, b.Headers)
}

// Controller is the single reactive playback controller the UI talks to.
// It owns one Backend and its ui.VideoPlayer, including pooled playback.
//
// Methods run on the UI thread. Commands refresh signals synchronously.
type Controller struct {
	attenuation float64
	backend     Backend
	player      *ui.VideoPlayer

	loaded        bool
	playing       bool
	closed        bool
	lastDiagAt    time.Time
	dropWindowAt  time.Time
	dropBaseTotal int
	recentDrops   int

	Source    *ui.Signal[MediaSource]
	Status    *ui.Signal[BackendStatus]
	Position  *ui.Signal[time.Duration]
	Progress  *ui.Signal[time.Duration] // 200 ms buckets, exact on seek and status transitions
	Buffered  *ui.Signal[float64]       // absolute buffered end as a fraction of duration
	Duration  *ui.Signal[time.Duration]
	Volume    *ui.Signal[float64]
	Muted     *ui.Signal[bool]
	Rate      *ui.Signal[float64]
	AudioOnly *ui.Signal[bool]
	Loop      *ui.Signal[bool]
	VideoSize *ui.Signal[VideoSize]
	Diag      *ui.Signal[Diagnostics]
	ErrText   *ui.Signal[string]
}

// NewController wraps backend and creates the ui.VideoPlayer handed to
// ui.Video.
func NewController(backend Backend) *Controller {
	if backend == nil {
		panic("player: NewController requires a Backend")
	}
	player := ui.NewEngineVideoPlayer(backend.Engine())
	d := backend.Diagnostics()
	c := &Controller{
		lastDiagAt: time.Now(),
		VideoSize:  ui.NewSignal(VideoSize{d.Width, d.Height}),
		backend:    backend,
		player:     player,
		Source:     ui.NewSignalFunc(MediaSource{}, mediaSourceEqual),
		Status:     ui.NewSignal(Idle),
		Position:   ui.NewSignal(time.Duration(0)),
		Progress:   ui.NewSignal(time.Duration(0)),
		Buffered:   ui.NewSignal(0.0),
		Duration:   ui.NewSignal(time.Duration(0)),
		Volume:     ui.NewSignal(player.Volume()),
		Muted:      ui.NewSignal(player.Muted()),
		Rate:       ui.NewSignal(player.Rate()),
		AudioOnly:  ui.NewSignal(false),
		Loop:       ui.NewSignal(false),
		Diag:       ui.NewSignal(d),
		ErrText:    ui.NewSignal(""),
	}
	if obs, ok := backend.Engine().(frameObserver); ok {
		obs.SetOnFrame(c.sync)
	}
	return c
}

// BindFrameUpdates keeps frame notifications out of MyGo's read-only
// window visibility effect. Sample the current engine once per pending
// batch, even if the active tab changed before the callback runs.
func (c *Controller) BindFrameUpdates(ctx *ui.Context) {
	obs, ok := c.backend.Engine().(frameObserver)
	if !ok {
		return
	}
	pending := false
	flush := func() {
		pending = false
		c.sync()
	}
	obs.SetOnFrame(func() {
		if !pending && !c.closed {
			pending = true
			ctx.Post(flush)
		}
	})
}

// VideoPlayer returns the MyGo player to pass to ui.Video.
func (c *Controller) VideoPlayer() *ui.VideoPlayer { return c.player }

// Waiting preserves the user's play/pause intent during a seek.
func (c *Controller) Waiting() bool {
	switch c.Status.Get() {
	case Loading, Buffering:
		return true
	case Playing, Paused:
		return c.Diag.Get().Seeking
	}
	return false
}

// Load replaces the active media, preserving volume, mute, rate and
// audio-only settings, and starts playback.
func (c *Controller) Load(src MediaSource) error {
	return c.load(src, true, nil)
}

// LoadPaused restores a parked source without briefly starting its audio.
func (c *Controller) LoadPaused(src MediaSource) error {
	return c.load(src, false, nil)
}

func (c *Controller) load(src MediaSource, autoplay bool, prepared *Prepared) error {
	if c.closed {
		return errors.New("player: controller is closed")
	}
	c.Source.Set(src)
	var err error
	if prepared != nil {
		c.backend.(*PoolBackend).adopt(src, prepared)
	} else {
		err = c.backend.Load(src)
	}
	if err != nil {
		c.loaded = false
		c.playing = false
		c.ErrText.Set(err.Error())
		c.Position.Set(0)
		c.Progress.Set(0)
		c.Duration.Set(0)
		c.syncDiagnostics(true)
		c.Status.Set(Error)
		return err
	}
	c.loaded = true
	c.playing = autoplay
	c.resetDropWindow()
	c.ErrText.Set("")
	c.player.SetVolume(c.Volume.Peek() * (1 - c.attenuation)).SetMuted(c.Muted.Peek()).SetRate(c.Rate.Peek())
	c.player.SetLoop(c.Loop.Peek())
	c.backend.SetAudioOnly(c.AudioOnly.Peek())
	// If the previous video ended, MyGo's player still remembers VideoEnded
	// and Play would seek to 0. Seeking to a non-zero StartAt first re-arms
	// it at this source's real start position.
	if start := c.backend.Engine().Position(); start > 0 {
		c.player.Seek(start)
	}
	if autoplay {
		c.player.Play()
	} else {
		c.player.Pause()
	}
	c.syncState(true)
	return nil
}

// Play resumes playback, or restarts from the beginning after the end.
func (c *Controller) Play() {
	c.play(true)
}

// Resume continues an interrupted source without replaying a finished one.
func (c *Controller) Resume() {
	c.play(false)
}

func (c *Controller) play(replay bool) {
	if c.closed || !c.loaded {
		return
	}
	eng := c.backend.Engine()
	st, _ := eng.State()
	if st == ui.VideoFailed {
		c.sync()
		return
	}
	// The engine can finish between frames, before the UI signals update.
	atEnd := st == ui.VideoEnded
	if !atEnd && !c.playing && c.Source.Peek().Kind == KindVOD {
		duration := eng.Duration()
		atEnd = duration > 0 && eng.Position() >= duration
	}
	if atEnd {
		if !replay {
			c.Pause()
			return
		}
		c.player.Seek(0)
	} else if ui.Untrack(c.player.Ended) && c.Source.Peek().Kind == KindVOD {
		// MyGo shares one player across pool slots. Clear the previous slot's
		// EOF before Play can rewind the newly selected slot.
		c.player.Seek(eng.Position())
	}
	c.player.Play()
	c.playing = true
	c.sync()
}

// Pause holds the picture at its current position.
func (c *Controller) Pause() {
	if c.closed || !c.loaded {
		return
	}
	c.player.Pause()
	c.playing = false
	c.sync()
}

// TogglePlay pauses a playing video and plays a paused or ended one.
func (c *Controller) TogglePlay() {
	if c.closed || !c.loaded {
		return
	}
	st, _ := c.backend.Engine().State()
	if c.playing && st != ui.VideoEnded && st != ui.VideoFailed {
		c.Pause()
		return
	}
	c.Play()
}

// Seek jumps to d, clamped to [0, Duration]. It is a no-op for live streams.
func (c *Controller) Seek(d time.Duration) {
	if c.closed || !c.loaded {
		return
	}
	if c.Source.Peek().Kind == KindLive {
		return
	}
	if d < 0 {
		d = 0
	}
	if dur := c.backend.Engine().Duration(); dur > 0 && d > dur {
		d = dur
	}
	c.player.Seek(d)
	c.syncState(true)
}

// SeekRelative moves by delta from the current position.
func (c *Controller) SeekRelative(delta time.Duration) {
	if c.closed || !c.loaded {
		return
	}
	if c.Source.Peek().Kind == KindLive {
		return
	}
	c.Seek(c.backend.Engine().Position() + delta)
}

// SetVolume sets the volume in [0, 1].
func (c *Controller) SetVolume(v float64) {
	if c.closed {
		return
	}
	if v < 0 {
		v = 0
	}
	if v > 1 {
		v = 1
	}
	c.player.SetVolume(v * (1 - c.attenuation))
	c.Volume.Set(v)
}

// SetVolumeFactor leaves the user-facing volume untouched.
func (c *Controller) SetVolumeFactor(factor float64) {
	attenuation := 1 - min(1, max(0, factor))
	if attenuation != c.attenuation {
		c.attenuation = attenuation
		c.SetVolume(c.Volume.Peek())
	}
}

// ToggleMute flips the mute state.
func (c *Controller) ToggleMute() {
	if c.closed {
		return
	}
	next := !c.player.Muted()
	c.player.SetMuted(next)
	c.Muted.Set(next)
}

// SetRate sets the playback speed; values <= 0 fall back to 1.
func (c *Controller) SetRate(r float64) {
	if c.closed {
		return
	}
	if r <= 0 {
		r = 1
	}
	c.player.SetRate(r)
	c.Rate.Set(c.player.Rate())
}

// SetHWDec changes the hardware decoding mode when the backend supports
// runtime switching.
func (c *Controller) SetHWDec(mode string) {
	if c.closed {
		return
	}
	var err error
	if setter, ok := c.backend.(hwdecSetter); ok {
		err = setter.SetHWDec(mode)
	}
	c.syncState(true)
	if err != nil {
		c.ErrText.Set(err.Error())
	}
}

// SetRenderQuality updates the local scaling/debanding quality preset
// ("lite", "standard", "high") when supported by the backend.
func (c *Controller) SetRenderQuality(mode string) {
	if c.closed {
		return
	}
	if setter, ok := c.backend.(renderQualitySetter); ok {
		if err := setter.SetRenderQuality(mode); err != nil {
			c.ErrText.Set(err.Error())
		}
	}
	c.syncState(true)
}

// SetRenderViewport informs the backend of the visible video viewport size in
// physical pixels so GPU rendering does not overshade beyond what is shown.
func (c *Controller) SetRenderViewport(w, h int) {
	if c.closed {
		return
	}
	if setter, ok := c.backend.(viewportSetter); ok {
		setter.SetRenderViewport(w, h)
	}
}

// SetVideoHidden tells the backend whether video output is currently invisible
// (for example during background audio playback or when the window is hidden)
// so it can skip GPU shader draws without unloading the video track.
func (c *Controller) SetVideoHidden(hidden bool) {
	if c.closed {
		return
	}
	if setter, ok := c.backend.(videoVisibilitySetter); ok {
		setter.SetVideoHidden(hidden)
	}
}

// SetLoop turns looping on or off and mirrors the state into Loop.
func (c *Controller) SetLoop(on bool) {
	if c.closed {
		return
	}
	c.player.SetLoop(on)
	c.Loop.Set(on)
}

// PrepareScreenshot resolves the active slot on the UI thread. The worker
// must never follow a mutable pool selection after a tab switch.
func (c *Controller) PrepareScreenshot() func(string) error {
	target := c.activeBackend()
	if !c.closed {
		switch b := target.(type) {
		case interface{ PrepareScreenshot() func(string) error }:
			return b.PrepareScreenshot()
		case *MockBackend:
			return b.Screenshot
		}
	}
	return func(string) error { return errors.New("player: screenshot unavailable") }
}

func (c *Controller) Screenshot(path string) error {
	if c.closed {
		return errors.New("player: controller is closed")
	}
	if s, ok := c.backend.(screenshotter); ok {
		return s.Screenshot(path)
	}
	return errors.New("player: screenshot unsupported")
}

// ActivateSlot reports whether key was already loaded in the pool.
func (c *Controller) ActivateSlot(key string, audioOnly bool) bool {
	if c.closed {
		return false
	}
	pool, ok := c.backend.(*PoolBackend)
	if !ok {
		return false
	}
	if pool.active != nil && key != "" && pool.active.key == key && pool.active.loaded {
		c.SetAudioOnly(audioOnly)
		c.syncState(true)
		return true
	}
	// Attach the incoming engine in its own mode. Changing the outgoing
	// engine first can reopen a parked audio stream as a full video.
	pool.audioOnly = audioOnly
	c.AudioOnly.Set(audioOnly)
	if pool.Activate(key) {
		c.Source.Set(pool.ActiveSource())
		c.loaded = true
		c.playing = false
		c.resetDropWindow()
		c.ErrText.Set("")
		// The pool has already attached the engine with the current settings.
		c.syncState(true)
		return true
	}
	c.loaded = false
	c.playing = false
	c.resetDropWindow()
	c.Source.Set(MediaSource{})
	c.Position.Set(0)
	c.Progress.Set(0)
	c.Duration.Set(0)
	c.VideoSize.Set(VideoSize{})
	c.ErrText.Set("")
	c.syncDiagnostics(true)
	c.Status.Set(Idle)
	return false
}

// DropSlot evicts key from the pool when the backend supports pooling.
func (c *Controller) DropSlot(key string) {
	if c.closed {
		return
	}
	if pool, ok := c.backend.(*PoolBackend); ok {
		pool.Drop(key)
	}
}

// SetMaxSlots updates the pool's slot budget when the backend supports pooling.
func (c *Controller) SetMaxSlots(n int) {
	if c.closed {
		return
	}
	if pool, ok := c.backend.(*PoolBackend); ok {
		pool.SetMaxSlots(n)
	}
}

// HasWarmSlot reports whether key is loaded in the keep-alive pool.
func (c *Controller) HasWarmSlot(key string) bool {
	if c.closed {
		return false
	}
	if pool, ok := c.backend.(*PoolBackend); ok {
		return pool.HasSlot(key)
	}
	return false
}

// SetAudioOnly switches background audio-only mode: video frames stop
// rendering while the audio clock keeps running.
func (c *Controller) SetAudioOnly(on bool) {
	if c.closed || c.AudioOnly.Peek() == on {
		return
	}
	c.backend.SetAudioOnly(on)
	c.AudioOnly.Set(on)
	c.syncState(true)
}

// Stop stops playback and unloads the active media, keeping Source metadata.
func (c *Controller) Stop() {
	if c.closed {
		return
	}
	c.player.Pause()
	c.playing = false
	c.loaded = false
	c.resetDropWindow()
	c.backend.Stop()
	c.Position.Set(0)
	c.Progress.Set(0)
	c.Duration.Set(0)
	c.ErrText.Set("")
	c.syncDiagnostics(true)
	c.Status.Set(Idle)
}

// CloseAsync detaches the UI player before releasing native slot resources.
func (c *Controller) CloseAsync(run func(func())) {
	if c.closed {
		return
	}
	if p, ok := c.backend.(*PoolBackend); ok {
		for _, s := range p.slots {
			p.detach(s)
		}
		p.detached = true
		_ = c.Close()
		run(func() { _ = p.releaseSlots() })
		return
	}
	_ = c.Close()
}

// Close releases the backend and player. It is idempotent.
func (c *Controller) Close() error {
	if c.closed {
		return nil
	}
	c.closed = true
	if obs, ok := c.backend.Engine().(frameObserver); ok {
		obs.SetOnFrame(nil)
	}
	c.player.Close()
	err := c.backend.Close()
	c.loaded = false
	c.playing = false
	c.Position.Set(0)
	c.Progress.Set(0)
	c.Buffered.Set(0)
	c.Status.Set(Idle)
	return err
}

// PlaybackError preserves the engine's error type for stream recovery.
func (c *Controller) PlaybackError() error {
	if c.closed || !c.loaded || c.Status.Peek() != Error {
		return nil
	}
	_, err := c.backend.Engine().State()
	return err
}

// sync mirrors the engine's current state into the reactive signals. It
// must run on the main thread.
func (c *Controller) sync() { c.syncState(false) }

func (c *Controller) resetDropWindow() {
	c.dropWindowAt = time.Time{}
	c.dropBaseTotal = 0
	c.recentDrops = 0
}

// The displayed playhead advances in whole seconds. Adding a continuously
// shrinking cache duration to it would move the buffered end backwards.
func (c *Controller) syncBuffer(d Diagnostics) {
	if d.CacheEOF && c.Buffered.Peek() == 1 {
		return
	}
	duration := c.Duration.Peek().Seconds()
	end := 0.0
	if duration > 0 {
		if d.CacheEOF {
			end = 1
		} else if d.CacheEndSec > 0 {
			end = min(1, d.CacheEndSec/duration)
		}
	}
	c.Buffered.Set(end)
}

func (c *Controller) syncDiagnostics(force bool) {
	d := c.backend.Diagnostics()
	size := VideoSize{d.Width, d.Height}
	resized := size != c.VideoSize.Peek()
	if resized {
		c.VideoSize.Set(size)
	}
	now := time.Now()
	totalDrops := d.DroppedFrames + d.DecoderDroppedFrames
	if c.dropWindowAt.IsZero() || totalDrops < c.dropBaseTotal {
		c.dropWindowAt = now
		c.dropBaseTotal = totalDrops
		c.recentDrops = 0
	} else {
		delta := totalDrops - c.dropBaseTotal
		if delta > 0 {
			c.recentDrops = delta
		}
		if now.Sub(c.dropWindowAt) >= 3*time.Second {
			c.dropWindowAt = now
			c.dropBaseTotal = totalDrops
			c.recentDrops = delta
		}
	}
	d.RecentDrops = c.recentDrops
	old := c.Diag.Peek()
	waiting := d.Seeking || c.Status.Peek() == Loading || c.Status.Peek() == Buffering
	if force || resized || old.BackendName != d.BackendName || old.RenderPath != d.RenderPath ||
		old.HWDec != d.HWDec || old.VideoCodec != d.VideoCodec || old.AudioOnly != d.AudioOnly ||
		old.Seeking != d.Seeking || old.PausedForCache != d.PausedForCache || old.CacheEOF != d.CacheEOF ||
		waiting && (old.BufferingPct != d.BufferingPct || old.CacheSpeedBps != d.CacheSpeedBps || old.CacheSpeedKnown != d.CacheSpeedKnown) ||
		!c.playing && (old.CacheDurationSec != d.CacheDurationSec || old.CacheEndSec != d.CacheEndSec) || old.RenderWidth != d.RenderWidth ||
		old.RenderHeight != d.RenderHeight || old.VideoHidden != d.VideoHidden ||
		now.Sub(c.lastDiagAt) >= 250*time.Millisecond {
		c.lastDiagAt = now
		c.syncBuffer(d)
		c.Diag.Set(d)
	}
}

func (c *Controller) syncState(force bool) {
	if c.closed || c.backend == nil {
		return
	}
	eng := c.backend.Engine()
	st, err := eng.State()
	pos := eng.Position()
	dur := eng.Duration()
	if dur < 0 {
		dur = 0
	}
	if pos < 0 {
		pos = 0
	}
	if dur > 0 && pos > dur {
		pos = dur
	}
	c.Position.Set(pos)
	c.Duration.Set(dur)
	status := c.statusFor(st)
	if err != nil {
		status = Error
	}
	const step = 200 * time.Millisecond
	changed := force || status != c.Status.Peek()
	if changed || pos/step != c.Progress.Peek()/step {
		c.Progress.Set(pos)
	}
	c.syncDiagnostics(changed)
	if err != nil {
		c.ErrText.Set(err.Error())
		c.Status.Set(Error)
		return
	}
	if c.ErrText.Peek() != "" {
		c.ErrText.Set("")
	}
	c.Status.Set(status)
}

func (c *Controller) statusFor(st ui.VideoState) BackendStatus {
	switch st {
	case ui.VideoFailed:
		return Error
	case ui.VideoLoading:
		if !c.loaded {
			return Idle
		}
		return Loading
	case ui.VideoBuffering:
		return Buffering
	case ui.VideoEnded:
		return Ended
	}
	if !c.loaded {
		return Idle
	}
	if c.playing {
		return Playing
	}
	return Paused
}

func (c *Controller) activeBackend() Backend {
	if pool, ok := c.backend.(*PoolBackend); ok && pool.active != nil {
		return pool.active.backend
	}
	return c.backend
}

// Frame stepping follows decoded timestamps, including variable-rate video.
func (c *Controller) StepFrame(back bool) error {
	if c.closed || !c.loaded || c.Source.Peek().Kind == KindLive || c.AudioOnly.Peek() {
		return nil
	}
	stepper, ok := c.activeBackend().(interface{ StepFrame(bool) error })
	if !ok {
		return errors.New("player: frame stepping unavailable")
	}
	return stepper.StepFrame(back)
}

type Tuning struct {
	Bands          [7]int
	NormalizeAudio bool
}

type tuner interface{ SetTuning(Tuning) }

func (c *Controller) SetTuning(values Tuning) {
	if backend, ok := c.backend.(tuner); ok && !c.closed {
		backend.SetTuning(values)
	}
}
