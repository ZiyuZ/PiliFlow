// Package danmaku filters and merges timed messages and finds community
// jump cues in danmaku and comments.
package danmaku

// Options controls danmaku filtering and clustering.
type Options struct {
	MergeEnabled   bool
	MergeWindowSec float64
	EnlargeMerged  bool
	// FuzzyMerge also combines nearby messages with small spelling differences.
	FuzzyMerge bool

	BlockTop    bool
	BlockBottom bool
	BlockScroll bool

	BlockKeywords []string
	BlockRegex    []string
	BlockUsers    []string
}

// Bullet is a processed danmaku bullet, possibly representing a merged cluster.
type Bullet struct {
	Own      bool
	ID       int64
	TimeSec  float64
	Mode     int
	FontSize int
	Color    uint32
	MidHash  string

	// RawText is the representative original text.
	RawText string
	// DisplayText is the text shown on screen, including the " ×N" suffix when
	// multiple danmaku were merged into this bullet.
	DisplayText string
	// Count is the number of original danmaku represented by this bullet (>= 1).
	Count int
	// Scale is the visual scale factor (1.0 for single bullets).
	Scale float32
	// ScrollEm bounds the horizontal extent for seek pruning, zero for fixed text.
	ScrollEm float32
}
