package app

import (
	"context"
	"net/http"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/danmaku"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo/ui"
)

type resumeTransport struct{ plays atomic.Int32 }

func (tr *resumeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	switch r.URL.Path {
	case "/x/web-interface/nav":
		return (batchTransport{}).RoundTrip(r)
	case "/x/player/wbi/v2":
		return batchResponse("0", `{"last_play_time":18000,"last_play_cid":12}`), nil
	case "/x/player/wbi/playurl":
		tr.plays.Add(1)
		return batchResponse("0", `{"quality":80,"durl":[{"url":"https://example.bilivideo.com/video"}]}`), nil
	}
	return batchResponse("-400", "{}"), nil
}

func resumePlayback(t *testing.T, private, auto bool) (*App, *playback, *resumeTransport) {
	t.Helper()
	tr := new(resumeTransport)
	a, b, dispatch := playbackWithClient(t, bili.NewClientWithTransport(tr))
	a.bili.SetCookies(bili.AuthCookies{Buvid3: "3", Buvid4: "4", BNut: "1"})
	a.change(func(c *store.Config) {
		c.Player.BackgroundAudioOnly = true
		c.Player.Incognito = private
		c.Player.AutoResume = auto
		c.Player.ReportHistory = true
	})
	a.tabs.Activate(b.id)
	a.tabs.SetPlaying(b.id)
	b.vod.detail.Set(&bili.VideoDetail{AID: 7, CID: 12, DurationSec: 60})
	a.loadPart(b, 0, 0, 0)
	// Stream, player info and first danmaku segment.
	for range 3 {
		awaitDispatch(t, dispatch)()
	}
	if b.stream.Peek() == nil || b.stream.Peek().err != nil || tr.plays.Load() != 1 {
		t.Fatal("initial playback failed", b.stream.Peek(), tr.plays.Load())
	}
	return a, b, tr
}

func TestQueueRestartTakesPriorityOverCloudResume(t *testing.T) {
	a, b, dispatch := playbackWithClient(t, bili.NewClientWithTransport(new(resumeTransport)))
	a.bili.SetCookies(bili.AuthCookies{Buvid3: "3", Buvid4: "4", BNut: "1"})
	a.change(func(c *store.Config) { c.Player.AutoResume = true })
	a.tabs.Activate(b.id)
	a.tabs.SetPlaying(b.id)
	b.vod.detail.Set(&bili.VideoDetail{VideoItem: bili.VideoItem{BVID: "BV1", CID: 12, DurationSec: 60}})
	a.loadPart(b, 0, 0, 0)
	a.playQueued(a.video(b.id), false)
	for range 3 {
		awaitDispatch(t, dispatch)()
	}
	if st := b.stream.Peek(); st == nil || st.err != nil || a.ctrl.Position.Peek() != 0 || b.vod.resumePromptSec.Peek() != 0 {
		t.Fatal("late cloud progress replaced queue restart", st, a.ctrl.Position.Peek())
	}
}

func TestActivatePreservesBackgroundVOD(t *testing.T) {
	a, b, tr := resumePlayback(t, false, true)
	if a.ctrl.Position.Peek() != 18*time.Second {
		t.Fatal("cloud resume fixture", a.ctrl.Position.Peek())
	}
	a.jump(tabs.SectionHome)
	if !a.ctrl.AudioOnly.Peek() || a.audioMode.Peek() || a.ctrl.Status.Peek() != player.Playing {
		t.Fatal("background audio not enabled")
	}
	a.activate(b.id)
	if a.live.Peek() != b || b.ctx.Err() != nil || a.ctrl.AudioOnly.Peek() || a.ctrl.Position.Peek() != 18*time.Second || tr.plays.Load() != 1 {
		t.Fatal("reactivation restarted playback")
	}
}

func TestIncognitoPlaybackAndSession(t *testing.T) {
	for _, auto := range []bool{false, true} {
		t.Run(map[bool]string{true: "automatic", false: "prompt"}[auto], func(t *testing.T) {
			a, b, _ := resumePlayback(t, true, auto)
			if b.vod.resumePromptSec.Peek() != 0 || a.ctrl.Position.Peek() != 0 {
				t.Fatal("cloud resume in private mode")
			}
			path := filepath.Join(t.TempDir(), "session.json")
			flush := a.AttachSessionPersistence(path, "home")
			a.searchHistory.Set([]string{"private query"})
			a.tabs.OpenUser(tabs.UserSnapshot{MID: 42, Name: "private user"}, false)
			a.auth.Set(AuthSnapshot{Status: AuthSignedIn})
			a.history = []tabs.VideoSnapshot{{ID: "BV1", PositionSec: 4}}
			a.seek(23 * time.Second)
			a.remember()
			a.heartbeat(b, true)
			if a.lastHeartbeat != nil || len(a.history) != 1 || a.history[0].PositionSec != 4 {
				t.Fatal("private history updated")
			}
			flush()
			snap, err := store.LoadSession(path)
			if err != nil || len(snap.Tabs) != 0 || len(snap.SearchHistory) != 0 || len(snap.RecentVideos) != 0 || snap.ActiveID != string(tabs.BrowseTabID) {
				t.Fatal(err, snap)
			}
		})
	}
}

func TestGroupCloseClearsPip(t *testing.T) {
	for _, others := range []bool{true, false} {
		a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
		defer a.ctrl.Close()
		a.open(catalog[0].snapshot(), true)
		keep := a.tabs.PlayingID.Peek()
		a.open(catalog[1].snapshot(), true)
		removed := a.tabs.PlayingID.Peek()
		a.pipOpen.Set(true)
		if others {
			a.closeOtherTabs(keep)
		} else {
			a.closeRightTabs(keep)
		}
		if _, ok := a.tabs.TabByID(removed); ok || a.pipOpen.Peek() {
			t.Fatal("playing tab or PiP still open", others)
		}
	}
}

func TestManualSeekCancelsChapterLoop(t *testing.T) {
	a, b, _ := batchPlayback(t)
	for _, seek := range []func(){func() { a.seek(time.Second) }, func() { a.seekStep(1) }, func() { a.jumpDrop(b, danmaku.AirdropPoint{TargetSec: 30}) }} {
		a.chapterLoop.Set(0)
		seek()
		if a.chapterLoop.Peek() != -1 {
			t.Fatal("loop remained active")
		}
	}
}

func TestLiveBatchSkipsAirdrops(t *testing.T) {
	a, _, dispatch := batchPlayback(t)
	ctx, cancel := context.WithCancel(a.session)
	defer cancel()
	b := playbackBase(ctx, cancel, "room")
	b.live = &liveState{chat: ui.NewSignalFunc([]bili.LiveMessage(nil), nil), startedAt: time.Now(), online: ui.NewSignal(int64(0))}
	a.live.Set(b)
	view := ui.NewTester(func() { a.watchAirdrops(b.id) }, 200, 100)
	defer view.Close()
	a.dispatchLiveBatch(ctx, b, []bili.LiveMessage{{Kind: "danmaku", Text: "空降 00:30"}, {Kind: "danmaku", Text: "空降 00:30"}, {Kind: "popularity", Popularity: 42}})
	if len(dispatch) != 1 {
		t.Fatal("expected one UI dispatch per frame")
	}
	awaitDispatch(t, dispatch)()
	view.Advance(time.Second)
	if b.isVOD() || len(a.timelineDrops()) != 0 || len(b.live.chat.Peek()) != 2 || b.live.online.Peek() != 42 {
		t.Fatal("unexpected live delivery or airdrop state")
	}
}

func TestIndependentRecoverySingleFlight(t *testing.T) {
	a, b, _ := batchPlayback(t)
	if err := a.ctrl.Load(player.MediaSource{PathOrURL: "v", AudioURL: "a", Duration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	b.refreshed = true // Exercise backup and downgrade after same-quality refresh.
	b.videoURLs = []string{"v", "v2"}
	b.audioURLs = []string{"a", "a2"}
	b.qn = 80
	b.qualities = []bili.QualityOption{{QN: 64}}
	b.stream.Set(&streamInfo{})
	calls := 0
	load := func(*playback, int, float64, int) { calls++ }
	fail := func() { a.ctrl.Status.Set(player.Error); a.recoverStream(b, load); a.recoverStream(b, load) }
	fail()
	if s := a.ctrl.Source.Peek(); s.PathOrURL != "v2" || s.AudioURL != "a" || b.audioIdx != 0 {
		t.Fatal(s)
	}
	fail()
	if s := a.ctrl.Source.Peek(); s.PathOrURL != "v2" || s.AudioURL != "a2" || calls != 0 {
		t.Fatal(s)
	}
	fail()
	if calls != 1 || !b.recovering || b.stepDowns != 1 {
		t.Fatal("duplicate quality fallback", calls)
	}
}

func TestSettingsReflectExternalIncognito(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.settingsPage.Set(6)
	a.scroll[tabs.SectionSettings] = ui.NewScrollState()
	view := ui.NewTester(func() { a.settings(theme.Resolve(false)) }, 1250, 1600)
	defer view.Close()
	view.Advance(time.Second)
	a.change(func(c *store.Config) { c.Player.Incognito = true })
	view.Advance(time.Second)
	if err := view.Click("无痕模式"); err != nil {
		t.Fatal(err)
	}
	if a.cfg.Peek().Player.Incognito {
		t.Fatal("switch missed external change")
	}
}

func TestExpiredCredentialsAndBusyCancellation(t *testing.T) {
	a, b, dispatch := batchPlayback(t)
	a.auth.Set(AuthSnapshot{Status: AuthSignedIn})
	a.bili.SetCookies(bili.AuthCookies{SESSDATA: "old", BiliJCT: "csrf", DedeUserID: "42", Buvid3: "device"})
	if !a.libraryWrite(func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }, func(bool) { t.Fatal("cancelled write applied") }) {
		t.Fatal("write rejected")
	}
	a.stopSession()
	awaitDispatch(t, dispatch)()
	if a.libraryBusy.Peek() {
		t.Fatal("cancelled write left library busy")
	}
	if !a.expireAuth(&bili.APIError{Code: -101}) {
		t.Fatal("expiry ignored")
	}
	if c := a.bili.Cookies(); c.SESSDATA != "" || c.DedeUserID != "" || c.BiliJCT != "" || c.Buvid3 != "device" {
		t.Fatal("expired credentials retained or device lost")
	}
	if !b.commentsBusy() {
		t.Fatal("missing comment list should disable actions")
	}
}

func TestLocalDrawerMetadata(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	video := tabs.VideoSnapshot{ID: "local", Title: "Local sample", LocalPath: "D:/sample.mp4", DurationSec: 120}
	a.open(video, true)
	id := a.tabs.PlayingID.Peek()
	view := ui.NewTester(func() {
		ui.Column().Children(func() { a.drawerBody(id, tabs.DrawerTabOverview, theme.Resolve(false)) })
	}, 600, 700)
	defer view.Close()
	view.Advance(time.Second)
	for _, label := range []string{video.Title, video.LocalPath, "本地视频"} {
		if _, ok := view.Find(label); !ok {
			t.Fatal("missing local metadata", label, view.Texts())
		}
	}
	for _, label := range []string{"赞 3.2万", "投币 8156", "收藏 1.1万"} {
		if _, ok := view.Find(label); ok {
			t.Fatal("prototype data", label)
		}
	}
	if _, ok := a.relatedNext(id, 0); ok {
		t.Fatal("local media offered sample recommendations")
	}
}

func TestTabLoopAndBoundedControllers(t *testing.T) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	first := a.tabs.OpenVideo(catalog[0].snapshot(), false)
	second := a.tabs.OpenVideo(catalog[1].snapshot(), false)
	for _, mode := range []string{"list", "shuffle"} {
		a.change(func(c *store.Config) { c.Player.LoopMode = mode })
		if got := a.nextAt(second, 0); got.video.ID != a.video(first).ID {
			t.Fatal(mode, got)
		}
	}
	for i := range 510 {
		v := tabs.VideoSnapshot{ID: time.Duration(i).String()}
		a.recordVideo(v)
		a.dismissVideo(v)
		a.bumpFollowVersion(int64(i))
		a.cacheArtwork(v.ID, []byte{1})
	}
	if len(a.history) != 100 || len(a.dismissedBVIDs) != 500 || len(a.followVersion) != 500 || len(a.artwork) != 16 {
		t.Fatal("controller limit not enforced")
	}
}
