package bili

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestDASHAudioSelection(t *testing.T) {
	var d playData
	if err := json.Unmarshal([]byte(`{"dash":{"video":[{"id":80,"baseUrl":"https://v"}],"audio":[{"baseUrl":"https://a1","bandwidth":1},{"baseUrl":"https://a2","bandwidth":2}],"dolby":{"audio":[{"base_url":"//dolby","backup_url":["//backup"]}]},"flac":{"audio":{"baseUrl":"https://lossless"}}}}`), &d); err != nil {
		t.Fatal(err)
	}
	s, err := d.stream(80, "auto")
	if err != nil || s.AudioURL != "https://a2" || len(s.AudioTracks) != 3 {
		t.Fatal(s, err)
	}
	if s.SelectAudio("dolby") != "dolby" || len(s.AudioURLs) != 2 || s.AudioURLs[1] != "https://backup" {
		t.Fatal(s)
	}
	if s.SelectAudio("flac") != "flac" || s.AudioURL != "https://lossless" {
		t.Fatal(s)
	}
	s.AudioTracks = s.AudioTracks[:1]
	if s.SelectAudio("flac") != "standard" || s.AudioURL != "https://a2" {
		t.Fatal(s)
	}
}

func TestVideoTimelineResponses(t *testing.T) {
	c := NewClientWithTransport(roundTrip(func(r *http.Request) *http.Response {
		switch r.URL.Path {
		case "/x/player/videoshot":
			if r.URL.Query().Get("index") != "1" {
				t.Fatal(r.URL)
			}
			return response(`{"code":0,"data":{"img_x_len":2,"img_y_len":2,"img_x_size":160,"img_y_size":90,"image":["//i0.hdslb.com/1","//i0.hdslb.com/2","file:///invalid"],"index":[0,0,2,5,7,10,13,16,19,21]}}`)
		case "/pbp/data":
			if r.Header.Get("Cookie") != "" {
				t.Fatal("cookie sent to heatmap host")
			}
			return response(`{"modules":[{"name":"other"},{"name":"pbp","params":{"data":{"step_sec":3,"events":{"default":[0,2,8]}}}}]}`)
		case "/x/dm/filter/user":
			return response(`{"code":0,"data":{"rule":[{"type":0,"filter":"foo"},{"type":1,"filter":"foo.*"},{"type":2,"filter":"abc"},{"type":8,"filter":"ignore"}]}}`)
		case "/pgc/player/web/v2/playurl":
			return response(`{"code":0,"result":{"is_preview":true,"video_info":{"quality":64,"durl":[{"url":"https://v"}]}}}`)
		}
		t.Fatal(r.URL)
		return nil
	}))
	c.SetCookies(AuthCookies{SESSDATA: "test"})
	shots, err := c.FetchVideoShots(t.Context(), "BV1", 5)
	if err != nil || shots == nil || shots.At(6.99) != (VideoShot{"https://i0.hdslb.com/1", 0, 1}) || shots.At(10) != (VideoShot{"https://i0.hdslb.com/2", 0, 0}) || shots.At(25).URL != "" {
		t.Fatal(shots, err)
	}
	h, err := c.FetchHeatmap(t.Context(), "BV1", 1, 5)
	if err != nil || h == nil || h.Step != 3 || h.Values[1] != .25 || h.Values[2] != 1 {
		t.Fatal(h, err)
	}
	rules, err := c.DanmakuRules(t.Context())
	if err != nil || len(rules.Keywords) != 1 || rules.Regex[0] != "foo.*" || rules.Users[0] != "abc" {
		t.Fatal(rules, err)
	}
	stream, err := c.FetchPGCStream(t.Context(), 1, 5, "BV1", 64, "auto")
	if err != nil || !stream.Preview {
		t.Fatal(stream, err)
	}
}

func TestEmptyHeatmapIsNotAnError(t *testing.T) {
	c := NewClientWithTransport(roundTrip(func(r *http.Request) *http.Response {
		return response(`{"step_sec":3,"events":{"default":[]}}`)
	}))
	if heat, err := c.FetchHeatmap(t.Context(), "BV1", 1, 5); err != nil || heat != nil {
		t.Fatal(heat, err)
	}
}

func TestSubscribedFolderAndHistoryPaging(t *testing.T) {
	c := NewClientWithTransport(roundTrip(func(r *http.Request) *http.Response {
		q := r.URL.Query()
		if q.Get("pn") != "2" {
			t.Fatal(q)
		}
		switch r.URL.Path {
		case "/x/web-interface/history/search":
			if q.Get("keyword") != "风景" || q.Get("business") != "archive" {
				t.Fatal(q)
			}
			return response(`{"code":0,"data":{"has_more":false,"list":[{"title":"风景","author_name":"作者","progress":12,"view_at":42,"history":{"oid":15,"cid":4,"bvid":"BV15"}}]}}`)
		case "/x/v3/fav/folder/collected/list":
			if q.Get("up_mid") != "88" {
				t.Fatal(q)
			}
			return response(`{"code":0,"data":{"list":[{"type":11,"id":7},{"type":21,"id":8}],"has_more":true}}`)
		case "/x/v3/fav/resource/list":
			if q.Get("media_id") != "7" {
				t.Fatal(q)
			}
		case "/x/space/fav/season/list":
			if q.Get("season_id") != "8" {
				t.Fatal(q)
			}
		default:
			t.Fatal(r.URL)
		}
		return response(`{"code":0,"data":{"info":{"media_count":42,"upper":{"name":"作者"}},"medias":[{"id":2,"bvid":"BV2"}]}}`)
	}))
	items, more, err := c.SearchHistory(t.Context(), " 风景 ", 2)
	if err != nil || more || len(items) != 1 || items[0].ProgressSec != 12 || items[0].AID != 15 {
		t.Fatal(items, more, err)
	}
	folders, more, err := c.Subscriptions(t.Context(), 88, 2)
	if err != nil || !more || len(folders) != 2 {
		t.Fatal(folders, more, err)
	}
	for _, folder := range folders {
		items, more, err := c.SubscriptionVideos(t.Context(), folder, 2)
		if err != nil || !more || len(items) != 1 || items[0].Author != "作者" {
			t.Fatal(items, more, err)
		}
	}
}
