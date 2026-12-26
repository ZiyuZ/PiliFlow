package danmaku

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
)

// AirdropPoint is a consensus "jump to this timestamp" cue mined from danmaku
// and comments, intended to power smart skip / airdrop without any external
// SponsorBlock dependency.
type AirdropPoint struct {
	TriggerSec float64
	TargetSec  float64
	Votes      int
	Label      string
}

var airdropKeywords = []string{
	"空降", "指路", "课代表", "恰饭", "广告", "片头", "正片",
	"跳过", "拉到", "直接看", "结束", "防不胜防", "坐标", "传送",
}

const (
	clusterToleranceSec = 3.5
	dedupTargetSec      = 10.0
	commentUnknownGap   = 90.0
)

type vote struct {
	trigger        float64
	target         float64
	weight         int
	label          string
	triggerUnset   bool
	pinnedExplicit bool
}

func containsKeyword(s string) bool {
	for _, kw := range airdropKeywords {
		if strings.Contains(s, kw) {
			return true
		}
	}
	return false
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func inferLabel(s string) string {
	switch {
	case containsAny(s, "广告", "恰饭", "防不胜防"):
		return "跳过广告"
	case strings.Contains(s, "片头"):
		return "跳过片头"
	case strings.Contains(s, "正片"):
		return "正片开始"
	default:
		return "弹幕空降"
	}
}

func isASCIIDigit(r rune) bool { return r >= '0' && r <= '9' }

func parseDigits(rs []rune) (int, bool) {
	if len(rs) == 0 {
		return 0, false
	}
	n, err := strconv.Atoi(string(rs))
	if err != nil {
		return 0, false
	}
	return n, true
}

// extractTimestamps scans s for HH:MM:SS, MM:SS, M:SS, M分S秒 and M分S forms.
func extractTimestamps(s string) []float64 {
	rs := []rune(s)
	var out []float64
	for i := 0; i < len(rs); {
		if !isASCIIDigit(rs[i]) {
			i++
			continue
		}
		j := i
		for j < len(rs) && isASCIIDigit(rs[j]) {
			j++
		}
		firstLen := j - i
		if firstLen > 3 {
			i = j
			continue
		}
		first, ok := parseDigits(rs[i:j])
		if !ok {
			i = j
			continue
		}
		if j < len(rs) && (rs[j] == ':' || rs[j] == '：') {
			k := j + 1
			m := k
			for m < len(rs) && isASCIIDigit(rs[m]) {
				m++
			}
			if m > k && m-k <= 2 {
				second, _ := parseDigits(rs[k:m])
				if m < len(rs) && (rs[m] == ':' || rs[m] == '：') {
					// HH:MM:SS
					k2 := m + 1
					n := k2
					for n < len(rs) && isASCIIDigit(rs[n]) {
						n++
					}
					if n > k2 && n-k2 <= 2 {
						third, _ := parseDigits(rs[k2:n])
						if second < 60 && third < 60 {
							out = append(out, float64(first*3600+second*60+third))
							i = n
							continue
						}
					}
				} else if second < 60 {
					// MM:SS or M:SS
					out = append(out, float64(first*60+second))
					i = m
					continue
				}
			}
		}
		if j < len(rs) && rs[j] == '分' {
			k := j + 1
			m := k
			for m < len(rs) && isASCIIDigit(rs[m]) {
				m++
			}
			if m > k && m-k <= 2 {
				sec, _ := parseDigits(rs[k:m])
				if sec < 60 {
					end := m
					if end < len(rs) && rs[end] == '秒' {
						end++
					}
					out = append(out, float64(first*60+sec))
					i = end
					continue
				}
			}
		}
		i = j
	}
	return out
}

func validTarget(t float64, durationSec float64) bool {
	if math.IsNaN(t) || math.IsInf(t, 0) || t <= 0 {
		return false
	}
	if durationSec > 0 && t >= durationSec-2 {
		return false
	}
	return true
}

func pickCommentTarget(text string, durationSec float64) (float64, bool) {
	for _, ts := range extractTimestamps(text) {
		if validTarget(ts, durationSec) {
			return ts, true
		}
	}
	return 0, false
}

// DetectAirdrops mines danmaku and comments for consensus skip/airdrop cues.
// The result is deterministic, uses no network access, and is sorted by
// TriggerSec.
func DetectAirdrops(items []bili.DanmakuItem, comments []bili.Comment, durationSec float64) []AirdropPoint {
	var votes []vote

	for _, item := range items {
		if !containsKeyword(item.Text) {
			continue
		}
		var target float64
		found := false
		for _, ts := range extractTimestamps(item.Text) {
			if validTarget(ts, durationSec) && ts > item.TimeSec+4 {
				target = ts
				found = true
				break
			}
		}
		if !found {
			continue
		}
		votes = append(votes, vote{
			trigger: item.TimeSec,
			target:  target,
			weight:  1,
			label:   inferLabel(item.Text),
		})
	}

	for _, c := range comments {
		pinned := c.Pinned
		if !pinned && c.Likes < 20 {
			continue
		}
		weight := 1
		if pinned {
			weight = 2
		}
		for _, line := range strings.Split(c.Content, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || !containsKeyword(line) {
				continue
			}
			target, ok := pickCommentTarget(line, durationSec)
			if !ok {
				continue
			}
			votes = append(votes, vote{
				target:         target,
				weight:         weight,
				label:          inferLabel(line),
				triggerUnset:   true,
				pinnedExplicit: pinned && containsAny(line, "空降", "广告结束", "正片"),
			})
		}
	}

	// Resolve comment votes with unknown triggers. Sorting targets once lets
	// each comment vote check for corroborating votes inside ±3.5s using two
	// binary searches (O(V log V)) instead of scanning all votes (O(V²)).
	sortedTargets := make([]float64, len(votes))
	for i := range votes {
		sortedTargets[i] = votes[i].target
	}
	sort.Float64s(sortedTargets)

	resolved := make([]vote, 0, len(votes))
	for _, v := range votes {
		if v.triggerUnset {
			allowed := v.pinnedExplicit
			if !allowed && len(sortedTargets) > 1 {
				lo := sort.Search(len(sortedTargets), func(i int) bool {
					return sortedTargets[i] >= v.target-clusterToleranceSec
				})
				hi := sort.Search(len(sortedTargets), func(i int) bool {
					return sortedTargets[i] > v.target+clusterToleranceSec
				})
				// The window always contains v itself, so a count of at
				// least two means another vote corroborates it.
				allowed = hi-lo >= 2
			}
			if !allowed {
				continue
			}
			v.trigger = v.target - commentUnknownGap
			if v.trigger < 0 {
				v.trigger = 0
			}
		}
		resolved = append(resolved, v)
	}
	votes = resolved
	if len(votes) == 0 {
		return nil
	}

	sort.SliceStable(votes, func(i, j int) bool { return votes[i].target < votes[j].target })

	type voteCluster struct {
		anchor float64
		votes  []vote
	}
	var clusters []voteCluster
	for _, v := range votes {
		if len(clusters) == 0 || v.target-clusters[len(clusters)-1].anchor > clusterToleranceSec {
			clusters = append(clusters, voteCluster{anchor: v.target, votes: []vote{v}})
			continue
		}
		c := &clusters[len(clusters)-1]
		c.votes = append(c.votes, v)
	}

	var points []AirdropPoint
	for _, c := range clusters {
		total := 0
		targets := make([]float64, 0, len(c.votes))
		triggers := make([]float64, 0, len(c.votes))
		labelCounts := make(map[string]int)
		var labelOrder []string
		for _, v := range c.votes {
			total += v.weight
			targets = append(targets, v.target)
			triggers = append(triggers, v.trigger)
			if _, seen := labelCounts[v.label]; !seen {
				labelOrder = append(labelOrder, v.label)
			}
			labelCounts[v.label]++
		}
		if total < 2 {
			continue
		}
		sort.Float64s(targets)
		sort.Float64s(triggers)
		var median float64
		if n := len(targets); n%2 == 1 {
			median = targets[n/2]
		} else {
			median = (targets[n/2-1] + targets[n/2]) / 2
		}
		idx := int(math.Ceil(0.1*float64(len(triggers)))) - 1
		if idx < 0 {
			idx = 0
		}
		if idx >= len(triggers) {
			idx = len(triggers) - 1
		}
		trigger := triggers[idx]
		label := labelOrder[0]
		best := -1
		for _, l := range labelOrder {
			if labelCounts[l] > best {
				best = labelCounts[l]
				label = l
			}
		}
		points = append(points, AirdropPoint{
			TriggerSec: trigger,
			TargetSec:  median,
			Votes:      total,
			Label:      label,
		})
	}

	// Deduplicate points whose targets are within 10 seconds.
	sort.SliceStable(points, func(i, j int) bool { return points[i].TargetSec < points[j].TargetSec })
	var dedup []AirdropPoint
	for _, p := range points {
		if len(dedup) > 0 && math.Abs(p.TargetSec-dedup[len(dedup)-1].TargetSec) <= dedupTargetSec {
			if p.Votes > dedup[len(dedup)-1].Votes {
				dedup[len(dedup)-1] = p
			}
			continue
		}
		dedup = append(dedup, p)
	}
	sort.SliceStable(dedup, func(i, j int) bool { return dedup[i].TriggerSec < dedup[j].TriggerSec })
	return dedup
}
