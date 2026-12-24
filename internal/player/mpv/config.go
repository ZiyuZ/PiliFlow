// Package mpv provides a dynamically loaded libmpv playback engine.
package mpv

import "errors"

type Config struct {
	LibraryPath   string
	HWDec         string // defaults to d3d11va,auto
	RenderQuality string // "lite", "standard" (default), "high"
}

var ErrUnsupported = errors.New("mpv: requires Windows amd64 or arm64")
