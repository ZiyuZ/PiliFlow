// Package danmaku implements a pure-Go danmaku processing engine: PakkuJS-style
// fuzzy clustering and merging, content filtering, a pluggable quality scorer
// hook, and danmaku-mined smart skip/airdrop detection.
package danmaku

import "github.com/ZiyuZ/PiliFlow/internal/bili"

// Scorer is a pluggable quality hook for danmaku filtering (for example a future
// local ML low-value danmaku classifier). Score returns a value in [0, 1].
// Items scoring below Options.MinScore are dropped when a Scorer is configured.
type Scorer interface {
	Score(item bili.DanmakuItem) float64
}

// Options controls danmaku filtering and clustering.
type Options struct {
	MergeEnabled   bool
	MergeWindowSec float64
	EnlargeMerged  bool
	// FuzzyMerge enables fuzzy clustering in addition to exact canonical hash
	// matching. It defaults to true whenever MergeEnabled is set.
	FuzzyMerge bool

	BlockTop    bool
	BlockBottom bool
	BlockScroll bool

	BlockKeywords []string
	BlockRegex    []string
	BlockUsers    []string

	// DensityLimit caps concurrent on-screen bullets. Zero means unlimited.
	DensityLimit int

	Scorer   Scorer
	MinScore float64
}

// DefaultOptions returns the recommended engine defaults.
func DefaultOptions() Options {
	return Options{
		MergeEnabled:   true,
		MergeWindowSec: 30,
		EnlargeMerged:  true,
		FuzzyMerge:     true,
	}
}

// Bullet is a processed danmaku bullet, possibly representing a merged cluster.
type Bullet struct {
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
