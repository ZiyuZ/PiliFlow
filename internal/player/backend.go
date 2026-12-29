package player

import (
	"errors"

	"github.com/egoist/mygo/ui"
)

var ErrAudioUnavailable = errors.New("音轨加载失败，请重试")

// Backend is one playback engine implementation.
//
// Its methods follow MyGo's main-thread rule: they are called on the main
// thread one at a time, except Close, which may be called from any
// goroutine once nothing else uses the backend.
type Backend interface {
	// Engine returns the ui.VideoEngine passed to ui.NewEngineVideoPlayer.
	Engine() ui.VideoEngine
	// Load replaces the current media with src, stopping whatever played
	// before. The loaded engine starts paused until its VideoEngine.Play.
	Load(src MediaSource) error
	// Stop stops playback and unloads the current media.
	Stop()
	// SetAudioOnly switches background audio-only mode: video frames stop
	// being produced while the audio clock keeps running.
	SetAudioOnly(bool)
	// Diagnostics reports the backend's current render and decode state.
	Diagnostics() Diagnostics
	// Close releases all engine resources. It is idempotent.
	Close() error
}

// frameObserver is an optional extension implemented by engines that can
// report progress on the main thread as Frame runs. Controller uses it to
// refresh its Position/Status signals while a Video is on screen, without
// a polling goroutine or any signal write off the main thread.
type frameObserver interface {
	SetOnFrame(func())
}

// hwdecSetter is an optional extension implemented by backends that can
// change their hardware decoding mode at runtime.
type hwdecSetter interface {
	SetHWDec(mode string) error
}

// renderQualitySetter is an optional extension implemented by backends that
// support runtime scaling / debanding quality presets ("lite", "standard", "high").
type renderQualitySetter interface {
	SetRenderQuality(mode string) error
}

// screenshotter is an optional extension implemented by backends that can
// save the current video frame to a PNG file.
type screenshotter interface {
	Screenshot(path string) error
}

// viewportSetter is an optional extension implemented by backends that can
// cap their internal render target to the visible viewport pixel dimensions.
type viewportSetter interface {
	SetRenderViewport(w, h int)
}

// videoVisibilitySetter is an optional extension implemented by backends that
// can skip GPU video rendering while audio continues playing unseen.
type videoVisibilitySetter interface {
	SetVideoHidden(hidden bool)
}
