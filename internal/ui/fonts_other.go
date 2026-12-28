//go:build !windows

package ui

// Only offer the default font stack without a native glyph coverage query.
func CJKFontFamilies() []string { return nil }
