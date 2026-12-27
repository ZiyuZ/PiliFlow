package danmaku

import "unicode"

func stripPunct(r rune) bool {
	switch r {
	case '~', '!', '?', '。', '.', ',', '、', '…', '—', '-', '_',
		'(', ')', '【', '】', '[', ']', '「', '」', '“', '”', '"':
		return true
	}
	return unicode.IsSpace(r)
}

// Canonical normalizes raw danmaku text for clustering: it trims and folds
// full-width ASCII, lowercases, strips common decorative punctuation/brackets,
// and compresses repeated runs (including repeated two-rune tokens).
func Canonical(raw string) string {
	var buf [64]rune
	comp := buf[:0]
	for _, r := range raw {
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		}
		r = unicode.ToLower(r)
		if stripPunct(r) {
			continue
		}
		// Compress runs of the same rune to at most two.
		n := len(comp)
		if n >= 2 && comp[n-1] == r && comp[n-2] == r {
			continue
		}
		comp = append(comp, r)
	}

	// Compress repeated two-rune tokens to at most two copies.
	out := comp[:0]
	for i := 0; i < len(comp); {
		if i+1 >= len(comp) {
			out = append(out, comp[i])
			break
		}
		a, b := comp[i], comp[i+1]
		j := i + 2
		for j+1 < len(comp) && comp[j] == a && comp[j+1] == b {
			j += 2
		}
		out = append(out, comp[i:min(i+4, j)]...)
		i = j
	}
	return string(out)
}

// Exact matches were already resolved by the cluster index. Check only
// recent messages of the same kind, using their cached rune counts.
func fuzzyMatch(active []*cluster, key clusterKey, length int) *cluster {
	if length < 4 {
		return nil
	}
	for i, start := len(active)-1, max(0, len(active)-64); i >= start; i-- {
		c := active[i]
		if c.cat != key.cat || c.canonLen < 4 {
			continue
		}
		limit := 1
		if min(length, c.canonLen) >= 8 {
			limit = 2
		}
		if diff := length - c.canonLen; diff < -limit || diff > limit {
			continue
		}
		if levenshteinAtMost([]rune(key.canon), []rune(c.canon), limit) {
			return c
		}
	}
	return nil
}

func levenshteinAtMost(a, b []rune, maxDist int) bool {
	// Strip common prefix/suffix to shrink the DP grid.
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	a, b = a[start:], b[start:]
	endA, endB := len(a), len(b)
	for endA > 0 && endB > 0 && a[endA-1] == b[endB-1] {
		endA--
		endB--
	}
	a, b = a[:endA], b[:endB]
	if len(a) == 0 {
		return len(b) <= maxDist
	}
	if len(b) == 0 {
		return len(a) <= maxDist
	}
	var prevBuf, curBuf [96]int
	var prev, cur []int
	if len(b)+1 <= len(prevBuf) {
		prev = prevBuf[:len(b)+1]
		cur = curBuf[:len(b)+1]
	} else {
		prev = make([]int, len(b)+1)
		cur = make([]int, len(b)+1)
	}
	for j := 0; j <= len(b); j++ {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		rowMin := cur[0]
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j-1]+cost, prev[j]+1, cur[j-1]+1)
			rowMin = min(rowMin, cur[j])
		}
		if rowMin > maxDist {
			return false
		}
		prev, cur = cur, prev
	}
	return prev[len(b)] <= maxDist
}
