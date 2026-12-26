package app

import (
	"context"
	"math"
	"slices"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/danmaku"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/sponsorblock"
	"github.com/egoist/mygo/ui"
)

type skipUndo struct {
	from time.Duration
	name string
}

func (a *App) communityTimeline() *videoTimeline {
	p := a.cfg.Get().Player
	if p.Incognito || !p.CommunitySkip {
		return nil
	}
	b := a.live.Get()
	if !b.isVOD() || b.vod.season != nil {
		return nil
	}
	t := a.currentTimeline(b.id)
	if t == nil || t.bvid == "" || t.cid <= 0 {
		return nil
	}
	return t
}

// Follow the playing session even with the video surface unmounted.
func (a *App) watchCommunitySkips() {
	a.watchCommunitySegments(sponsorblock.Fetch)
	ui.Watch(func() danmaku.AirdropPoint {
		t := a.communityTimeline()
		if t == nil || a.ctrl.Status.Get() != player.Playing {
			return danmaku.AirdropPoint{}
		}
		b := a.live.Get()
		if b.vod.resumePromptSec.Get() > 0 {
			return danmaku.AirdropPoint{}
		}
		community := t.community.Get()
		if len(community) == 0 {
			return danmaku.AirdropPoint{}
		}
		pos := a.ctrl.Progress.Get().Seconds()
		selected := a.cfg.Get().Player.CommunityAuto
		for _, pt := range community {
			if inCommunitySegment(pt, pos) && slices.Contains(selected, pt.Category) && !b.vod.dismissedDrops.Get()[pt.TargetSec] {
				return pt
			}
		}
		return danmaku.AirdropPoint{}
	}, func(pt, _ danmaku.AirdropPoint) {
		if pt.Category != "" {
			a.skipCommunity(a.live.Peek(), pt, true)
		}
	})
}

func (a *App) watchCommunitySegments(fetch func(context.Context, string, int64, float64) ([]sponsorblock.Segment, error)) {
	ui.Watch(func() *videoTimeline {
		t := a.communityTimeline()
		if t == nil || a.ctrl.Duration.Get() <= 0 {
			return nil
		}
		return t
	}, func(t, _ *videoTimeline) {
		if t == nil || t.community.Peek() != nil {
			return
		}
		ctx, cancel := context.WithCancel(t.ctx)
		ui.OnCleanup(cancel)
		bvid, cid, duration := t.bvid, t.cid, a.ctrl.Duration.Peek().Seconds()
		fetchPlayback(a, ctx, func(ctx context.Context) ([]sponsorblock.Segment, error) {
			return fetch(ctx, bvid, cid, duration)
		}, func(segments []sponsorblock.Segment, err error) {
			if err != nil || ui.Untrack(a.communityTimeline) != t {
				return
			}
			points := make([]danmaku.AirdropPoint, len(segments))
			for i, seg := range segments {
				points[i] = danmaku.AirdropPoint{TriggerSec: seg.Start, TargetSec: seg.End, Label: communityKinds[seg.Category].name, Category: seg.Category}
			}
			t.community.Set(points)
		})
	})
}

// Keep local cues for other moments, but don't prompt twice for the same segment.
func mergeDrops(community, local []danmaku.AirdropPoint) []danmaku.AirdropPoint {
	if len(community) == 0 {
		return local
	}
	if len(local) == 0 {
		return community
	}
	out := append([]danmaku.AirdropPoint(nil), community...)
next:
	for _, cue := range local {
		for _, seg := range community {
			if seg.Category == sponsorblock.Highlight {
				continue
			}
			if math.Abs(cue.TargetSec-seg.TargetSec) <= 5 || cue.TargetSec >= seg.TriggerSec && cue.TargetSec < seg.TargetSec {
				continue next
			}
		}
		out = append(out, cue)
	}
	return out
}

func inCommunitySegment(pt danmaku.AirdropPoint, pos float64) bool {
	return pos >= pt.TriggerSec && pos < pt.TargetSec-.5
}

func (a *App) skipCommunity(b *playback, pt danmaku.AirdropPoint, automatic bool) {
	t := ui.Untrack(a.communityTimeline)
	if t == nil || a.live.Peek() != b || t.ctx.Err() != nil || !slices.Contains(t.community.Peek(), pt) {
		return
	}
	from := a.ctrl.Position.Peek()
	b.dismissDrop(pt)
	if automatic {
		// An opening ad may be marked before the cloud resume request returns.
		// Only a deliberate user seek should supersede that request.
		a.ctrl.Seek(seconds(pt.TargetSec))
		if a.syncSeek != nil {
			a.syncSeek()
		}
	} else {
		a.seek(seconds(pt.TargetSec))
	}
	undo := &skipUndo{from, pt.Label}
	t.undoSkip.Set(undo)
	ui.Current().After(6*time.Second, func() {
		if t.ctx.Err() == nil && t.undoSkip.Peek() == undo {
			t.undoSkip.Set(nil)
		}
	})
}
