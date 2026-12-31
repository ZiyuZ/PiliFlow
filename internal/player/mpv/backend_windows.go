//go:build windows && (amd64 || arm64)

package mpv

import (
	"errors"
	"log"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"
)

var _ player.Backend = (*Backend)(nil)

// One permanent callback trampoline for all players. Never retain Go pointers
// in libmpv or call back into mpv from its render notification.
var (
	callbacks      sync.Map
	serial         atomic.Uint64
	updateCallback = windows.NewCallback(func(id uintptr) uintptr {
		if v, ok := callbacks.Load(id); ok {
			v.(*Backend).requestFrame()
		}
		return 0
	})
)

type Backend struct {
	// mu protects the requested snapshot. Only the tuning worker writes applied.
	requested, applied           player.Tuning
	pendingHWDec, pendingQuality *string
	tuningBusy                   bool
	// opMu pins native resources for each operation. Never re-enter it:
	// Close may be waiting for the write lock.
	opMu               sync.RWMutex
	closed             bool
	frameMu            sync.Mutex // serializes rendering and GPU-dependent settings
	eventMu            sync.Mutex // binds loadfile to its playlist ID before consuming START_FILE
	entryID            int64
	expectAudio        bool // separate DASH track requested for this entry
	hiddenGen          uint64
	deferredVideo      *player.MediaSource
	tracks             *cachedSource
	started            bool
	acquireTimeouts    int
	lib                *library
	handle, render, id uintptr
	gpu                *device
	pixels             []byte
	picture            ui.VideoPicture
	hasFrame           bool
	onFrame            func()
	closeOnce          sync.Once
	done               chan struct{}
	closing            atomic.Bool
	closeErr           error
	defaultAgent       string
	preview            bool

	mu          sync.Mutex
	wake        func()
	wakePending bool
	// mu guards the single pending request and the completed picture.
	draws                                  chan struct{}
	dirty                                  bool
	pendingPicture                         ui.VideoPicture
	presented, completed                   *slot
	completedAt                            time.Time
	frameEpoch                             uint64
	diag                                   player.Diagnostics
	cadence                                frameCadence
	pos, duration                          time.Duration
	viewW, viewH                           int
	videoHidden, forceRedraw, paused       bool
	audioRoute                             audioRoute
	live, loaded, buffering, ended, active bool
	failure                                error
}

func New(cfg Config) (*Backend, error) {
	l, err := openLibrary(cfg.LibraryPath)
	if err != nil {
		return nil, err
	}
	b := &Backend{lib: l, id: uintptr(serial.Add(1)), diag: player.Diagnostics{BackendName: "libmpv", HWDec: "none"}}
	ok := false
	defer func() {
		if !ok {
			b.Close()
		}
	}()
	b.handle = l.create()
	if b.handle == 0 {
		return nil, errors.New("mpv_create failed")
	}
	if cfg.HWDec == "" || cfg.HWDec == "auto" {
		cfg.HWDec = "d3d11va,auto"
	}
	options := map[string]string{
		"vo": "libmpv", "hwdec": cfg.HWDec, "hwdec-codecs": "all", "keep-open": "yes", "idle": "yes",
		"audio-pitch-correction": "yes", "osd-level": "0",
		// Keep the selected track alive across gaps between Windows endpoints.
		"audio-fallback-to-null": "yes",
		"input-default-bindings": "no", "input-vo-keyboard": "no", "pause": "yes",
		"cache": "yes", "demuxer-max-bytes": "64MiB", "demuxer-max-back-bytes": "32MiB",
		"hr-seek": "yes", "network-timeout": "15", "vd-lavc-dr": "yes",
		"demuxer-lavf-o": "reconnect=1,reconnect_streamed=1,reconnect_delay_max=3",
	}
	if cfg.Preview {
		b.preview = true
		// Preserve the native size of landscape and portrait preview tracks.
		b.viewW, b.viewH = 1280, 1280
		options["hwdec"] = "no"
		options["cache-secs"] = "2"
		options["demuxer-max-bytes"] = "1MiB"
		options["demuxer-max-back-bytes"] = "0"
	}
	for k, v := range options {
		code := l.option(b.handle, k, v)
		runtime.KeepAlive(k)
		runtime.KeepAlive(v)
		if err := l.check(k, code); err != nil {
			return nil, err
		}
	}
	// Disable built-in Lua scripts when present; slim builds compiled without
	// Lua do not register these options (MPV_ERROR_OPTION_NOT_FOUND = -5).
	const mpvErrOptionNotFound = -5
	for _, k := range []string{"ytdl", "osc"} {
		code := l.option(b.handle, k, "no")
		runtime.KeepAlive(k)
		if code != mpvErrOptionNotFound {
			if err := l.check(k, code); err != nil {
				return nil, err
			}
		}
	}
	if err := l.check("initialize", l.initialize(b.handle)); err != nil {
		return nil, err
	}
	if agent := l.readString(b.handle, "user-agent"); agent != nil {
		b.defaultAgent = windows.BytePtrToString(agent)
		l.free(agent)
		runtime.KeepAlive(agent)
	}
	if version := l.readString(b.handle, "mpv-version"); version != nil {
		b.diag.EngineVersion = windows.BytePtrToString(version)
		l.free(version)
		runtime.KeepAlive(version)
	}
	callbacks.Store(b.id, b)
	if err := l.check("register media stream", l.addStream(b.handle, "piliflow", b.id, openStream)); err != nil {
		return nil, err
	}
	// A small cover doesn't need another D3D device on every hover.
	if !cfg.Preview {
		b.gpu, err = newDevice()
		if err == nil {
			err = b.createRenderer("d3d11")
		}
	}
	if err != nil {
		log.Printf("mpv: D3D11 unavailable (%v), using software BGRA", err)
		if b.gpu != nil {
			b.gpu.close()
			b.gpu = nil
		}
	}
	if b.gpu == nil {
		if err = b.createRenderer("sw"); err != nil {
			return nil, err
		}
		if err = b.property("hwdec", "no"); err != nil {
			return nil, err
		}
	} else {
		if err := b.applyRenderQuality(cfg.RenderQuality); err != nil {
			log.Printf("mpv: render quality %q: %v", cfg.RenderQuality, err)
		}
	}
	for i, p := range properties {
		code := l.observe(b.handle, uint64(i+1), p.name, p.format)
		runtime.KeepAlive(p.name)
		if err := l.check(p.name, code); err != nil {
			return nil, err
		}
	}
	// User data 0 is reserved for device changes, independent of media loads.
	// Observing the actual list keeps file-load notifications from retriggering it.
	if err := l.check("audio-device-list", l.observe(b.handle, 0, "audio-device-list", formatNode)); err != nil {
		return nil, err
	}
	b.done = make(chan struct{})
	go b.events()
	ok = true
	return b, nil
}

func (b *Backend) Engine() ui.VideoEngine { return b }

var errClosed = errors.New("mpv closed")

func (b *Backend) enter() bool {
	b.opMu.RLock()
	if b.closed || b.closing.Load() || b.handle == 0 {
		b.opMu.RUnlock()
		return false
	}
	return true
}

func (b *Backend) SetOnFrame(f func()) {
	if !b.enter() {
		return
	}
	defer b.opMu.RUnlock()

	b.mu.Lock()
	b.onFrame = f
	b.mu.Unlock()
}

func (b *Backend) SetWake(f func()) {
	b.mu.Lock()
	if b.closing.Load() {
		f = nil
	}
	b.wake = f
	b.dirty = true
	b.wakePending = false
	active := b.active
	b.mu.Unlock()
	// A paused first frame may already be waiting before the window attaches.
	if active && f != nil {
		f()
	}
}

func (b *Backend) notify() {
	b.mu.Lock()
	b.dirty = true
	wake := b.wake
	// MyGo posts a main-thread tick for every wake. Merge property changes
	// and render callbacks until that tick samples the latest state.
	if wake == nil || b.wakePending {
		b.mu.Unlock()
		return
	}
	b.wakePending = true
	b.mu.Unlock()
	wake()
}

func (b *Backend) Interval() time.Duration { return 0 }

func (b *Backend) Diagnostics() player.Diagnostics {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.diag
}

func (b *Backend) Size() (int, int) { d := b.Diagnostics(); return dimensions(d.Width, d.Height, 0, 0) }

func (b *Backend) Position() time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.pos
}

func (b *Backend) Duration() time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.live {
		return 0
	}
	return b.duration
}

func (b *Backend) State() (ui.VideoState, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case b.failure != nil:
		return ui.VideoFailed, b.failure
	case b.ended:
		return ui.VideoEnded, nil
	case b.buffering:
		return ui.VideoBuffering, nil
	// Hidden surfaces intentionally release their picture while playback continues.
	case b.loaded && (b.hasFrame || b.diag.AudioOnly || b.videoHidden):
		return ui.VideoReady, nil
	default:
		return ui.VideoLoading, nil
	}
}

func (b *Backend) property(k, v string) error {
	code := b.lib.setString(b.handle, k, v)
	runtime.KeepAlive(k)
	runtime.KeepAlive(v)
	return b.lib.check(k, code)
}

// SetHWDec switches libmpv's hardware decoding mode at runtime. Auto maps to
// d3d11va when the D3D11 render context is active and to software otherwise.
func (b *Backend) SetHWDec(mode string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closing.Load() {
		return errClosed
	}
	b.pendingHWDec = &mode
	b.scheduleTuning()
	return nil
}

func (b *Backend) applyHWDec(mode string) error {
	b.frameMu.Lock()
	defer b.frameMu.Unlock()

	val := "d3d11va,auto"
	switch mode {
	case "", "auto":
	case "no", "none":
		val = "no"
	default:
		val = mode
	}
	if b.gpu == nil || val == "no" {
		val = "no"
	}
	if err := b.property("hwdec", val); err != nil {
		return err
	}
	b.mu.Lock()
	if val == "no" {
		b.diag.HWDec = "none"
	} else {
		b.diag.HWDec = val
	}
	b.mu.Unlock()
	return nil
}

func (b *Backend) fail(err error) {
	if err != nil {
		b.mu.Lock()
		b.failure = err
		b.mu.Unlock()
		b.notify()
	}
}

func (b *Backend) Play() {
	if !b.enter() {
		return
	}
	defer b.opMu.RUnlock()
	b.mu.Lock()
	reconnect := b.paused && b.active && b.loaded && (b.audioRoute.changed || b.audioRoute.missing)
	b.audioRoute.changed = false
	b.paused = false
	b.mu.Unlock()
	if reconnect {
		b.reloadAudioOutput()
	}
	b.fail(b.property("pause", "no"))
}

// Reopen only the output, leaving track selection, volume and user mute intact.
func (b *Backend) reloadAudioOutput() {
	name, _ := windows.BytePtrFromString("ao-reload")
	args := [2]*byte{name, nil}
	code := b.lib.commandAsync(b.handle, 0, &args[0])
	runtime.KeepAlive(args)
	if err := b.lib.check("ao-reload", code); err != nil {
		log.Printf("mpv: %v", err)
	}
}

func (b *Backend) Pause() {
	if !b.enter() {
		return
	}
	defer b.opMu.RUnlock()
	b.mu.Lock()
	b.paused = true
	b.resetCadence()
	b.mu.Unlock()
	b.fail(b.property("pause", "yes"))
}

func (b *Backend) SetMuted(v bool) {
	if !b.enter() {
		return
	}
	defer b.opMu.RUnlock()

	b.fail(b.property("mute", map[bool]string{true: "yes", false: "no"}[v]))
}

func (b *Backend) SetLoop(v bool) {
	if !b.enter() {
		return
	}
	defer b.opMu.RUnlock()

	b.fail(b.property("loop-file", map[bool]string{true: "inf", false: "no"}[v]))
}

func number(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func (b *Backend) SetRate(v float64) {
	if !b.enter() {
		return
	}
	defer b.opMu.RUnlock()

	if v <= 0 {
		v = 1
	}
	b.fail(b.property("speed", number(v)))
}

func (b *Backend) SetVolume(v float64) {
	if !b.enter() {
		return
	}
	defer b.opMu.RUnlock()

	b.fail(b.property("volume", number(math.Round(min(1, max(0, v))*10000)/100)))
}

func (b *Backend) Seek(t time.Duration) {
	if !b.enter() {
		return
	}
	defer b.opMu.RUnlock()

	b.mu.Lock()
	if !b.active || b.live {
		b.mu.Unlock()
		return
	}
	b.invalidateFrame()
	b.pos = max(0, t)
	b.resetCadence()
	b.diag.CacheDurationSec = 0
	b.ended = false
	loaded, pos := b.loaded, b.pos
	src, paused, audioOnly := b.deferredVideo, b.paused, b.diag.AudioOnly
	b.mu.Unlock()
	if src != nil && !audioOnly {
		b.restoreVideo(*src, pos, paused)
		return
	}
	if loaded {
		b.fail(b.command("seek", number(pos.Seconds()), "absolute+exact"))
	} else {
		b.fail(b.property("start", number(pos.Seconds())))
	}
}

// Screenshot saves the current video frame to path as a PNG.
func (b *Backend) Screenshot(path string) error {
	return b.PrepareScreenshot()(path)
}

func (b *Backend) PrepareScreenshot() func(string) error {
	b.mu.Lock()
	id := b.entryID
	b.mu.Unlock()
	return func(path string) error {
		if !b.enter() {
			return errClosed
		}
		defer b.opMu.RUnlock()

		if strings.TrimSpace(path) == "" {
			return errors.New("mpv: empty screenshot path")
		}
		if dir := filepath.Dir(path); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		}
		b.mu.Lock()
		active := b.active && b.entryID == id
		b.mu.Unlock()
		if !active {
			return errors.New("mpv: no active media")
		}
		return b.command("screenshot-to-file", path, "video")
	}
}

func (b *Backend) SetAudioOnly(v bool) {
	if !b.enter() {
		return
	}
	defer b.opMu.RUnlock()

	if b.Diagnostics().AudioOnly == v {
		return
	}
	if err := b.property("vid", map[bool]string{true: "no", false: "auto"}[v]); err != nil {
		b.fail(err)
		return
	}
	b.mu.Lock()
	b.invalidateFrame()
	b.diag.AudioOnly = v
	src, pos, paused, ended := b.deferredVideo, b.pos, b.paused, b.ended
	b.forceRedraw = !v
	b.resetCadence()
	b.hasFrame = false
	b.mu.Unlock()
	if !v && src != nil && !ended {
		b.restoreVideo(*src, pos, paused)
	}
	b.notify()
}
func (b *Backend) restoreVideo(src player.MediaSource, pos time.Duration, paused bool) {
	src.StartAt = pos
	if err := b.load(src); err != nil {
		b.fail(err)
		return
	}
	if !paused {
		b.mu.Lock()
		b.paused = false
		b.mu.Unlock()
		b.fail(b.property("pause", "no"))
	}
}

// SetRenderViewport caps the D3D11/software render target to the visible
// viewport size in physical pixels so mpv does not overshade beyond what
// is displayed on screen.
func (b *Backend) SetRenderViewport(w, h int) {
	if w <= 1 || h <= 1 {
		w, h = 0, 0
	}
	b.mu.Lock()
	if b.viewW == w && b.viewH == h {
		b.mu.Unlock()
		return
	}
	prevW, prevH := dimensions(b.diag.Width, b.diag.Height, b.viewW, b.viewH)
	b.viewW, b.viewH = w, h
	nextW, nextH := dimensions(b.diag.Width, b.diag.Height, w, h)
	changed := prevW != nextW || prevH != nextH
	if changed && b.active && b.loaded && !b.videoHidden {
		b.forceRedraw = true
	}
	b.mu.Unlock()
	if changed {
		b.notify()
	}
}

// SetVideoHidden tells the renderer whether the video surface is currently
// hidden (for example during background audio playback or when minimized).
// When hidden, Frame advances mpv's frame clock with SKIP_RENDERING without
// running D3D11 shaders, keeping the video track warm for instant resume.
func (b *Backend) SetVideoHidden(hidden bool) {
	b.mu.Lock()
	if b.videoHidden == hidden {
		b.mu.Unlock()
		return
	}
	b.invalidateFrame()
	b.videoHidden = hidden
	b.hiddenGen++
	generation := b.hiddenGen
	b.resetCadence()
	b.diag.VideoHidden = hidden
	if !hidden && b.active && b.loaded {
		b.forceRedraw = true
	}
	b.mu.Unlock()
	if !hidden {
		b.notify()
	} else {
		// Give in-flight composition and rapid tab switches a grace period.
		time.AfterFunc(750*time.Millisecond, func() { b.trimHidden(generation) })
	}
}

// SetRenderQuality tunes libmpv's local scaling and debanding options.
// Valid modes are "lite", "standard" (default), and "high".
func (b *Backend) SetRenderQuality(mode string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closing.Load() {
		return errClosed
	}
	b.pendingQuality = &mode
	b.scheduleTuning()
	return nil
}

func (b *Backend) applyRenderQuality(mode string) error {
	b.frameMu.Lock()
	defer b.frameMu.Unlock()

	if b.gpu == nil {
		return nil
	}
	var opts map[string]string
	switch mode {
	case "lite":
		opts = map[string]string{
			"scale": "bilinear", "dscale": "bilinear", "cscale": "bilinear",
			"correct-downscaling": "no", "deband": "no", "dither-depth": "no",
		}
	case "high":
		opts = map[string]string{
			"scale": "ewa_lanczossharp", "dscale": "mitchell", "cscale": "ewa_lanczossharp",
			"correct-downscaling": "yes", "deband": "yes", "dither-depth": "auto",
		}
	default:
		opts = map[string]string{
			"scale": "spline16", "dscale": "bilinear", "cscale": "bilinear",
			"correct-downscaling": "no", "deband": "no", "dither-depth": "no",
		}
	}
	var firstErr error
	for k, v := range opts {
		if err := b.property(k, v); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// Pass lists as mpv_node arrays so commas in cookies and path separators in
// signed URLs are literal. An empty array clears the previous source's list.
type node struct {
	value  unsafe.Pointer
	format int32
}
type nodeList struct {
	count  int32
	values *node
	keys   **byte
}

func (b *Backend) setList(name string, values []string) error {
	nodes := make([]node, len(values))
	for i, s := range values {
		p, err := windows.BytePtrFromString(s)
		if err != nil {
			return err
		}
		nodes[i] = node{unsafe.Pointer(p), 1}
	}
	list := nodeList{count: int32(len(nodes)), values: unsafe.SliceData(nodes)}
	n := node{unsafe.Pointer(&list), 7}
	code := b.lib.set(b.handle, name, 6, unsafe.Pointer(&n))
	runtime.KeepAlive(name)
	runtime.KeepAlive(&n)
	runtime.KeepAlive(&list)
	runtime.KeepAlive(nodes)
	return b.lib.check(name, code)
}

func (b *Backend) Load(src player.MediaSource) error {
	if !b.enter() {
		return errClosed
	}
	defer b.opMu.RUnlock()
	return b.load(src)
}

// load queues loadfile. The stream callbacks run on libmpv's demux threads.
// The pool keeps the full DASH source for recovery and warm activation.
func (b *Backend) load(src player.MediaSource) error {
	b.stop()
	var deferred *player.MediaSource
	if src.Kind != player.KindLive && src.AudioURL != "" && b.Diagnostics().AudioOnly {
		full := src
		deferred = &full
		src.PathOrURL, src.AudioURL = src.AudioURL, ""
	}
	if src.PathOrURL == "" {
		return errors.New("mpv: empty media path")
	}
	var fields, audio []string
	agent, referrer := b.defaultAgent, ""
	for k, v := range src.Headers {
		if k == "" || strings.ContainsAny(k, ": \t") || strings.ContainsAny(k+v, "\r\n\x00") {
			return errors.New("mpv: invalid HTTP header")
		}
		switch strings.ToLower(k) {
		case "user-agent":
			agent = v
		case "referer", "referrer":
			referrer = v
		default:
			fields = append(fields, k+": "+v)
		}
	}
	if src.Buffer != nil {
		src = b.cachedSource(src)
	}
	if src.AudioURL != "" {
		audio = append(audio, src.AudioURL)
	}
	if err := b.property("user-agent", agent); err != nil {
		return err
	}
	if err := b.property("referrer", referrer); err != nil {
		return err
	}
	if err := b.setList("http-header-fields", fields); err != nil {
		return err
	}
	if err := b.setList("audio-files", audio); err != nil {
		return err
	}
	aid := "auto"
	if b.preview {
		aid = "no"
	}
	if err := b.property("aid", aid); err != nil {
		return err
	}
	analyze := "0"
	if src.Kind == player.KindLive {
		analyze = "2"
	}
	if err := b.property("demuxer-lavf-analyzeduration", analyze); err != nil {
		return err
	}
	if err := b.property("pause", "yes"); err != nil {
		return err
	}
	start := "none"
	if src.StartAt > 0 && src.Kind != player.KindLive {
		start = number(src.StartAt.Seconds())
	}
	if err := b.property("start", start); err != nil {
		return err
	}
	b.eventMu.Lock()
	defer b.eventMu.Unlock()
	err := b.command("loadfile", src.PathOrURL, "replace")
	var id int64
	if err == nil {
		err = b.lib.check("playlist entry", b.lib.get(b.handle, "playlist/0/id", formatInt, unsafe.Pointer(&id)))
	}
	b.mu.Lock()
	b.deferredVideo = deferred
	b.entryID = id
	b.expectAudio = src.AudioURL != "" && !b.preview
	b.active = err == nil
	b.paused = true
	b.live = src.Kind == player.KindLive
	b.pos, b.duration = src.StartAt, src.Duration
	b.mu.Unlock()
	b.fail(err)
	return err
}

func (b *Backend) Stop() {
	if !b.enter() {
		return
	}
	defer b.opMu.RUnlock()

	b.stop()
}

func (b *Backend) stop() {
	b.mu.Lock()
	b.invalidateFrame()
	active := b.active
	b.deferredVideo = nil
	b.tracks = nil
	b.started = false
	b.audioRoute = audioRoute{initialized: b.audioRoute.initialized}
	b.active, b.loaded, b.buffering, b.ended, b.hasFrame = false, false, false, false, false
	b.wakePending, b.forceRedraw = false, false
	b.pos, b.duration, b.failure = 0, 0, nil
	b.resetCadence()
	b.diag = player.Diagnostics{BackendName: "libmpv", EngineVersion: b.diag.EngineVersion, RenderPath: b.diag.RenderPath, AudioOnly: b.diag.AudioOnly, VideoHidden: b.videoHidden, HWDec: "none"}
	b.mu.Unlock()
	if active {
		b.fail(b.command("stop"))
	}
}

func (b *Backend) Close() error {
	b.closeOnce.Do(func() {
		b.closing.Store(true)
		b.SetWake(nil)
		callbacks.Delete(b.id)
		if b.done != nil {
			b.lib.wakeup(b.handle)
			<-b.done
		}
		b.opMu.Lock()
		defer b.opMu.Unlock()
		b.closed = true
		b.mu.Lock()
		if b.draws != nil {
			close(b.draws)
			b.draws = nil
		}
		b.mu.Unlock()
		b.freeRenderer()
		if b.handle != 0 {
			b.lib.terminate(b.handle)
			b.handle = 0
		}
		if b.gpu != nil {
			b.gpu.close()
			b.gpu = nil
		}
		b.picture = ui.VideoPicture{}
		b.pixels = nil
		b.mu.Lock()
		b.hasFrame = false
		b.onFrame = nil
		b.mu.Unlock()
		if b.lib != nil && b.lib.dll != 0 {
			b.closeErr = windows.FreeLibrary(b.lib.dll)
		}
	})
	return b.closeErr
}

func (b *Backend) StepFrame(back bool) error {
	if !b.enter() {
		return nil
	}
	defer b.opMu.RUnlock()
	if back {
		return b.command("frame-back-step")
	}
	return b.command("frame-step")
}

// Applying a filter chain can wait on mpv. Keep just the latest slider
// values, without making the UI or renderer wait for an audio reconfigure.
func (b *Backend) SetTuning(t player.Tuning) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closing.Load() {
		return
	}
	b.requested = t
	b.scheduleTuning()
}

// Caller holds mu. A single worker serializes runtime settings for this slot.
func (b *Backend) scheduleTuning() {
	if b.tuningBusy || (b.pendingHWDec == nil && b.pendingQuality == nil && b.applied == b.requested) {
		return
	}
	b.tuningBusy = true
	go b.applyTuning()
}

func (b *Backend) applyTuning() {
	if !b.enter() {
		return
	}
	defer b.opMu.RUnlock()
	b.mu.Lock()
	for {
		t, hw, quality := b.requested, b.pendingHWDec, b.pendingQuality
		b.pendingHWDec, b.pendingQuality = nil, nil
		b.mu.Unlock()
		if hw != nil {
			if err := b.applyHWDec(*hw); err != nil {
				log.Printf("mpv: hardware decoding %q: %v", *hw, err)
			}
		}
		if quality != nil {
			if err := b.applyRenderQuality(*quality); err != nil {
				log.Printf("mpv: render quality %q: %v", *quality, err)
			}
		}
		if hw != nil || quality != nil {
			b.notify()
		}
		if b.applied != t {
			b.setFilters(t)
		}
		b.mu.Lock()
		if (b.requested == t && b.pendingHWDec == nil && b.pendingQuality == nil) || b.closing.Load() {
			b.tuningBusy = false
			b.mu.Unlock()
			return
		}
	}
}

func (b *Backend) setFilters(t player.Tuning) {
	values := t.Bands
	for i, name := range []string{"brightness", "contrast", "saturation", "sharpen"} {
		if values[i] == b.applied.Bands[i] {
			continue
		}
		v := float64(max(-100, min(100, values[i])))
		if i == 3 {
			v /= 100
		}
		if err := b.property(name, number(v)); err != nil {
			log.Print(err)
			continue
		}
		b.applied.Bands[i] = values[i]
	}
	if b.applied.NormalizeAudio == t.NormalizeAudio && b.applied.Bands[4] == values[4] && b.applied.Bands[5] == values[5] && b.applied.Bands[6] == values[6] {
		return
	}
	var filters []string
	for i, freq := range []string{"120", "1000", "8000"} {
		gain := max(-12, min(12, values[4+i]))
		if gain != 0 {
			filters = append(filters, "equalizer=f="+freq+":t=o:w=2:g="+strconv.Itoa(gain))
		}
	}
	if t.NormalizeAudio {
		// Return dynamic loudnorm's high-rate output to the playback rate.
		filters = append(filters, "loudnorm=I=-16:TP=-1.5:LRA=11", "aresample=48000")
	}
	chain := ""
	if len(filters) > 0 {
		chain = "lavfi=[" + strings.Join(filters, ",") + "]"
	}
	if err := b.property("af", chain); err != nil {
		log.Print(err)
		return
	}
	b.applied.NormalizeAudio = t.NormalizeAudio
	copy(b.applied.Bands[4:], values[4:])
}
