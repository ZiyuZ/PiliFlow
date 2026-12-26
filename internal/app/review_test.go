package app

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo/ui"
)

type reviewTransport struct{}

func (reviewTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	switch r.URL.Path {
	case "/pbp/data", "/x/v2/dm/web/seg.so":
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: http.NoBody}, nil
	case "/x/web-interface/history/search":
		if r.URL.Query().Get("keyword") == "旧" {
			return batchResponse("0", `{"list":[{"title":"旧结果","history":{"bvid":"BV1"}}]}`), nil
		}
		return batchResponse("0", `{"list":[{"title":"新结果","history":{"bvid":"BV2"}}],"has_more":false}`), nil
	case "/x/web-interface/history/cursor":
		return batchResponse("0", `{"list":[{"title":"完整历史","history":{"bvid":"BV3"}}]}`), nil
	case "/x/v3/fav/folder/collected/list":
		return batchResponse("0", `{"list":[{"id":9,"title":"摄影教程","type":11,"media_count":6,"upper":{"name":"小树"}},{"id":9,"title":"风景合集","type":21,"media_count":18}]}`), nil
	case "/x/v3/fav/resource/list":
		return batchResponse("0", `{"medias":[{"id":10,"bvid":"BV10","title":"日落时的用光","duration":320,"upper":{"name":"小树"}}]}`), nil
	case "/x/v2/history/shadow":
		return batchResponse("0", "false"), nil
	case "/x/dm/filter/user":
		return batchResponse("0", `{"rule":[{"type":0,"filter":"过滤词"}]}`), nil
	}
	return batchResponse("-400", "{}"), nil
}

func TestReviewSubscriptionDialog(t *testing.T) {
	a, _, post := playbackWithClient(t, bili.NewClientWithTransport(reviewTransport{}))
	a.auth.Set(AuthSnapshot{Status: AuthSignedIn, Account: accountInfo{UID: "42"}})
	a.libraryKind.Set(librarySubscriptions)
	a.favoritesCount.Set(67)
	v := ui.NewTester(func() { a.browse(theme.Light, tabs.SectionFavorites) }, 960, 620)
	defer v.Close()
	step := func() { v.Advance(time.Second) }
	step()
	awaitDispatch(t, post)()
	step()
	if _, ok := v.Find("风景合集"); !ok {
		t.Fatal(v.Texts())
	}
	if err := v.Click("摄影教程"); err != nil {
		t.Fatal(err)
	}
	step()
	awaitDispatch(t, post)()
	step()
	if _, ok := v.Find("日落时的用光"); !ok {
		t.Fatal(v.Texts())
	}
	if a.favoritesCount.Peek() != 67 || a.feeds[tabs.SectionFavorites].state.Peek() != nil {
		t.Fatal("subscription mutated personal favorites")
	}
	if err := v.Click("关闭订阅内容"); err != nil {
		t.Fatal(err)
	}
	step()
	if _, ok := v.Find("日落时的用光"); ok {
		t.Fatal("dialog did not close")
	}
}

func TestReviewHistorySearchAndExpiry(t *testing.T) {
	a, _, post := playbackWithClient(t, bili.NewClientWithTransport(reviewTransport{}))
	a.auth.Set(AuthSnapshot{Status: AuthSignedIn, Account: accountInfo{UID: "42"}})
	f := a.feeds[tabs.SectionHistory]
	a.loadPage(tabs.SectionHistory, 0, false, &folderFilter{keyword: "旧"})
	stale := awaitDispatch(t, post)
	a.loadPage(tabs.SectionHistory, 0, false, &folderFilter{keyword: "新"})
	awaitDispatch(t, post)()
	stale()
	if d := f.state.Peek(); d.query != "新" || len(d.items) != 1 || d.items[0].BVID != "BV2" {
		t.Fatal(d)
	}
	v := ui.NewTester(func() { a.browse(theme.Light, tabs.SectionHistory) }, 920, 580)
	defer v.Close()
	step := func() { v.Advance(time.Second) }
	step()
	awaitDispatch(t, post)()
	step()
	if err := v.Click("清除历史搜索"); err != nil {
		t.Fatal(err)
	}
	step()
	awaitDispatch(t, post)()
	step()
	if _, ok := v.Find("完整历史"); !ok {
		t.Fatal(v.Texts())
	}
	a.reload(tabs.SectionHistory)
	stale = awaitDispatch(t, post)
	badgeCtx, cancelBadge := context.WithCancel(a.session)
	defer cancelBadge()
	a.folderRequest = cancelBadge
	a.expireAuth(&bili.APIError{Code: -101})
	if badgeCtx.Err() == nil || a.folderRequest != nil {
		t.Fatal("pending badge request survived account expiry")
	}
	stale()
	step()
	if f.state.Peek() != nil {
		t.Fatal("history returned after account expiry")
	}
}

func TestReviewSubtitlesAndDanmaku(t *testing.T) {
	a, b, post := playbackWithClient(t, bili.NewClientWithTransport(reviewTransport{}))
	a.auth.Set(AuthSnapshot{Status: AuthSignedIn})
	a.change(func(c *store.Config) { c.Player.DanmakuCloud = true })
	late := awaitDispatch(t, post)
	a.change(func(c *store.Config) { c.Player.DanmakuCloud = false })
	late()
	if a.cloudRules.Peek() != nil {
		t.Fatal("cancelled rules applied")
	}
	a.change(func(c *store.Config) {
		c.Player.DanmakuCloud = true
		c.Player.DanmakuBlockKeywords = []string{"本地词"}
	})
	awaitDispatch(t, post)()
	b.dm.Set(&result[bili.DanmakuItem]{items: []bili.DanmakuItem{{Mode: 1, Text: "过滤词"}, {Mode: 1, Text: "本地词"}, {Mode: 1, Text: "保留"}}})
	a.processedBullets(b)
	awaitDispatch(t, post)()
	if len(b.processed.items) != 1 || b.processed.items[0].DisplayText != "保留" || len(a.cfg.Peek().Player.DanmakuBlockKeywords) != 1 {
		t.Fatal(b.processed.items)
	}
	b.vod.activeSub.Set(1)
	b.vod.secondary.activeSub.Set(2)
	b.vod.subCues.Set([]bili.SubtitleCue{{To: 20, Content: "山川"}})
	b.vod.secondary.subCues.Set([]bili.SubtitleCue{{To: 20, Content: "Mountains"}})
	v := ui.NewTester(func() { a.subtitleOverlay(b.id, theme.Light, func() bool { return false }) }, 820, 420)
	defer v.Close()
	v.Advance(time.Second)
	if _, ok := v.Find("山川\nMountains"); !ok {
		t.Fatal(v.Texts())
	}
	inset := b.vod.subtitleInset.Peek()
	if inset < 150 || float32(bulletLanes(420, 32, 1, inset, true)*32) > 420-inset {
		t.Fatal("subtitle overlap", inset)
	}
	a.selectSubtitle(b, bili.SubtitleTrack{})
	v.Advance(time.Second)
	if b.vod.secondary.activeSub.Peek() != 0 || b.vod.subtitleInset.Peek() != 0 {
		t.Fatal("secondary track or inset leaked")
	}
}

func TestReviewSubtitleImportFailure(t *testing.T) {
	a, b, post := playbackWithClient(t, bili.NewClientWithTransport(reviewTransport{}))
	online, cancel := context.WithCancel(b.ctx)
	defer cancel()
	b.vod.activeSub.Set(42)
	b.vod.cancelSub = cancel
	a.loadSubtitle(b, t.TempDir()+"/missing.srt")
	awaitDispatch(t, post)()
	if online.Err() != nil || b.vod.activeSub.Peek() != 42 || b.vod.cancelImport != nil {
		t.Fatal("failed import interrupted online subtitles")
	}
}

func TestReviewCategoryOverflow(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	v := ui.NewTester(func() { a.browse(theme.Light, tabs.SectionHome) }, 780, 540)
	defer v.Close()
	v.Advance(time.Second)
	if err := v.Click("向右查看分区"); err != nil {
		t.Fatal(err)
	}
	v.Advance(time.Second)
	if a.filterScroll(tabs.SectionHome).X() <= 0 {
		t.Fatal("categories did not move")
	}
	if err := v.Click("向左查看分区"); err != nil {
		t.Fatal(err)
	}
	v.Advance(time.Second)
	if a.filterScroll(tabs.SectionHome).X() > 1 {
		t.Fatal("first category not reachable")
	}
	v.Resize(2200, 600)
	v.Advance(time.Second)
	if _, ok := v.Find("向右查看分区"); ok {
		t.Fatal("unnecessary buttons at full width")
	}
}

func TestReviewRetryCurrentSegment(t *testing.T) {
	a, b, post := playbackWithClient(t, bili.NewClientWithTransport(reviewTransport{}))
	v := b.vod
	v.dmCtx, v.dmDuration, v.dmCenter = b.ctx, 1200, 1
	v.segments = map[int]context.CancelFunc{1: func() {}}
	v.retryAfter = make(map[int]time.Time)
	previous := &result[bili.DanmakuItem]{items: []bili.DanmakuItem{{ID: 1, TimeSec: 29}}}
	b.dm.Set(previous)
	a.fetchSegments(b, 345)
	awaitDispatch(t, post)()
	if v.dmFailed.Peek() {
		t.Fatal("failed prefetch blocked current segment")
	}
	a.fetchSegments(b, 410)
	if !v.dmFailed.Peek() {
		t.Fatal("previous cache hid failed segment")
	}
	a.ctrl.Position.Set(410 * time.Second)
	a.retryDanmaku(b)
	if v.dmFailed.Peek() || v.segments[2] == nil || b.dm.Peek() != previous {
		t.Fatal("retry discarded cached items")
	}
	a.fetchSegments(b, 29)
	awaitDispatch(t, post)()
	if v.dmFailed.Peek() || b.dm.Peek() != previous {
		t.Fatal("late error after seek")
	}
}

func TestReviewDanmakuWindow(t *testing.T) {
	v := vodState{dmDuration: 720}
	if v.segmentAt(-1) != 1 || v.segmentAt(360) != 2 || v.segmentAt(720) != 2 {
		t.Fatal("segment out of bounds")
	}
	var items []bili.DanmakuItem
	for i := range 15 {
		items = append(items, bili.DanmakuItem{TimeSec: float64(i * 360)})
	}
	out, trimmed := keepSegments(items, 7)
	if !trimmed || len(out) != 5 || out[0].TimeSec != 1440 || out[4].TimeSec != 2880 {
		t.Fatal(out)
	}
	out[0].TimeSec = 0
	if items[4].TimeSec == 0 {
		t.Fatal("retained previous buffer")
	}
}

func TestReviewTimelineRetryAndCancellation(t *testing.T) {
	a, b, dispatch := playbackWithClient(t, bili.NewClientWithTransport(reviewTransport{}))
	ctx, cancel := context.WithCancel(b.ctx)
	defer cancel()
	tl := newVideoTimeline(ctx, "BV1", 5, 10)
	b.vod.timeline.Set(tl)
	b.stream.Set(&streamInfo{})
	var view *timelineView
	v := ui.NewTester(func() { view = a.bindTimeline(b.id) }, 800, 600)
	defer v.Close()
	v.Advance(time.Second)
	awaitDispatch(t, dispatch)()
	if tl.requestedHeat || tl.retryHeat.IsZero() {
		t.Fatal("heatmap permanently disabled after error")
	}
	view.requestShots()
	awaitDispatch(t, dispatch)()
	if tl.requestedShots || tl.retryShots.IsZero() {
		t.Fatal("shots permanently disabled after error")
	}
	tl.retryShots = time.Time{}
	view.requestShots()
	late := awaitDispatch(t, dispatch)
	cancel()
	late()
	if !tl.requestedShots {
		t.Fatal("cancelled callback modified previous part")
	}
}
