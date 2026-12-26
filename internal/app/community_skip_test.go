package app

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/danmaku"
	"github.com/ZiyuZ/PiliFlow/internal/sponsorblock"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo/ui"
)

func TestCommunitySkipAndUndo(t *testing.T) {
	for _, mode := range []string{"prompt", "auto"} {
		t.Run(mode, func(t *testing.T) {
			a, b, _ := batchPlayback(t)
			c := a.cfg.Peek()
			c.Player.CommunitySkip = true
			if mode == "prompt" {
				c.Player.CommunityAuto = nil
				c.Player.CommunityPrompt = true
			}
			c.Player.DanmakuAirdrop = false
			a.cfg.Set(c)
			tl := newVideoTimeline(b.ctx, "BV1", 5, 10)
			tl.community.Set([]danmaku.AirdropPoint{{TriggerSec: 10, TargetSec: 25, Category: "sponsor", Label: "赞助广告"}})
			b.vod.timeline.Set(tl)
			b.stream.Set(&streamInfo{})
			v := ui.NewTester(func() {
				a.watchCommunitySkips()
				a.airdropPrompt(b.id, theme.ResolveCinema(), func() bool { return false })
			}, 960, 540)
			defer v.Close()
			a.ctrl.Pause()
			a.seek(12 * time.Second)
			v.Advance(100 * time.Millisecond)
			if a.ctrl.Position.Peek() != 12*time.Second {
				t.Fatal("jump while paused")
			}
			if mode == "prompt" {
				if err := v.Click("跳过"); err != nil {
					t.Fatal(err)
				}
			} else {
				a.ctrl.Play()
			}
			v.Advance(100 * time.Millisecond)
			if a.ctrl.Position.Peek() != 25*time.Second {
				t.Fatal("skip", a.ctrl.Position.Peek())
			}
			if err := v.Click("撤销"); err != nil {
				t.Fatal(err)
			}
			v.Advance(200 * time.Millisecond)
			if a.ctrl.Position.Peek() != 12*time.Second {
				t.Fatal("undo", a.ctrl.Position.Peek())
			}
			if _, ok := v.Find("跳过"); ok {
				t.Fatal("repeated prompt")
			}
		})
	}
}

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

func TestCommunityCategoryControls(t *testing.T) {
	a, _, _ := batchPlayback(t)
	v := ui.NewTester(func() { a.communitySettings(theme.Resolve(true)) }, 850, 630)
	defer v.Close()
	step := func() { v.Advance(400 * time.Millisecond) }
	click := func(label string) {
		t.Helper()
		if err := v.Click(label); err != nil {
			t.Fatal(err)
		}
		step()
	}
	step()
	click("启用社区空降")
	click("选择空降分类")
	if !a.cfg.Peek().Player.CommunitySkip || !slices.Equal(a.cfg.Peek().Player.CommunityAuto, []string{"sponsor", "interaction", "padding"}) {
		t.Fatal("wrong default categories")
	}
	click("赞助广告")
	click("片头与过场")
	ids := a.cfg.Peek().Player.CommunityAuto
	if !slices.Contains(ids, "intro") || slices.Contains(ids, "sponsor") {
		t.Fatal(ids)
	}
	for _, id := range slices.Clone(ids) {
		click(communityKinds[id].name)
	}
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := store.Save(path, a.cfg.Peek()); err != nil {
		t.Fatal(err)
	}
	if loaded, err := store.Load(path); err != nil || !loaded.Player.CommunitySkip || len(loaded.Player.CommunityAuto) != 0 {
		t.Fatal("disabled categories not retained", err, loaded.Player.CommunityAuto)
	}
	click("恢复默认空降分类")
	click("关闭空降分类")
	if !slices.Equal(a.cfg.Peek().Player.CommunityAuto, []string{"sponsor", "interaction", "padding"}) {
		t.Fatal("restore defaults")
	}
}
