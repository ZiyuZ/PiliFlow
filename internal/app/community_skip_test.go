package app

import (
	"context"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/sponsorblock"
	"github.com/egoist/mygo/ui"
)

func TestCommunityPrivacyAndPartChange(t *testing.T) {
	a, b, dispatch := batchPlayback(t)
	tl := newVideoTimeline(b.ctx, "BV1", 5, 10)
	b.vod.timeline.Set(tl)
	b.stream.Set(&streamInfo{})
	v := ui.NewTester(func() {
		a.watchCommunitySegments(func(ctx context.Context, bv string, cid int64, duration float64) ([]sponsorblock.Segment, error) {
			return []sponsorblock.Segment{{Start: float64(cid), End: 25, Category: "interaction"}}, nil
		})
	}, 960, 540)
	defer v.Close()
	v.Advance(time.Second)
	if a.communityTimeline() != nil {
		t.Fatal("enabled by default")
	}
	c := a.cfg.Peek()
	c.Player.CommunitySkip = true
	c.Player.Incognito = true
	a.cfg.Set(c)
	v.Advance(time.Second)
	if a.communityTimeline() != nil {
		t.Fatal("queried in incognito")
	}
	c.Player.Incognito = false
	a.cfg.Set(c)
	v.Advance(time.Second)
	late := awaitDispatch(t, dispatch)
	next := newVideoTimeline(b.ctx, "BV1", 5, 11)
	b.vod.timeline.Set(next)
	v.Advance(time.Second)
	late()
	awaitDispatch(t, dispatch)()
	if tl.community.Peek() != nil || len(next.community.Peek()) != 1 || next.community.Peek()[0].TriggerSec != 11 {
		t.Fatal("wrong part")
	}
}
