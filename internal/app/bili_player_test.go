package app

import (
	"context"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo/ui"
)

func TestPlaybackDispatchAfterTabClose(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	dispatch := make(chan func(), 1)
	a.SetBili(bili.NewClient(), func(fn func()) { dispatch <- fn })
	defer a.stopSession()
	id := a.tabs.OpenVideo(tabs.VideoSnapshot{ID: "BV17x411w7KC", Title: "分集测试", DurationSec: 60, DrawerOpen: true, DrawerTab: tabs.DrawerTabEpisodes}, true)
	a.tabs.SetPlaying(id)
	ctx, cancel := context.WithCancel(a.session)
	defer cancel()
	b := newPlayback(ctx, cancel, id)
	a.live.Set(b)
	view := ui.NewTester(a.View, 1320, 820)
	defer view.Close()
	view.Advance(time.Second)
	b.vod.detail.Set(&bili.VideoDetail{Pages: []bili.VideoPage{{CID: 42, Page: 1, Part: "第一集", DurationSec: 60}}})
	b.stream.Set(&streamInfo{options: []bili.QualityOption{{QN: 80, Label: "1080P"}}, label: "1080P"})
	view.Advance(time.Second)
	for _, label := range []string{"第一集", "切换清晰度", "切换弹幕"} {
		if _, ok := view.Find(label); !ok {
			t.Fatal(label)
		}
	}
	a.tabs.UpdateVideo(id, func(v *tabs.VideoSnapshot) { v.DrawerTab = tabs.DrawerTabDanmaku })
	b.dm.Set(&result[bili.DanmakuItem]{items: []bili.DanmakuItem{{ID: 1, Text: "时间轴测试", TimeSec: 5, Mode: 1}}})
	view.Advance(time.Second)
	if _, ok := view.Find("时间轴测试"); !ok {
		t.Fatal("missing timeline")
	}
	if len(view.Untracked())+len(view.OwnedWrites())+len(view.StaticEffects()) != 0 {
		t.Fatal(view.Untracked(), view.OwnedWrites(), view.StaticEffects())
	}
	fetchPlayback(a, ctx, func(context.Context) (int, error) { return 1, nil }, func(int, error) { t.Fatal("closed tab accepted stale playback") })
	late := awaitDispatch(t, dispatch)
	a.closeRightTabs(tabs.BrowseTabID)
	if a.live.Peek() != nil || ctx.Err() == nil {
		t.Fatal("batch close retained playback")
	}
	late()
}
