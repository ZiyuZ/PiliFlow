package bili

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type localTransport struct{ target *url.URL }

func (tr localTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.URL.Scheme, r.URL.Host = tr.target.Scheme, tr.target.Host
	return http.DefaultTransport.RoundTrip(r)
}

func localClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	c := NewClient()
	c.http.Transport = localTransport{target}
	c.SetCookies(AuthCookies{SESSDATA: "private", BiliJCT: "token", Buvid3: "3", Buvid4: "4"})
	c.mixin, c.expires = "test", time.Now().Add(time.Hour)
	return c
}

func TestPlayStreamPreferences(t *testing.T) {
	c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/x/player/wbi/playurl" || q.Get("w_rid") == "" || q.Get("cid") != "9" || q.Get("bvid") != "BV" {
			t.Error(r.URL)
		}
		fmt.Fprint(w, `{"code":0,"data":{"dash":{"video":[
 {"id":112,"codecid":7,"baseUrl":"high"},
 {"id":64,"codecs":"hvc1","baseUrl":"hevc"},
 {"id":64,"codecid":7,"baseUrl":"avc"},
 {"id":64,"codecid":13,"baseUrl":"av1"}]}}}`)
	})
	for _, tc := range []struct {
		qn          int
		codec, want string
	}{
		{80, "hevc", "hevc"}, {0, "av1", "high"}, {64, "av1", "av1"}, {32, "avc", "avc"}, {80, "auto", "avc"}, {-1, "", "high"},
	} {
		s, err := c.FetchPlayStreamWithPrefs(t.Context(), "BV", 9, tc.qn, tc.codec)
		if err != nil || s.VideoURL != tc.want {
			t.Errorf("%+v: %+v %v", tc, s, err)
		}
	}
}

func TestPlayerInfoAndCues(t *testing.T) {
	c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/x/player/wbi/v2":
			q := r.URL.Query()
			if q.Get("w_rid") == "" || q.Get("cid") != "9" || q.Get("bvid") != "BV" {
				t.Error(r.URL)
			}
			fmt.Fprint(w, `{"code":0,"data":{"last_play_time":9876,"last_play_cid":8,"subtitle":{"subtitles":[
 {"id":42,"lan":"en","lan_doc":"English","subtitle_url":"//api.bilibili.com/cues"},
 {"lan":"ai-zh","subtitle_url":"//sub/b"},{"lan":"fr","ai_type":1,"subtitle_url":"//sub/c"},{"subtitle_url":""}]}}}`)
		case "/cues":
			if r.Referer() != site+"/" || r.UserAgent() != userAgent || r.Header.Get("Cookie") != "" {
				t.Error(r.Header)
			}
			fmt.Fprint(w, `{"body":[{"from":3,"to":4,"content":"B"},{"from":0,"content":" "},{"from":1.5,"to":2,"content":"A"}]}`)
		default:
			t.Error(r.URL)
		}
	})
	p, err := c.FetchPlayerInfo(t.Context(), "BV", 9)
	if err != nil || p.LastPlayCID != 8 || p.LastPlayTimeMS != 9876 || len(p.Subtitles) != 3 || p.Subtitles[0] != (SubtitleTrack{42, "en", "English", api + "/cues", false}) || !p.Subtitles[1].IsAI || !p.Subtitles[2].IsAI {
		t.Fatal(p, err)
	}
	cues, err := c.FetchSubtitleCues(t.Context(), p.Subtitles[0].URL)
	if err != nil || !reflect.DeepEqual(cues, []SubtitleCue{{1.5, 2, "A"}, {3, 4, "B"}}) {
		t.Fatal(cues, err)
	}
}

func TestUserSpace(t *testing.T) {
	c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("mid") != "7" {
			t.Error(r.URL)
		}
		switch r.URL.Path {
		case "/x/web-interface/card":
			if q.Get("photo") != "false" {
				t.Error(q)
			}
			fmt.Fprint(w, `{"code":0,"data":{"card":{"mid":"7","name":"UP","face":"//pic","sign":"hello","fans":12,"attention":5},"archive_count":31,"follower":15,"following":true}}`)
		case "/x/space/wbi/arc/search":
			if q.Get("order") != "pubdate" || q.Get("pn") != "1" || q.Get("ps") != "30" || q.Get("tid") != "0" || q.Get("w_rid") == "" {
				t.Error(q)
			}
			fmt.Fprint(w, `{"code":0,"data":{"page":{"pn":1,"ps":30,"count":31},"list":{"vlist":[
 {"bvid":"BV","aid":6,"title":"T","author":"UP","mid":7,"pic":"//cover","length":"12:34","playback_position":37.5,"play":"--","video_review":3,"created":10,"description":"desc"},
 {"play":12345678901},{"play":"123"}]}}}`)
		default:
			t.Error(r.URL)
		}
	})
	card, err := c.FetchUserCard(t.Context(), 7)
	if err != nil || card != (UserCard{7, "UP", "https://pic", "hello", 15, 5, 31, true}) {
		t.Fatal(card, err)
	}
	p, err := c.FetchUserVideos(t.Context(), 7, "invalid", 0)
	want := VideoItem{BVID: "BV", AID: 6, Title: "T", Author: "UP", AuthorMID: 7, CoverURL: "https://cover", DurationSec: 754, PlaybackPercent: 37.5, Danmaku: 3, PubDate: 10, Desc: "desc"}
	if err != nil || p.Total != 31 || !p.HasMore || len(p.Items) != 3 || p.Items[0] != want || p.Items[1].Views != 12345678901 || p.Items[2].Views != 123 {
		t.Fatal(p, err)
	}
}

func TestInteractionState(t *testing.T) {
	c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		var data string
		switch r.URL.RequestURI() {
		case "/x/web-interface/archive/has/like?bvid=BV":
			data = "1"
		case "/x/web-interface/archive/coins?bvid=BV":
			data = `{"multiply":2}`
		case "/x/v2/fav/video/favoured?aid=1":
			data = `{"favoured":true}`
		case "/x/v3/fav/folder/created/list-all?rid=1&type=2&up_mid=7":
			data = `{"list":[{"id":8,"title":"Fav","media_count":4,"fav_state":1},{"fav_state":0}]}`
		case "/x/relation?fid=7":
			data = `{"attribute":6}`
		default:
			t.Error(r.URL)
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"code":0,"data":%s}`, data)
	})
	ctx := t.Context()
	if v, err := c.FetchVideoRelation(ctx, "BV", 1); err != nil || v != (VideoRelation{true, 2, true}) {
		t.Fatal(v, err)
	}
	if f, err := c.FavFoldersForVideo(ctx, 7, 1); err != nil || len(f) != 2 || f[0] != (FavFolderWithState{8, "Fav", 4, true}) || f[1].Favored {
		t.Fatal(f, err)
	}
	if followed, err := c.FetchFollowState(ctx, 7); err != nil || !followed {
		t.Fatal(followed, err)
	}
	if err := c.PostDanmaku(ctx, 1, 2, 0, " ", 0, 0, 0); err == nil {
		t.Fatal("accepted empty danmaku")
	}
}

func TestInteractionForms(t *testing.T) {
	ctx := t.Context()
	var c *Client
	cases := []struct {
		path, params, data string
		run                func() error
	}{
		{"/x/web-interface/archive/like", "bvid=BV&like=2", "null", func() error { return c.LikeVideo(ctx, "BV", false) }},
		{"/x/web-interface/coin/add", "bvid=BV&multiply=2&select_like=1", "null", func() error { return c.CoinVideo(ctx, "BV", 3, true) }},
		{"/x/web-interface/coin/add", "bvid=BV&multiply=1&select_like=0", "null", func() error { return c.CoinVideo(ctx, "BV", 0, false) }},
		{"/x/web-interface/archive/like/triple", "bvid=BV", `{"like":true,"coin":true,"multiply":2,"fav":true}`, func() error {
			v, err := c.TripleVideo(ctx, "BV")
			if err == nil && v != (VideoRelation{true, 2, true}) {
				t.Error(v)
			}
			return err
		}},
		{"/x/v3/fav/resource/deal", "rid=1&type=2&add_media_ids=3,4&del_media_ids=5", "null", func() error { return c.EditFavorite(ctx, 1, []int64{3, 4}, []int64{5}) }},
		{"/x/relation/modify", "fid=7&act=1&re_src=11", "null", func() error { return c.SetFollow(ctx, 7, true) }},
		{"/x/v2/reply/add", "type=1&oid=1&message=a%26b&root=3&parent=4&plat=1", `{"reply":{"rpid":12,"ctime":8,"member":{"uname":"u","avatar":"//pic"},"content":{"message":"a&b"}}}`, func() error {
			v, err := c.PostComment(ctx, 1, "a&b", 3, 4)
			if err == nil && (v.RPID != 12 || v.Author != "u" || v.AuthorFace != "https://pic" || v.TimeUnix != 8 || v.Content != "a&b") {
				t.Error(v)
			}
			return err
		}},
		{"/x/v2/dm/post", "type=1&oid=2&msg=hello&aid=1&progress=500&color=16777215&fontsize=25&pool=0&mode=1", "null", func() error { return c.PostDanmaku(ctx, 1, 2, 500, "hello", 0, 0, 0) }},
		{"/x/click-interface/web/heartbeat", "aid=1&cid=2&played_time=10&realtime=10&type=3&dt=2&play_type=0", "null", func() error { return c.ReportHeartbeat(ctx, 1, 2, 10) }},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			var called atomic.Int32
			c = localClient(t, func(w http.ResponseWriter, r *http.Request) {
				called.Add(1)
				if r.Method != "POST" || r.URL.Path != tc.path || r.ParseForm() != nil {
					t.Error(r.Method, r.URL)
				}
				want, err := url.ParseQuery(tc.params)
				if err != nil {
					t.Error(err)
				}
				want.Set("csrf", "token")
				for _, key := range []string{"rnd", "start_ts"} {
					if (key == "rnd" && strings.HasSuffix(tc.path, "/dm/post")) || (key == "start_ts" && strings.HasSuffix(tc.path, "/heartbeat")) {
						n, err := strconv.ParseInt(r.PostForm.Get(key), 10, 64)
						now := time.Now().Unix()
						if key == "rnd" {
							n /= 1e6
						}
						if err != nil || n < now-60 || n > now+1 {
							t.Error(key, n, err)
						}
						r.PostForm.Del(key)
					}
				}
				if !reflect.DeepEqual(r.PostForm, want) {
					t.Errorf("got %v want %v", r.PostForm, want)
				}
				fmt.Fprintf(w, `{"code":0,"data":%s}`, tc.data)
			})
			auth := c.Cookies()
			c.Logout()
			err := tc.run()
			if strings.HasSuffix(tc.path, "/heartbeat") {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || err.Error() != "bili: missing CSRF cookie" {
				t.Fatal(err)
			}
			if called.Load() != 0 {
				t.Fatal("guest request sent")
			}
			c.SetCookies(auth)
			if err := tc.run(); err != nil || called.Load() != 1 {
				t.Fatal("authenticated request", err)
			}
		})
	}
}
