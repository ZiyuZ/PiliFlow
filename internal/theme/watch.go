package theme

import (
	"bytes"
	"context"
	"errors"
	"os"
	"time"

	"github.com/BurntSushi/toml"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type Tokens struct {
	Accent         string  `toml:"accent"`
	CornerScale    float32 `toml:"corner_scale"`
	AnimationSpeed float32 `toml:"animation_speed"`
	DrawerWidth    float32 `toml:"drawer_width"`
	OverlayOpacity float32 `toml:"overlay_opacity"`
}

func Defaults() Tokens {
	return Tokens{CornerScale: 1, AnimationSpeed: 1, DrawerWidth: DrawerWidth, OverlayOpacity: .78}
}

var Current = ui.NewSignal(Defaults())

// ParseTokens treats each edit as a complete override of the defaults.
func ParseTokens(data []byte) (Tokens, error) {
	t := Defaults()
	meta, err := toml.Decode(string(data), &t)
	if err != nil {
		return Tokens{}, err
	}
	if len(meta.Undecoded()) > 0 {
		return Tokens{}, errors.New("theme: unknown token")
	}
	if t.Accent != "" {
		c, err := s.ParseHex(t.Accent)
		if err != nil || c.A != 255 {
			return Tokens{}, errors.New("theme: expected opaque hex accent")
		}
	}
	if !(t.CornerScale >= 0 && t.CornerScale <= 4 && t.AnimationSpeed >= .1 && t.AnimationSpeed <= 10 && t.DrawerWidth > 0 && t.DrawerWidth <= 4096 && t.OverlayOpacity >= 0 && t.OverlayOpacity <= 1) {
		return Tokens{}, errors.New("theme: token outside supported range")
	}
	return t, nil
}

// WatchFile delivers the first valid snapshot and subsequent semantic changes
// on a worker goroutine. Dispatch Current.Set to the UI thread in onUpdate.
// Missing files at startup disable watching. Invalid edits keep the prior state.
// The returned stop waits for callbacks, so call it outside onUpdate.
func WatchFile(path string, onUpdate func(Tokens)) (stop func()) {
	data, err := os.ReadFile(path)
	if err != nil || onUpdate == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(300 * time.Millisecond)
		defer ticker.Stop()
		var last Tokens
		for {
			if t, err := ParseTokens(data); err == nil && t != last {
				last = t
				onUpdate(t)
			}
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
				next, err := os.ReadFile(path)
				if err == nil && !bytes.Equal(data, next) {
					data = next
					break
				}
			}
		}
	}()
	return func() { cancel(); <-done }
}
