package bili

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

const batch2NavBody = `{"code":0,"data":{"wbi_img":{"img_url":"https://i/7cd084941338484aae1ad9425b84077c.png","sub_url":"https://i/4932caff0ff746eab6f01bf08b70ac45.png"}}}`

func TestFetchCommentsEnrichment(t *testing.T) {
	c := NewClient()
	c.http.Transport = roundTrip(func(r *http.Request) *http.Response {
		switch r.URL.Path {
		case "/x/frontend/finger/spi":
			t.Error("guest comments called EnsureBuvid")
			return response(`{"code":0,"data":{"b_3":"x","b_4":"y"}}`)
		case navPath:
			return response(batch2NavBody)
		case "/x/v2/reply/wbi/main":
			if r.Header.Get("Cookie") != "" {
				t.Errorf("guest comments sent cookies: %q", r.Header.Get("Cookie"))
			}
			return response(`{"code":0,"data":{"cursor":{"all_count":2,"is_end":true},
			"top":{"upper":{"rpid":100,"ctime":10,"like":7,"action":1,"up_action":{"like":true},"rcount":2,
			 "member":{"mid":"42","uname":"UP","avatar":"//face/up"},"content":{"message":"置顶"}}},
			"top_replies":[{"rpid":100,"content":{"message":"dup"}},{"rpid":101,"ctime":11,"member":{"mid":43,"uname":"其他"},"content":{"message":"置顶二"}}],
			"replies":[
			 {"rpid":100,"ctime":10,"content":{"message":"置顶"}},
			 {"rpid":200,"ctime":20,"like":3,"action":0,"up_action":{"like":false},"rcount":5,
			  "member":{"mid":"44","uname":"甲","avatar":"//face/a"},
			  "content":{"message":"普通","pictures":[{"img_src":"//img/a.png"},{"img_src":"https://img/b.png"}],
			  "emote":{"[doge]":{"url":"//emote/doge.png"},"[ok]":{"url":""}}}}
			]}}`)
		default:
			t.Error(r.URL)
			return nil
		}
	})
	rows, total, next, err := c.FetchComments(t.Context(), 123, false, 0)
	if err != nil || total != 2 || next != 0 {
		t.Fatal(rows, total, next, err)
	}
	if len(rows) != 3 {
		for _, r := range rows {
			t.Logf("row: %+v", r)
		}
		t.Fatalf("got %d rows", len(rows))
	}
	pinned, second, normal := rows[0], rows[1], rows[2]
	if pinned.RPID != 100 || !pinned.Pinned || pinned.Author != "UP" || pinned.AuthorMID != 42 ||
		pinned.AuthorFace != "https://face/up" || !pinned.Liked || !pinned.UpLiked || pinned.ReplyCount != 2 || pinned.Likes != 7 {
		t.Fatalf("pinned: %+v", pinned)
	}
	if second.RPID != 101 || !second.Pinned || second.AuthorMID != 43 {
		t.Fatalf("second pinned: %+v", second)
	}
	if normal.RPID != 200 || normal.Pinned || normal.AuthorMID != 44 || normal.Liked || normal.UpLiked ||
		normal.ReplyCount != 5 || normal.Content != "普通" {
		t.Fatalf("normal: %+v", normal)
	}
	if !reflect.DeepEqual(normal.Pictures, []string{"https://img/a.png", "https://img/b.png"}) {
		t.Fatalf("pictures: %v", normal.Pictures)
	}
	if !reflect.DeepEqual(normal.Emotes, map[string]string{"[doge]": "https://emote/doge.png"}) {
		t.Fatalf("emotes: %v", normal.Emotes)
	}
	if rows[0].Content != "置顶" {
		t.Fatalf("duplicate pinned overwritten: %+v", rows[0])
	}
}

func TestCommentReplies(t *testing.T) {
	c := NewClient()
	calls := 0
	c.http.Transport = roundTrip(func(r *http.Request) *http.Response {
		if r.URL.Path != "/x/v2/reply/reply" {
			t.Errorf("unexpected path %s", r.URL.Path)
			return nil
		}
		calls++
		if r.Method != http.MethodGet {
			t.Errorf("method = %s", r.Method)
		}
		if r.Header.Get("Cookie") != "" {
			t.Errorf("guest reply listing sent cookies: %q", r.Header.Get("Cookie"))
		}
		q := r.URL.Query()
		if q.Get("type") != "1" || q.Get("oid") != "7" || q.Get("root") != "9" || q.Get("ps") != "20" {
			t.Fatal(q)
		}
		if calls == 1 {
			if q.Get("pn") != "1" {
				t.Fatal("page should clamp to 1:", q.Get("pn"))
			}
			return response(`{"code":0,"data":{"replies":[
			 {"rpid":1,"ctime":5,"member":{"mid":"12","uname":"u"},"content":{"message":"a"}}],
			 "page":{"num":1,"size":20,"count":25}}}`)
		}
		if q.Get("pn") != "2" {
			t.Fatal(q)
		}
		return response(`{"code":0,"data":{"replies":[],"page":{"num":2,"size":20,"count":25}}}`)
	})
	items, count, more, err := c.FetchCommentReplies(t.Context(), 7, 9, 0)
	if err != nil || count != 25 || !more || len(items) != 1 || items[0].RPID != 1 || items[0].AuthorMID != 12 || items[0].Content != "a" {
		t.Fatal(items, count, more, err)
	}
	items, count, more, err = c.FetchCommentReplies(t.Context(), 7, 9, 2)
	if err != nil || count != 25 || more || len(items) != 0 {
		t.Fatal(items, count, more, err)
	}
}

func TestCommentLikeDelete(t *testing.T) {
	var called atomic.Int32
	var c *Client
	c = NewClient()
	c.SetCookies(AuthCookies{SESSDATA: "private", BiliJCT: "token"})
	c.http.Transport = roundTrip(func(r *http.Request) *http.Response {
		called.Add(1)
		if r.Method != http.MethodPost || r.ParseForm() != nil {
			t.Errorf("bad request %s %s", r.Method, r.URL)
		}
		wantPath, wantAction := "/x/v2/reply/action", "1"
		switch called.Load() {
		case 2:
			wantAction = "0"
		case 3:
			wantPath = "/x/v2/reply/del"
		}
		if r.URL.Path != wantPath {
			t.Errorf("path = %s want %s", r.URL.Path, wantPath)
		}
		want := url.Values{"type": {"1"}, "oid": {"7"}, "rpid": {"9"}, "csrf": {"token"}}
		if wantPath == "/x/v2/reply/action" {
			want.Set("action", wantAction)
		}
		if !reflect.DeepEqual(r.PostForm, want) {
			t.Errorf("form = %v want %v", r.PostForm, want)
		}
		return response(`{"code":0,"data":null}`)
	})
	ctx := t.Context()
	auth := c.Cookies()
	c.Logout()
	if err := c.LikeComment(ctx, 7, 9, true); err == nil || err.Error() != "bili: missing CSRF cookie" {
		t.Fatal(err)
	}
	if err := c.DeleteComment(ctx, 7, 9); err == nil || err.Error() != "bili: missing CSRF cookie" {
		t.Fatal(err)
	}
	if called.Load() != 0 {
		t.Fatal("guest request sent")
	}
	c.SetCookies(auth)
	if err := c.LikeComment(ctx, 7, 9, true); err != nil {
		t.Fatal(err)
	}
	if err := c.LikeComment(ctx, 7, 9, false); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteComment(ctx, 7, 9); err != nil {
		t.Fatal(err)
	}
	if called.Load() != 3 {
		t.Fatal(called.Load())
	}
}

func TestVideoDetailUGCSeason(t *testing.T) {
	viewBody := `{"code":0,"data":{
	 "bvid":"BV17x411w7KC","aid":1,"cid":9,"title":"T",
	 "pages":[{"cid":9,"page":1,"part":"P1","duration":5}],
	 "ugc_season":{"id":77,"title":"合集","intro":"简介","cover":"//season/cover",
	  "sections":[{"id":88,"title":"正片","episodes":[
	   {"id":1,"aid":10,"cid":11,"bvid":"BV1","title":"第一","arc":{"pic":"//cover/1","duration":120},"page":{"cid":12,"duration":130}},
	   {"id":2,"aid":20,"bvid":"BV2","title":"第二","arc":{"pic":"//cover/2","duration":60},"page":{"cid":21,"duration":70}}
	  ]}]}}}`
	c := NewClient()
	c.http.Transport = roundTrip(func(r *http.Request) *http.Response {
		switch r.URL.Path {
		case "/x/web-interface/view":
			return response(viewBody)
		case "/x/tag/archive/tags":
			return response(`{"code":0,"data":[]}`)
		default:
			t.Error(r.URL)
			return nil
		}
	})
	v, err := c.FetchVideoDetail(t.Context(), "BV17x411w7KC")
	if err != nil {
		t.Fatal(err)
	}
	want := &UGCSeason{
		ID: 77, Title: "合集", Intro: "简介", Cover: "https://season/cover",
		Sections: []UGCSeasonSection{{
			ID: 88, Title: "正片",
			Episodes: []UGCSeasonEpisode{
				{ID: 1, AID: 10, CID: 11, BVID: "BV1", Title: "第一", CoverURL: "https://cover/1", DurationSec: 120},
				{ID: 2, AID: 20, CID: 21, BVID: "BV2", Title: "第二", CoverURL: "https://cover/2", DurationSec: 60},
			},
		}},
	}
	if !reflect.DeepEqual(v.Season, want) {
		t.Fatalf("season = %+v want %+v", v.Season, want)
	}

	noSeasonBody := `{"code":0,"data":{"bvid":"BV17x411w7KC","aid":1,"cid":9,"title":"T","pages":[]}}`
	c2 := NewClient()
	c2.http.Transport = roundTrip(func(r *http.Request) *http.Response {
		switch r.URL.Path {
		case "/x/web-interface/view":
			return response(noSeasonBody)
		case "/x/tag/archive/tags":
			return response(`{"code":0,"data":[]}`)
		default:
			t.Error(r.URL)
			return nil
		}
	})
	v, err = c2.FetchVideoDetail(t.Context(), "BV17x411w7KC")
	if err != nil || v.Season != nil {
		t.Fatal(v.Season, err)
	}
}

func TestPlayStreamBackupURLs(t *testing.T) {
	c := NewClient()
	c.SetCookies(AuthCookies{Buvid3: "3", Buvid4: "4"})
	c.mixin, c.expires = "test", time.Now().Add(time.Hour)
	c.http.Transport = roundTrip(func(r *http.Request) *http.Response {
		if r.URL.Path != "/x/player/wbi/playurl" {
			t.Error(r.URL)
			return nil
		}
		return response(`{"code":0,"data":{"dash":{
		 "video":[
		  {"id":80,"codecid":7,"codecs":"avc1","width":1920,"height":1080,
		   "base_url":"https://v/primary","backup_url":["//v/backup","https://v/backup","https://v/primary",""]},
		  {"id":64,"base_url":"https://v/low"}],
		 "audio":[
		  {"id":30280,"bandwidth":10,"base_url":"https://a/primary","backup_url":["https://a/backup","https://a/backup","//a/backup2"]}]
		}}}`)
	})
	s, err := c.FetchPlayStreamWithPrefs(t.Context(), "BV", 9, 80, "auto")
	if err != nil {
		t.Fatal(err)
	}
	if s.VideoURL != "https://v/primary" || !reflect.DeepEqual(s.VideoURLs, []string{"https://v/primary", "https://v/backup"}) {
		t.Fatalf("video urls: %q %v", s.VideoURL, s.VideoURLs)
	}
	if s.AudioURL != "https://a/primary" || !reflect.DeepEqual(s.AudioURLs, []string{"https://a/primary", "https://a/backup", "https://a/backup2"}) {
		t.Fatalf("audio urls: %q %v", s.AudioURL, s.AudioURLs)
	}

	var d playData
	if err := json.Unmarshal([]byte(`{"quality":32,"durl":[{"url":"//mp4/primary","backup_url":["https://mp4/backup","//mp4/backup","//mp4/primary"]}]}`), &d); err != nil {
		t.Fatal(err)
	}
	durl, err := d.stream(32, "auto")
	if err != nil || durl.VideoURL != "https://mp4/primary" ||
		!reflect.DeepEqual(durl.VideoURLs, []string{"https://mp4/primary", "https://mp4/backup"}) {
		t.Fatalf("durl: %+v %v", durl, err)
	}
}

func TestPlayerInfoChapters(t *testing.T) {
	c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/x/player/wbi/v2" {
			t.Error(r.URL)
		}
		fmt.Fprint(w, `{"code":0,"data":{"last_play_time":1,"last_play_cid":2,"subtitle":{"subtitles":[]},
		 "view_points":[
		  {"type":1,"from":20,"to":30,"content":"二","imgUrl":"//img/2"},
		  {"type":1,"from":0,"to":10,"content":"一","imgUrl":"//img/1"},
		  {"type":1,"from":5,"to":5,"content":"   ","imgUrl":"//img/blank"},
		  {"type":1,"from":8,"to":4,"content":"bad"},
		  {"type":2,"from":10,"to":20,"content":"一点五"}
		 ]}}`)
	})
	info, err := c.FetchPlayerInfo(t.Context(), "BV", 9)
	if err != nil {
		t.Fatal(err)
	}
	want := []VideoChapter{
		{From: 0, To: 10, Content: "一", ImageURL: "https://img/1"},
		{From: 10, To: 20, Content: "一点五"},
		{From: 20, To: 30, Content: "二", ImageURL: "https://img/2"},
	}
	if !reflect.DeepEqual(info.Chapters, want) {
		t.Fatalf("chapters = %+v want %+v", info.Chapters, want)
	}
}

func TestRiskControlCooldown(t *testing.T) {
	old := riskCooldownDuration
	riskCooldownDuration = 60 * time.Millisecond
	defer func() { riskCooldownDuration = old }()

	cases := []struct {
		name       string
		status     int
		body       string
		wantAPI    int
		wantStatus int
	}{
		{"api -352", 200, `{"code":-352,"message":"风控"}`, -352, 0},
		{"api -429", 200, `{"code":-429,"message":"太频繁"}`, -429, 0},
		{"api -509", 200, `{"code":-509,"message":"限制"}`, -509, 0},
		{"http 412", 412, "blocked", 0, 412},
		{"http 429", 429, "slow down", 0, 429},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			c := NewClient()
			c.http.Transport = roundTrip(func(r *http.Request) *http.Response {
				n := calls.Add(1)
				if n == 1 {
					res := response(tc.body)
					res.StatusCode = tc.status
					return res
				}
				return response(`{"code":0,"data":{"ok":1}}`)
			})
			ctx := t.Context()
			var out struct{ Ok int }
			err := c.get(ctx, "/x/risk/path", nil, &out)
			if err == nil {
				t.Fatal("expected first request to fail")
			}
			if tc.wantAPI != 0 {
				var apiErr *APIError
				if !errors.As(err, &apiErr) || apiErr.Code != tc.wantAPI {
					t.Fatalf("err = %v", err)
				}
			} else {
				var httpErr *HTTPError
				if !errors.As(err, &httpErr) || httpErr.Status != tc.wantStatus || httpErr.Path != "/x/risk/path" {
					t.Fatalf("err = %v", err)
				}
			}
			if calls.Load() != 1 {
				t.Fatal(calls.Load())
			}

			err = c.get(ctx, "/x/risk/path", nil, &out)
			if !errors.Is(err, ErrRateLimited) {
				t.Fatalf("second error = %v", err)
			}
			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.Code != -352 {
				t.Fatalf("cooldown error = %v", err)
			}
			if calls.Load() != 1 {
				t.Fatalf("cooldown still hit network: %d", calls.Load())
			}

			time.Sleep(riskCooldownDuration + 40*time.Millisecond)
			if err := c.get(ctx, "/x/risk/path", nil, &out); err != nil || out.Ok != 1 || calls.Load() != 2 {
				t.Fatalf("after expiry: %v out=%+v calls=%d", err, out, calls.Load())
			}
		})
	}

	t.Run("separate paths are independent", func(t *testing.T) {
		var calls atomic.Int32
		c := NewClient()
		c.http.Transport = roundTrip(func(r *http.Request) *http.Response {
			calls.Add(1)
			if r.URL.Path == "/x/risk/a" {
				return response(`{"code":-352,"message":"风控"}`)
			}
			return response(`{"code":0,"data":{"ok":1}}`)
		})
		ctx := t.Context()
		var out struct{ Ok int }
		if err := c.get(ctx, "/x/risk/a", nil, &out); err == nil {
			t.Fatal("expected error")
		}
		if err := c.get(ctx, "/x/risk/b", nil, &out); err != nil || out.Ok != 1 {
			t.Fatal(err, out)
		}
		if err := c.get(ctx, "/x/risk/a", nil, &out); !errors.Is(err, ErrRateLimited) {
			t.Fatal(err)
		}
	})
}
