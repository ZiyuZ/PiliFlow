package app

import (
	"net/http"
	"testing"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
)

type seasonTransport struct{}

func (seasonTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	switch r.URL.Path {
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
