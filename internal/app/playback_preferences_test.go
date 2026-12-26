package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
)

func TestDanmakuClockPauseAndSeek(t *testing.T) {
	var c danmakuClock
	now := time.Unix(100, 0)
	pos := c.tick(now, 5, 1, true)
	for i := 1; i <= 30; i++ {
		next := c.tick(now.Add(time.Duration(i)*8*time.Millisecond), 5, 1, true)
		if next <= pos {
			t.Fatalf("clock stopped at frame %d", i)
		}
		pos = next
	}
	if got := c.tick(now.Add(time.Second), 5, 1, false); got != pos {
		t.Fatalf("pause moved from %v to %v", pos, got)
	}
	if got := c.tick(now.Add(time.Minute), 370, 1, false); got != 370 {
		t.Fatal("paused seek", got)
	}
	if got := c.tick(now.Add(time.Hour), 370, 1, true); got != 370 {
		t.Fatal("resume", got)
	}
	if got := c.tick(now.Add(time.Hour+time.Millisecond), 15, 1, true); got != 15 {
		t.Fatal("playing seek", got)
	}
}

func TestDanmakuMergeOutOfOrder(t *testing.T) {
	later := []bili.DanmakuItem{{ID: 2, TimeSec: 360}, {ID: 3, TimeSec: 361}}
	items, appended := mergeSegment(later, []bili.DanmakuItem{later[0], {ID: 1, TimeSec: 351}})
	if appended || len(items) != 3 || items[0].ID != 1 || items[1].ID != 2 || items[2].ID != 3 || later[0].ID != 2 {
		t.Fatal(items, later)
	}
}

func TestRememberRateAcrossVideos(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences.toml")
	a := New(store.DefaultConfig(), path, tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.open(catalog[0].snapshot(), true)
	a.chooseRate(2.5)
	a.open(catalog[1].snapshot(), true)
	defer func() { _ = a.cfgSaver.Close(a.cfg.Peek()) }()
	if err := a.cfgSaver.Flush(a.cfg.Peek()); err != nil {
		t.Fatal(err)
	}
	cfg, err := store.Load(path)
	if err != nil || cfg.Player.PlaybackRate != 2.5 || a.ctrl.Rate.Peek() != 2.5 {
		t.Fatal(err, cfg.Player.PlaybackRate, a.ctrl.Rate.Peek())
	}
	a.change(func(c *store.Config) { c.Player.RememberRate = false })
	a.chooseRate(1.5)
	a.open(catalog[2].snapshot(), true)
	if a.ctrl.Rate.Peek() != 1 || a.cfg.Peek().Player.PlaybackRate != 2.5 {
		t.Fatal("unexpected rate after disabling memory")
	}
}

func TestMergeSegmentPrefix(t *testing.T) {
	old := []bili.DanmakuItem{{ID: 7, TimeSec: 1}}
	add := []bili.DanmakuItem{{ID: 8, TimeSec: 4}, {ID: 7, TimeSec: 1}, {ID: 9, TimeSec: 3}, {ID: 9, TimeSec: 3}}
	got, ok := mergeSegment(old, add)
	if !ok || len(got) != 3 || got[0] != old[0] || got[1].ID != 9 || add[0].ID != 8 {
		t.Fatal(got, add)
	}
}
