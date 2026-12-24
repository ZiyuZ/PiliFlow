package danmaku

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

var stripPunct = map[rune]bool{
	' ': true, '\t': true, '\n': true, '\r': true,
	'~': true, '！': true, '!': true, '？': true, '?': true,
	'。': true, '.': true, '，': true, ',': true, '、': true,
	'…': true, '—': true, '-': true, '_': true,
	'（': true, '）': true, '(': true, ')': true,
	'【': true, '】': true, '[': true, ']': true,
	'「': true, '」': true, '“': true, '”': true, '"': true,
}

func foldFullWidth(r rune) rune {
	if r >= 0xFF01 && r <= 0xFF5E {
		return r - 0xFEE0
	}
	if r == 0x3000 {
		return ' '
	}
	return r
}

// Canonical normalizes raw danmaku text for clustering: it trims and folds
// full-width ASCII, lowercases, strips common decorative punctuation/brackets,
// and compresses repeated runs (including repeated two-rune tokens).
func Canonical(raw string) string {
	raw = strings.TrimSpace(raw)
	var b strings.Builder
	for _, r := range raw {
		r = foldFullWidth(r)
		if unicode.IsSpace(r) || stripPunct[r] {
			continue
		}
		r = unicode.ToLower(r)
		if stripPunct[r] {
			continue
		}
		b.WriteRune(r)
	}

	runes := []rune(b.String())
	if len(runes) == 0 {
		return ""
	}

	// Compress runs of the same rune to at most two.
	comp := make([]rune, 0, len(runes))
	for _, r := range runes {
		n := len(comp)
		if n >= 2 && comp[n-1] == r && comp[n-2] == r {
			continue
		}
		comp = append(comp, r)
	}

	// Compress repeated two-rune tokens to at most two copies.
	out := make([]rune, 0, len(comp))
	for i := 0; i < len(comp); {
		if i+1 >= len(comp) {
			out = append(out, comp[i])
			break
		}
		a, b := comp[i], comp[i+1]
		copies := 1
		j := i + 2
		for j+1 < len(comp) && comp[j] == a && comp[j+1] == b {
			copies++
			j += 2
		}
		if copies > 2 {
			copies = 2
		}
		for k := 0; k < copies; k++ {
			out = append(out, a, b)
		}
		i = j
	}
	return string(out)
}

// Similar reports whether two canonical forms are similar enough to merge.
// It requires an exact match when the strings are equal and non-empty; otherwise
// it allows a small rune edit distance for sufficiently long strings.
func Similar(a, b string) bool {
	if a == b {
		return a != ""
	}
	la, lb := utf8.RuneCountInString(a), utf8.RuneCountInString(b)
	if la < 4 || lb < 4 {
		return false
	}
	minLen := la
	if lb < minLen {
		minLen = lb
	}
	maxDist := 1
	if minLen >= 8 {
		maxDist = 2
	}
	diff := la - lb
	if diff < 0 {
		diff = -diff
	}
	if diff > maxDist {
		return false
	}
	ra, rb := []rune(a), []rune(b)
	return levenshteinAtMost(ra, rb, maxDist)
}

func levenshteinAtMost(a, b []rune, maxDist int) bool {
	if len(a) == 0 {
		return len(b) <= maxDist
	}
	if len(b) == 0 {
		return len(a) <= maxDist
	}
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
			v := prev[j-1] + cost
			if ins := prev[j] + 1; ins < v {
				v = ins
			}
			if del := cur[j-1] + 1; del < v {
				v = del
			}
			cur[j] = v
			if v < rowMin {
				rowMin = v
			}
		}
		if rowMin > maxDist {
			return false
		}
		prev, cur = cur, prev
	}
	return prev[len(b)] <= maxDist
}
