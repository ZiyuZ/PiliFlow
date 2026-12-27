// Package mpv provides a dynamically loaded libmpv playback engine.
package mpv

import (
	"errors"

	"github.com/ZiyuZ/PiliFlow/internal/player"
)

type Config struct {
	LibraryPath string
	player.RenderOptions
}

var ErrUnsupported = errors.New("mpv: requires Windows amd64 or arm64")
