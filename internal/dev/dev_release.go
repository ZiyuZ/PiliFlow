//go:build release

package dev

import (
	"github.com/ZiyuZ/PiliFlow/internal/theme"
)

// Enabled is always false in release builds.
func Enabled() bool { return false }

func WatchTokens(string, func(func())) func() { return func() {} }

// PreviewView is a no-op in release builds so production carries no preview UI.
func PreviewView(p func() theme.Palette) { _ = p }
