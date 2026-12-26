package app

import (
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/danmaku"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo/ui"
)

type batchScorer struct{ calls int }

func (s *batchScorer) Score(item bili.DanmakuItem) float64 {
	s.calls++
	if item.Text == "低分" {
		return .1
	}
	return .9
}

func TestBatch4Renderer(t *testing.T) {
	a, b, dispatch := batchPlayback(t)
	b.dm.Set(&result[bili.DanmakuItem]{items: []bili.DanmakuItem{
		{ID: 1, Mode: 1, TimeSec: 1, Text: "前方高能"}, {ID: 2, Mode: 1, TimeSec: 2, Text: "前方高能"}, {ID: 3, Mode: 1, TimeSec: 3, Text: "前方高能"}, {ID: 4, Mode: 1, TimeSec: 4, Text: "低分"},
	}})
	v := ui.NewTester(func() { a.danmaku(b.id, func() bool { return false }) }, 800, 420)
	defer v.Close()
	v.Advance(time.Second)
	awaitDispatch(t, dispatch)()
	v.Advance(time.Second)
	if b.processed == nil || len(b.processed.items) != 2 || b.processed.items[0].DisplayText != "前方高能 ×3" || b.processed.items[0].Scale <= 1 {
		t.Fatalf("merged: %+v", b.processed)
	}
	lanes := []bullet{{start: 0, end: 5}, {start: 0, end: 1}}
	if admitBullet(lanes, b.processed.items[1], 1) || !admitBullet(lanes, b.processed.items[0], 1) || !admitBullet(lanes, b.processed.items[1], 2) {
		t.Fatal("density cap or merged priority")
	}
	scorer := &batchScorer{}
	a.SetDanmakuScorer(scorer)
	v.Advance(time.Second)
	awaitDispatch(t, dispatch)()
	a.seek(3 * time.Second)
	a.change(func(c *store.Config) { c.Player.DanmakuOpacity = .6 })
	v.Advance(time.Second)
	if scorer.calls != 4 || len(b.processed.items) != 1 {
		t.Fatal(scorer.calls, b.processed.items)
	}
	a.SetDanmakuScorer(nil)
	a.change(func(c *store.Config) { c.Player.DanmakuMerge = false })
	v.Advance(time.Second)
	// Clearing the scorer and disabling merge can enqueue separate jobs.
	for b.processingBullets {
		awaitDispatch(t, dispatch)()
	}
	if len(b.processed.items) != 4 {
		t.Fatal(b.processed.items)
	}
}

func TestLargeDanmakuBatchDoesNotReplaceNewerResults(t *testing.T) {
	a, b, dispatch := batchPlayback(t)
	items := make([]bili.DanmakuItem, 600)
	for i := range items {
		items[i] = bili.DanmakuItem{ID: int64(i + 1), Mode: 1, Text: "测试弹幕"}
	}
	b.dm.Set(&result[bili.DanmakuItem]{items: items})
	if a.processedBullets(b) != nil {
		t.Fatal("large batch ran synchronously")
	}
	stale := awaitDispatch(t, dispatch)
	b.dm.Set(&result[bili.DanmakuItem]{items: items[:1]})
	if a.processedBullets(b) != nil {
		t.Fatal("small batch ran synchronously")
	}
	stale()
	if a.processedBullets(b) != nil {
		t.Fatal("stale result replaced new data")
	}
	awaitDispatch(t, dispatch)()
	current := a.processedBullets(b)
	if current == nil || len(current.items) != 1 || current.items[0].Count != 1 {
		t.Fatal("missing small batch")
	}
	b.dm.Set(&result[bili.DanmakuItem]{items: items})
	if a.processedBullets(b) != current {
		t.Fatal("existing lanes disappeared")
	}
	awaitDispatch(t, dispatch)()
	if got := a.processedBullets(b); got == nil || len(got.items) != 1 || got.items[0].Count != len(items) {
		t.Fatal("missing merged batch")
	}
}

func TestConcurrentDanmakuSegments(t *testing.T) {
	a, b, dispatch := batchPlayback(t)
	b.vod.dmCtx = b.ctx
	a.addDanmakuItems(b, []bili.DanmakuItem{{ID: 2, TimeSec: 370}})
	a.addDanmakuItems(b, []bili.DanmakuItem{{ID: 1, TimeSec: 1}})
	// The second result must be rebased on the first completed merge.
	for range 3 {
		awaitDispatch(t, dispatch)()
	}
	items := b.dm.Peek().items
	if len(items) != 2 || items[0].ID != 1 || items[1].ID != 2 {
		t.Fatal(items)
	}
}

func TestBatch4Airdrop(t *testing.T) {
	a, b, _ := batchPlayback(t)
	b.vod.airdrops.Set([]danmaku.AirdropPoint{{Label: "跳过广告", TriggerSec: 10, TargetSec: 25, Votes: 3}, {Label: "跳过片头", TriggerSec: 30, TargetSec: 50, Votes: 4}})
	v := ui.NewTester(func() { a.airdropPrompt(b.id, theme.ResolveCinema(), func() bool { return false }) }, 960, 540)
	defer v.Close()
	check := func(sec int, want bool) {
		t.Helper()
		a.seek(time.Duration(sec) * time.Second)
		v.Advance(time.Millisecond * 30)
		if _, ok := v.Find("空降"); ok != want {
			t.Fatalf("at %d: visible=%v", sec, ok)
		}
	}
	check(7, false)
	check(22, false)
	check(8, true)
	if err := v.Click("空降"); err != nil {
		t.Fatal(err)
	}
	if a.ctrl.Position.Peek() != 25*time.Second {
		t.Fatal(a.ctrl.Position.Peek())
	}
	check(12, false)
	check(32, true)
	if err := v.Click("关闭空降提示"); err != nil {
		t.Fatal(err)
	}
	check(33, false)
}

func TestBatch4BlockRules(t *testing.T) {
	a, _, _ := batchPlayback(t)
	a.path = filepath.Join(t.TempDir(), "config.toml")
	a.cfgSaver = store.NewConfigSaver(a.path, time.Hour, nil)
	v := ui.NewTester(func() { a.danmakuRuleEditor(theme.Resolve(false), "正则屏蔽", true) }, 600, 180)
	defer v.Close()
	v.Advance(time.Second)
	if err := v.Click("正则屏蔽输入"); err != nil {
		t.Fatal(err)
	}
	v.Type("[")
	if err := v.Click("添加正则屏蔽"); err != nil {
		t.Fatal(err)
	}
	v.Advance(time.Second)
	if len(a.cfg.Peek().Player.DanmakuBlockRegex) != 0 {
		t.Fatal("invalid regex stored")
	}
	_, parseErr := regexp.Compile("[")
	if _, ok := v.Find("正则表达式无效 · " + parseErr.Error()); !ok {
		t.Fatal("missing inline validation")
	}
	if err := a.addDanmakuRule("^test", true); err != nil {
		t.Fatal(err)
	}
	a.blockSender("")
	a.blockSender("abc123")
	a.blockSender("abc123")
	if err := a.cfgSaver.Close(a.cfg.Peek()); err != nil {
		t.Fatal(err)
	}
	c, err := store.Load(a.path)
	if err != nil || len(c.Player.DanmakuBlockUsers) != 1 || c.Player.DanmakuBlockUsers[0] != "abc123" || len(c.Player.DanmakuBlockRegex) != 1 {
		t.Fatal(err, c.Player)
	}
}

func TestBatch4MineAirdrops(t *testing.T) {
	a, b, _ := batchPlayback(t)
	v := ui.NewTester(func() { a.watchAirdrops(b.id) }, 800, 420)
	defer v.Close()
	waitFor := func(target float64) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			v.Advance(time.Millisecond * 10)
			if pts := b.vod.airdrops.Peek(); len(pts) == 1 && pts[0].TargetSec == target {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("wanted %v, got %+v", target, b.vod.airdrops.Peek())
	}
	b.vod.comments.Set(&commentList{result: result[bili.Comment]{items: []bili.Comment{{Pinned: true, Content: "空降 00:35"}}}})
	waitFor(35)
	b.vod.comments.Set(nil)
	b.dm.Set(&result[bili.DanmakuItem]{items: []bili.DanmakuItem{
		{ID: 1, TimeSec: 5, Mode: 1, Text: "空降 00:45"},
		{ID: 2, TimeSec: 7, Mode: 1, Text: "空降 00:45"},
		{ID: 3, TimeSec: 8, Mode: 1, Text: "空降 00:45"},
	}})
	waitFor(45)
}
