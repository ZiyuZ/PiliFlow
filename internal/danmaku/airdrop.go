package danmaku

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
)

// AirdropPoint describes a local jump cue or a community-marked interval.
type AirdropPoint struct {
	TriggerSec float64
	TargetSec  float64
	Votes      int
	Label      string
	Category   string // empty for local cues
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
	pinnedExplicit bool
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

// Match complete runs of digits so a malformed timestamp cannot produce a
// valid-looking suffix. Both Chinese and ASCII separators are common.
var cueTime = regexp.MustCompile(`([0-9]+)([:：分])([0-9]+)(?:[:：]([0-9]+))?`)

func cueTarget(s string, after, duration float64) (float64, bool) {
	if !containsAny(s, airdropKeywords...) {
		return 0, false
	}
	for _, sec := range CommentTimes(s, duration) {
		if sec > after && (duration <= 0 || sec < duration-2) {
			return sec, true
		}
	}
	return 0, false
}

func CommentTimes(s string, duration float64) []float64 {
	var times []float64
	for _, m := range cueTime.FindAllStringSubmatch(s, -1) {
		if len(m[1]) > 3 || len(m[3]) > 2 || len(m[4]) > 2 {
			continue
		}
		first, _ := strconv.Atoi(m[1])
		second, _ := strconv.Atoi(m[3])
		if second >= 60 {
			continue
		}
		sec := first*60 + second
		if m[4] != "" {
			third, _ := strconv.Atoi(m[4])
			if m[2] == "分" || third >= 60 {
				continue
			}
			sec = sec*60 + third
		}
		if t := float64(sec); duration <= 0 || t < duration {
			times = append(times, t)
		}
	}
	return times
}

// DetectAirdrops combines independent danmaku and comment cues in target
// order, returning the strongest suggestions sorted by trigger time.
func DetectAirdrops(items []bili.DanmakuItem, comments []bili.Comment, durationSec float64) []AirdropPoint {
	var votes []vote
	for _, item := range items {
		if target, ok := cueTarget(item.Text, item.TimeSec+4, durationSec); ok {
			votes = append(votes, vote{trigger: item.TimeSec, target: target, weight: 1, label: inferLabel(item.Text)})
		}
	}

	for _, c := range comments {
		if !c.Pinned && c.Likes < 20 {
			continue
		}
		weight := 1
		if c.Pinned {
			weight = 2
		}
		seen := make(map[float64]bool)
		for line := range strings.SplitSeq(c.Content, "\n") {
			target, ok := cueTarget(line, 0, durationSec)
			if !ok || seen[target] {
				continue
			}
			seen[target] = true
			votes = append(votes, vote{
				trigger: max(0, target-commentUnknownGap),
				target:  target, weight: weight, label: inferLabel(line),
				pinnedExplicit: c.Pinned && containsAny(line, "空降", "广告结束", "正片"),
			})
		}
	}

	slices.SortStableFunc(votes, func(a, b vote) int { return cmp.Compare(a.target, b.target) })
	var points []AirdropPoint
	for len(votes) > 0 {
		n := 1
		for n < len(votes) && votes[n].target-votes[0].target <= clusterToleranceSec {
			n++
		}
		group := votes[:n]
		votes = votes[n:]
		if n == 1 && !group[0].pinnedExplicit {
			continue
		}
		point := consensus(group)
		if i := len(points) - 1; i >= 0 && point.TargetSec-points[i].TargetSec <= dedupTargetSec {
			if point.Votes > points[i].Votes {
				points[i] = point
			}
			continue
		}
		points = append(points, point)
	}
	slices.SortStableFunc(points, func(a, b AirdropPoint) int { return cmp.Compare(a.TriggerSec, b.TriggerSec) })
	return points
}

// The target is the group's median. Prompt at the tenth percentile of the
// trigger times so one premature message does not dominate a busy segment.
func consensus(group []vote) AirdropPoint {
	n := len(group)
	triggers := make([]float64, n)
	counts := make(map[string]int)
	total := 0
	for i, v := range group {
		total += v.weight
		triggers[i] = v.trigger
		counts[v.label]++
	}
	label := group[0].label
	for _, v := range group[1:] {
		if counts[v.label] > counts[label] {
			label = v.label
		}
	}
	slices.Sort(triggers)
	return AirdropPoint{
		TriggerSec: triggers[(n-1)/10],
		TargetSec:  (group[(n-1)/2].target + group[n/2].target) / 2,
		Votes:      total, Label: label,
	}
}
