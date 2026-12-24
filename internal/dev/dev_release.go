//go:build release

package dev

import (
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
)

// Enabled is always false in release builds.
func Enabled() bool { return false }

// Options configures the dev helpers. It stays available so callers compile
// unchanged against release builds.
type Options struct {
	SessionPath string
	TokensPath  string
	Dispatch    func(func())
}

// Attach is a no-op in release builds: no session restore, no disk writes,
// and no token watcher are linked or started.
func Attach(mgr *tabs.Manager, opts Options) func() {
	_, _ = mgr, opts
	return func() {}
}

// PreviewView is a no-op in release builds so production carries no preview UI.
func PreviewView(p func() theme.Palette) { _ = p }
