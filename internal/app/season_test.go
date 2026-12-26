package app

import (
	"net/http"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo/ui"
)

func TestSeasonSelectionAndPersistence(t *testing.T) {
	a, b, _ := batchPlayback(t)
	s := bili.Season{ID: 9, Title: "剧集", Episodes: []bili.Episode{
		{ID: 1, AID: 11, CID: 21, Title: "第一集", Duration: 60000},
		{ID: 2, AID: 12, CID: 22, Title: "预告"},
		{ID: 3, AID: 13, CID: 23, Title: "第三集", Badge: "大会员"},
	}, Sections: []bili.EpisodeSection{{Title: "番外", Episodes: []bili.Episode{{ID: 4, AID: 14, CID: 24, Title: "花絮"}}}}}
	s.Status.Progress.EpisodeID = 3
	if d, e := prepareSeason(s, seasonSnapshot(9, 0, ""), true); e != nil || d.current.ID != "ep3" {
		t.Fatal(d, e)
	}
	if d, e := prepareSeason(s, seasonSnapshot(9, 4, ""), true); e != nil || d.current.ID != "ep4" {
		t.Fatal(d, e)
	}
	if _, e := prepareSeason(s, seasonSnapshot(9, 5, ""), true); e == nil {
		t.Fatal("unknown episode was silently replaced")
	}
	d, e := prepareSeason(s, seasonSnapshot(9, 0, ""), false)
	if e != nil || d.current.ID != "ep1" || d.current.DurationSec != 60 || len(d.queue) != 2 {
		t.Fatal(d, e)
	}
	v := d.current
	v.PositionSec = 25
	a.tabs.UpdateVideo(b.id, func(t *tabs.VideoSnapshot) { *t = v })
	a.tabs.SetPlaying(b.id)
	b.vod.season = &seasonPlayback{seasonData: d, following: ui.NewSignal(false)}
	if n := a.nextAt(b.id, 0); n.video.ID != "ep3" {
		t.Fatal(n)
	}
	a.setQueue("其他队列", []tabs.VideoSnapshot{{ID: "BV2"}})
	if q := a.queueVideos(); len(q) != 2 || q[1].ID != "ep3" || a.queue.Peek()[0].ID != "BV2" {
		t.Fatal("season must not overwrite the custom queue", q)
	}
	if id := a.tabs.OpenVideo(seasonSnapshot(0, 1, ""), false); id != b.id {
		t.Fatal("duplicate episode")
	}
	if id := a.tabs.OpenVideo(tabs.VideoSnapshot{ID: v.BVID, BVID: v.BVID, CID: v.CID}, false); id == b.id {
		t.Fatal("UGC collision")
	}
	last := a.tabs.OpenVideo(d.queue[1], true)
	if id := a.tabs.OpenVideo(seasonSnapshot(9, 0, ""), false); id != last {
		t.Fatal("season link did not select the most recent episode")
	}
	m := tabs.NewManager()
	m.RestoreSession(a.tabs.ExportSession())
	tab, ok := m.TabByID(b.id)
	if !ok || !tab.Video.IsPGC || tab.Video.EpisodeID != 1 || tab.Video.SeasonID != 9 || tab.Video.PositionSec != 25 {
		t.Fatal(tab)
	}
	a.recordVideo(v)
	var snap store.SessionSnapshot
	a.captureRecent(&snap)
	a.history = nil
	a.restoreRecent(snap)
	if len(a.history) != 1 || a.history[0].ID != "ep1" || !a.history[0].IsPGC || a.history[0].BVID != v.BVID {
		t.Fatal(a.history)
	}
	view := ui.NewTester(func() { ui.Column().Children(func() { a.liveDrawer(b, tabs.DrawerTabEpisodes, theme.Light) }) }, 500, 800)
	defer view.Close()
	view.Advance(time.Second)
	for _, name := range []string{"正片", "番外", "大会员"} {
		if _, ok := view.Find(name); !ok {
			t.Fatal(name)
		}
	}
}

type seasonTransport struct{}

func (seasonTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	switch r.URL.Path {
	case "/pgc/season/index/result":
		q := r.URL.Query()
		switch q.Get("season_type") + "/" + q.Get("page") {
		case "1/1":
			return batchResponse("0", `{"has_next":1,"list":[{"season_type":1,"season_id":81,"title":"番剧甲","index_show":"全12话","order":"30万追番","score":"9.7"},{"season_type":4,"season_id":91,"title":"国创甲"}]}`), nil
		case "1/2":
			return batchResponse("0", `{"has_next":0,"list":[{"season_type":1,"season_id":82,"title":"番剧乙"}]}`), nil
		case "4/1":
			return batchResponse("0", `{"has_next":0,"list":[{"season_type":4,"season_id":91,"title":"国创甲"}]}`), nil
		}
		return batchResponse("-400", "{}"), nil
	case "/x/space/bangumi/follow/list":
		if r.URL.Query().Get("type") == "1" {
			return batchResponse("0", `{"list":[{"season_id":9,"title":"测试追番","progress":"第 3 话"}],"total":1}`), nil
		}
		return batchResponse("0", `{"list":[{"season_id":12,"title":"测试追剧"}],"total":1}`), nil
	case "/pgc/view/web/season":
		return batchResponse("0", `{"season_id":9,"episodes":[{"id":3,"aid":13,"cid":23,"title":"第三集","duration":45000}]}`), nil
	case "/pgc/view/web/season/user/status":
		return batchResponse("0", `{"follow":1,"progress":{"last_ep_id":3,"last_time":15}}`), nil
	case "/pgc/player/web/v2/playurl":
		return batchResponse("0", `{"video_info":{"quality":80,"durl":[{"url":"https://test","backup_url":["https://standby"]}]}}`), nil
	default:
		return batchResponse("-400", "{}"), nil
	}
}

func TestHomeSeasonCategories(t *testing.T) {
	a, _, post := playbackWithClient(t, bili.NewClientWithTransport(seasonTransport{}))
	f := a.feeds[tabs.SectionHome]
	f.state.Set(&feedData{items: []bili.VideoItem{{BVID: "BV1", Title: "普通投稿"}}})
	view := ui.NewTester(func() { a.browse(theme.Light, tabs.SectionHome) }, 1440, 670)
	defer view.Close()
	step := func() { view.Advance(200 * time.Millisecond) }
	step()
	for _, tc := range []struct {
		button, title, id string
		more              bool
	}{{"番剧", "番剧甲", "ss81", true}, {"换一换", "番剧乙", "ss82", false}, {"国创", "国创甲", "ss91", false}} {
		if err := view.Click(tc.button); err != nil {
			t.Fatal(err)
		}
		step()
		// A one-item page can also have a pending automatic fill request.
		for f.state.Peek().loading {
			awaitDispatch(t, post)()
		}
		step()
		d := f.state.Peek()
		if _, ok := view.Find(tc.title); !ok || len(d.seasons) != 1 || len(d.items) != 0 || d.more != tc.more {
			t.Fatal(tc, view.Texts(), d.errText)
		}
		videos := a.searchRecommendations()
		if tc.id == "ss81" {
			if _, ok := view.Find("B站 9.7"); !ok {
				t.Fatal(view.Texts())
			}
		}
		if len(videos) != 1 || !videos[0].IsPGC || videos[0].ID != tc.id || videos[0].EpisodeID != 0 {
			t.Fatal(videos)
		}
	}
	if err := view.Click("国创甲"); err != nil {
		t.Fatal(err)
	}
	for _, tab := range a.tabs.Tabs.Peek() {
		if v := a.video(tab.ID); v.IsPGC && v.SeasonID == 91 {
			return
		}
	}
	t.Fatal("season card did not open the selected season")
}

func TestSeasonPlaybackAndStaleSession(t *testing.T) {
	a, b, post := playbackWithClient(t, bili.NewClientWithTransport(seasonTransport{}))
	v := seasonSnapshot(9, 0, "")
	a.tabs.UpdateVideo(b.id, func(t *tabs.VideoSnapshot) { *t = v })
	a.tabs.SetPlaying(b.id)
	a.startPlayback(b.id, v)
	stale := awaitDispatch(t, post)
	a.startPlayback(b.id, v)
	stale()
	if a.video(b.id).EpisodeID != 0 {
		t.Fatal("applied a cancelled episode")
	}
	live := a.live.Peek()
	for live.stream.Peek() == nil {
		awaitDispatch(t, post)()
	}
	if live.stream.Peek().err != nil || live.vod.oid != 13 || live.vod.dmCID != 23 || a.video(b.id).ID != "ep3" || len(live.videoURLs) != 2 {
		t.Fatal(a.video(b.id), live.stream.Peek())
	}
}

func TestEpisodeLinkLoadsFollowStateInIncognito(t *testing.T) {
	a, b, post := playbackWithClient(t, bili.NewClientWithTransport(seasonTransport{}))
	a.auth.Set(AuthSnapshot{Status: AuthSignedIn, Account: accountInfo{UID: "42"}})
	a.change(func(c *store.Config) { c.Player.Incognito = true })
	v := seasonSnapshot(0, 3, "")
	a.tabs.UpdateVideo(b.id, func(t *tabs.VideoSnapshot) { *t = v })
	a.tabs.SetPlaying(b.id)
	a.startPlayback(b.id, v)
	awaitDispatch(t, post)()
	state := a.live.Peek().vod.season
	if state == nil || !state.following.Peek() {
		t.Fatal("episode link lost account follow state")
	}
}

func TestSeasonLibrarySwitch(t *testing.T) {
	a, _, post := playbackWithClient(t, bili.NewClientWithTransport(seasonTransport{}))
	a.auth.Set(AuthSnapshot{Status: AuthSignedIn, Account: accountInfo{UID: "42"}})
	a.libraryKind.Set(1)
	view := ui.NewTester(func() { a.browse(theme.Light, tabs.SectionFavorites) }, 1080, 680)
	defer view.Close()
	step := func() { view.Advance(100 * time.Millisecond) }
	step()
	awaitDispatch(t, post)()
	step()
	if _, ok := view.Find("测试追番"); !ok {
		t.Fatal(view.Texts())
	}
	if err := view.Click("追剧"); err != nil {
		t.Fatal(err)
	}
	step()
	awaitDispatch(t, post)()
	step()
	if _, ok := view.Find("测试追剧"); !ok {
		t.Fatal(view.Texts())
	}
	if _, ok := view.Find("测试追番"); ok {
		t.Fatal("stale category")
	}
}
