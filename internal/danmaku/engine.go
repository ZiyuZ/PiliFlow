package danmaku

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
)

const (
	catScroll = 0
	catFixed  = 1
)

type clusterKey struct {
	cat   int
	canon string
}

type cluster struct {
	clusterKey
	item      bili.DanmakuItem // metadata and timestamp of the first message
	canonLen  int
	count     int
	rawCounts map[string]int
	bestRaw   string
}

// Identical messages and singletons need no frequency table. When variants
// do occur, retain the first spelling to reach the highest count.
func (c *cluster) add(text string) {
	if text != c.bestRaw && c.rawCounts == nil {
		c.rawCounts = map[string]int{c.bestRaw: c.count}
	}
	c.count++
	if c.rawCounts != nil {
		c.rawCounts[text]++
		if c.rawCounts[text] > c.rawCounts[c.bestRaw] {
			c.bestRaw = text
		}
	}
}

func modeCategory(mode int) int {
	if mode == 4 || mode == 5 {
		return catFixed
	}
	return catScroll
}

// Process filters and clusters danmaku according to opts, returning bullets
// sorted by TimeSec. It does not mutate items.
func Process(items []bili.DanmakuItem, opts Options) []Bullet {
	return Append(Batch{}, items, opts).Bullets
}

// Batch keeps only clusters still eligible for a cross-segment merge.
// Treat the result and its slices as immutable.
type Batch struct {
	Bullets []Bullet
	// Conservative text extent in em for finding candidates after a seek.
	// The renderer uses actual shaped advances for movement and expiry.
	MaxScrollEm float32
	active      []*cluster
}

// Append processes a chronological extension with unchanged options. Rebuild
// from an empty Batch when earlier items or filtering settings have changed.
func Append(previous Batch, items []bili.DanmakuItem, opts Options) Batch {
	if len(items) == 0 {
		return previous
	}
	if opts.MergeWindowSec <= 0 {
		opts.MergeWindowSec = 30
	}
	// Bilibili usually returns chronological segments. Avoid a copy and sort
	// in that case, and keep the original order for ties in unordered input.
	byTime := func(a, b bili.DanmakuItem) int { return cmp.Compare(a.TimeSec, b.TimeSec) }
	if !slices.IsSortedFunc(items, byTime) {
		items = slices.Clone(items)
		slices.SortStableFunc(items, byTime)
	}

	// Precompile filters.
	keywords := make([]string, 0, len(opts.BlockKeywords))
	for _, kw := range opts.BlockKeywords {
		kw = strings.TrimSpace(kw)
		if kw != "" {
			keywords = append(keywords, strings.ToLower(kw))
		}
	}
	var regexes []*regexp.Regexp
	for _, pattern := range opts.BlockRegex {
		pattern = strings.TrimSpace(pattern)
		if pattern == "" {
			continue
		}
		if re, err := regexp.Compile(pattern); err == nil {
			regexes = append(regexes, re)
		}
	}
	users := make(map[string]bool, len(opts.BlockUsers))
	for _, u := range opts.BlockUsers {
		u = strings.ToLower(strings.TrimSpace(u))
		if u != "" {
			users[u] = true
		}
	}

	// Copy only the finalized prefix. The previous tail can still merge with
	// this segment, so rebuild it from independent copies of its clusters.
	n := len(previous.Bullets) - len(previous.active)
	result := Batch{Bullets: make([]Bullet, n, len(previous.Bullets)+len(items)), MaxScrollEm: previous.MaxScrollEm}
	copy(result.Bullets, previous.Bullets[:n])
	var active []*cluster
	exact := make(map[clusterKey]*cluster)
	for _, old := range previous.active {
		c := *old
		c.rawCounts = maps.Clone(old.rawCounts)
		active = append(active, &c)
		if c.canon != "" {
			exact[c.clusterKey] = &c
		}
	}

	for _, item := range items {
		// Some protobuf entries omit mode. Keep the renderer and filters
		// on the same default scrolling mode.
		if item.Mode == 0 {
			item.Mode = 1
		}
		mode := item.Mode
		if mode < 1 || mode > 5 || mode == 5 && opts.BlockTop || mode == 4 && opts.BlockBottom ||
			modeCategory(mode) == catScroll && opts.BlockScroll {
			continue
		}
		if len(keywords) > 0 && containsAny(strings.ToLower(item.Text), keywords...) {
			continue
		}
		if slices.ContainsFunc(regexes, func(re *regexp.Regexp) bool { return re.MatchString(item.Text) }) {
			continue
		}
		if len(users) > 0 && item.MidHash != "" && users[strings.ToLower(item.MidHash)] {
			continue
		}
		if !opts.MergeEnabled {
			result.emit(item, item.Text, 1, false)
			continue
		}

		// Clusters expire in creation order. Emit each as it leaves the
		// window instead of retaining a second list for the entire segment.
		for len(active) > 0 && item.TimeSec-active[0].item.TimeSec > opts.MergeWindowSec {
			c := active[0]
			result.emit(c.item, c.bestRaw, c.count, opts.EnlargeMerged)
			delete(exact, c.clusterKey)
			active[0] = nil
			active = active[1:]
		}

		// Keep the author's own message in chronological order without
		// indexing it for exact or fuzzy matches.
		if item.Own {
			active = append(active, &cluster{item: item, count: 1, bestRaw: item.Text})
			continue
		}
		key := clusterKey{modeCategory(mode), Canonical(item.Text)}
		if match := exact[key]; match != nil {
			match.add(item.Text)
			continue
		}
		length := 0
		if opts.FuzzyMerge {
			length = utf8.RuneCountInString(key.canon)
			if match := fuzzyMatch(active, key, length); match != nil {
				match.add(item.Text)
				continue
			}
		}
		c := &cluster{clusterKey: key, item: item, canonLen: length, count: 1, bestRaw: item.Text}
		active = append(active, c)
		if key.canon != "" {
			exact[key] = c
		}
	}
	result.active = active
	for _, c := range active {
		result.emit(c.item, c.bestRaw, c.count, opts.EnlargeMerged)
	}
	return result
}

func (b *Batch) emit(item bili.DanmakuItem, raw string, count int, enlarge bool) {
	display, scale := raw, float32(1)
	if count > 1 {
		display = fmt.Sprintf("%s ×%d", raw, count)
		if enlarge {
			scale = min(1.38, 1+0.08*float32(math.Log2(float64(count))))
		}
	}
	var scrollEm float32
	if modeCategory(item.Mode) == catScroll {
		scrollEm = 2 * float32(utf8.RuneCountInString(display)) * scale
		b.MaxScrollEm = max(b.MaxScrollEm, scrollEm)
	}
	b.Bullets = append(b.Bullets, Bullet{
		Own: item.Own, ID: item.ID, TimeSec: item.TimeSec, Mode: item.Mode, FontSize: item.FontSize,
		Color: item.Color, MidHash: item.MidHash, RawText: raw, DisplayText: display,
		Count: count, Scale: scale, ScrollEm: scrollEm,
	})
}
