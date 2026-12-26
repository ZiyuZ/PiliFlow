package app

import (
	"testing"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
)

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
