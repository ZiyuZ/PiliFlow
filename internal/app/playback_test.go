package app

import (
	"net/http"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
)

type resumeTransport struct{ plays atomic.Int32 }

func (tr *resumeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	switch r.URL.Path {
	case "/x/web-interface/nav":
		return batchResponse("0", `{"wbi_img":{"img_url":"https://i/7cd084941338484aae1ad9425b84077c.png","sub_url":"https://i/4932caff0ff746eab6f01bf08b70ac45.png"}}`), nil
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
			a.tabs.OpenUser(tabs.UserSnapshot{MID: 42, Name: "private user"})
			a.auth.Set(AuthSnapshot{Status: AuthSignedIn})
			a.history = []media.Video{{Identity: media.Identity{ID: "BV1"}, Progress: media.Progress{PositionSec: 4}}}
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
