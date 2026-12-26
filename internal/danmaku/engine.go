package danmaku

import (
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
	item      bili.DanmakuItem // earliest item's metadata
	firstSec  float64
	lastSec   float64
	canonical string
	canonLen  int
	cat       int
	key       clusterKey
	count     int
	rawCounts map[string]int
	bestRaw   string
	bestCount int
}

func newCluster(item bili.DanmakuItem, canon string, cat int) *cluster {
	c := &cluster{
		item:      item,
		firstSec:  item.TimeSec,
		lastSec:   item.TimeSec,
		canonical: canon,
		canonLen:  len([]rune(canon)),
		cat:       cat,
		count:     1,
	}
	c.key = clusterKey{cat: cat, canon: canon}
	if item.Text != "" {
		c.rawCounts = map[string]int{item.Text: 1}
		c.bestRaw = item.Text
		c.bestCount = 1
	}
	return c
}

func (c *cluster) add(item bili.DanmakuItem, canon string) {
	c.count++
	if item.TimeSec > c.lastSec {
		c.lastSec = item.TimeSec
	}
	if c.canonical == "" && canon != "" {
		c.canonical = canon
		c.canonLen = len([]rune(canon))
		c.key.canon = canon
	}
	if item.Text != "" {
		if c.rawCounts == nil {
			c.rawCounts = make(map[string]int)
		}
		c.rawCounts[item.Text]++
		n := c.rawCounts[item.Text]
		if n > c.bestCount {
			c.bestCount = n
			c.bestRaw = item.Text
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
	all         []Bullet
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
	window := opts.MergeWindowSec
	fuzzy := opts.MergeEnabled && opts.FuzzyMerge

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

	// Sort a copy by time (stable to preserve input order for equal times).
	sorted := slices.Clone(items)
	slices.SortStableFunc(sorted, func(a, b bili.DanmakuItem) int {
		switch {
		case a.TimeSec < b.TimeSec:
			return -1
		case a.TimeSec > b.TimeSec:
			return 1
		default:
			return 0
		}
	})

	var active []*cluster
	head := 0
	var all []*cluster
	hash := make(map[clusterKey]*cluster)
	for _, old := range previous.active {
		c := *old
		c.rawCounts = maps.Clone(old.rawCounts)
		all = append(all, &c)
		active = append(active, &c)
		if c.canonical != "" {
			hash[c.key] = &c
		}
	}

	for _, item := range sorted {
		mode := item.Mode
		if mode == 0 {
			mode = 1
		}
		if mode < 1 || mode > 5 {
			continue
		}
		if mode == 5 && opts.BlockTop {
			continue
		}
		if mode == 4 && opts.BlockBottom {
			continue
		}
		if modeCategory(mode) == catScroll && opts.BlockScroll {
			continue
		}
		if len(keywords) > 0 {
			lower := strings.ToLower(item.Text)
			blocked := false
			for _, kw := range keywords {
				if strings.Contains(lower, kw) {
					blocked = true
					break
				}
			}
			if blocked {
				continue
			}
		}
		if len(regexes) > 0 {
			blocked := false
			for _, re := range regexes {
				if re.MatchString(item.Text) {
					blocked = true
					break
				}
			}
			if blocked {
				continue
			}
		}
		if len(users) > 0 && item.MidHash != "" && users[strings.ToLower(item.MidHash)] {
			continue
		}
		if opts.Scorer != nil && opts.Scorer.Score(item) < opts.MinScore {
			continue
		}

		cat := modeCategory(mode)
		canon := Canonical(item.Text)

		if !opts.MergeEnabled {
			all = append(all, newCluster(item, canon, cat))
			continue
		}

		// Expire clusters whose earliest bullet has fallen outside the window.
		// Because LastSec >= FirstSec, a cluster expires once item.TimeSec -
		// FirstSec exceeds the window; creation order is time order so we can
		// pop from the front in amortized O(1).
		for head < len(active) && item.TimeSec-active[head].firstSec > window {
			c := active[head]
			if c.canonical != "" && hash[c.key] == c {
				delete(hash, c.key)
			}
			active[head] = nil
			head++
		}
		if head > 512 && head*2 > len(active) {
			active = append([]*cluster(nil), active[head:]...)
			head = 0
		}

		var match *cluster
		if canon != "" {
			key := clusterKey{cat: cat, canon: canon}
			if c, ok := hash[key]; ok {
				match = c
			}
			if match == nil && fuzzy {
				canonLen := len([]rune(canon))
				start := len(active) - 64
				if start < head {
					start = head
				}
				for i := len(active) - 1; i >= start; i-- {
					c := active[i]
					if c.cat != cat || c.canonical == "" {
						continue
					}
					// Cheap length pre-check before Levenshtein.
					minLen := canonLen
					if c.canonLen < minLen {
						minLen = c.canonLen
					}
					if minLen < 4 {
						continue
					}
					limit := 1
					if minLen >= 8 {
						limit = 2
					}
					diff := canonLen - c.canonLen
					if diff < 0 {
						diff = -diff
					}
					if diff > limit {
						continue
					}
					if Similar(canon, c.canonical) {
						match = c
						break
					}
				}
			}
		}

		if match != nil {
			match.add(item, canon)
			continue
		}

		c := newCluster(item, canon, cat)
		all = append(all, c)
		active = append(active, c)
		if canon != "" {
			hash[c.key] = c
		}
	}

	// Creation order is chronological, including ties. Reuse finalized
	// bullets without re-scoring or normalizing their source items.
	n := len(previous.all) - len(previous.active)
	bullets := make([]Bullet, n, n+len(all))
	copy(bullets, previous.all[:n])
	maxScrollEm := previous.MaxScrollEm
	for _, c := range all {
		raw := c.bestRaw
		display := raw
		if c.count > 1 {
			display = fmt.Sprintf("%s ×%d", raw, c.count)
		}
		scale := float32(1)
		if opts.EnlargeMerged && c.count > 1 {
			s := float32(1.0) + 0.08*float32(math.Log2(float64(c.count)))
			if s > 1.38 {
				s = 1.38
			}
			scale = s
		}
		var scrollEm float32
		if c.cat == catScroll {
			scrollEm = 2 * float32(utf8.RuneCountInString(display)) * scale
			maxScrollEm = max(maxScrollEm, scrollEm)
		}
		bullets = append(bullets, Bullet{
			ID:          c.item.ID,
			TimeSec:     c.firstSec,
			Mode:        c.item.Mode,
			FontSize:    c.item.FontSize,
			Color:       c.item.Color,
			MidHash:     c.item.MidHash,
			RawText:     raw,
			DisplayText: display,
			Count:       c.count,
			Scale:       scale,
			ScrollEm:    scrollEm,
		})
	}

	result := Batch{all: bullets, active: active[head:], MaxScrollEm: maxScrollEm}
	if opts.DensityLimit > 0 {
		const onScreenSec = 6.0
		kept := make([]Bullet, 0, len(bullets))
		var activeTimes []float64
		for _, b := range bullets {
			w := 0
			for _, t := range activeTimes {
				if b.TimeSec-t <= onScreenSec {
					activeTimes[w] = t
					w++
				}
			}
			activeTimes = activeTimes[:w]
			if len(activeTimes) >= opts.DensityLimit {
				continue
			}
			activeTimes = append(activeTimes, b.TimeSec)
			kept = append(kept, b)
		}
		bullets = kept
	}

	result.Bullets = bullets
	return result
}
