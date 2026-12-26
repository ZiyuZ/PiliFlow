//go:build !release

package dev

import (
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo"
)

func Enabled() bool { return mygo.IsDev() }

func WatchTokens(path string, dispatch func(func())) func() {
	if !Enabled() {
		return func() {}
	}
	if path == "" {
		path = ".local/dev-tokens.toml"
	}
	return theme.WatchFile(path, func(t theme.Tokens) {
		dispatch(func() { theme.Current.Set(t) })
	})
}
