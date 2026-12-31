package dev

import (
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/ZiyuZ/PiliFlow/internal/version"
	"github.com/egoist/mygo"
)

func WatchTokens(path string, dispatch func(func())) func() {
	if !version.Development || !mygo.IsDev() {
		return func() {}
	}
	if path == "" {
		path = ".local/dev-tokens.toml"
	}
	return theme.WatchFile(path, func(t theme.Tokens) {
		dispatch(func() { theme.Current.Set(t) })
	})
}
