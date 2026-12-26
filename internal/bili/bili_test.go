package bili

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestWBISigning(t *testing.T) {
	key := MixinKey("7cd084941338484aae1ad9425b84077c", "4932caff0ff746eab6f01bf08b70ac45")
	if key != "ea1db124af3c7062474693fa704f4ff8" {
		t.Fatal(key)
	}
	in := url.Values{"foo": {"1!'1()*4"}, "zab": {"1919810"}, "bar": {"514"}, "w_rid": {"old"}}
	q := SignParams(in, key, 1702204169)
	if q.Encode() != "bar=514&foo=114&w_rid=8f6f2b5b3d485fe1886cec6a0be8c5d4&wts=1702204169&zab=1919810" {
		t.Fatal(q)
	}
	if in.Get("foo") != "1!'1()*4" || in.Has("wts") {
		t.Fatal("mutated caller's values")
	}
	if encodeQuery(url.Values{"q": {"a + b"}}) != "q=a%20%2B%20b" {
		t.Fatal("incorrect space escaping")
	}
}

func TestParseVideoTarget(t *testing.T) {
	const bv = "BV17x411w7KC"
	for _, tc := range []struct {
		in, bvid string
		aid      int64
	}{
		{bv, bv, 0}, {" av123 ", "", 123}, {"https://www.bilibili.com/video/" + bv + "/?p=2#x", bv, 0},
		{"m.bilibili.com/video/av170001", "", 170001}, {"https://b23.tv/" + bv, bv, 0},
		{"b23.tv/av42", "", 42}, {"av0", "", 0}, {"BV1x", "", 0}, {"av999999999999999999999", "", 0},
		{"https://bilibili.com.example/video/" + bv, "", 0}, {"https://example.com/?v=" + bv, "", 0},
	} {
		b, a, ok := ParseVideoTarget(tc.in)
		if b != tc.bvid || a != tc.aid || ok != (tc.bvid != "" || tc.aid > 0) {
			t.Errorf("%s: %s %d %v", tc.in, b, a, ok)
		}
	}
}

type roundTrip func(*http.Request) *http.Response

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }

func response(body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func TestShortRedirect(t *testing.T) {
	c := NewClient()
	c.SetCookies(AuthCookies{SESSDATA: "private"})
	c.http.Transport = roundTrip(func(r *http.Request) *http.Response {
		if r.URL.String() != "https://b23.tv/Q3o2" || r.Header.Get("Cookie") != "" {
			t.Fatal(r.URL)
		}
		res := response("")
		res.StatusCode = 302
		res.Header.Set("Location", "https://www.bilibili.com/video/av42?p=2")
		return res
	})
	if _, aid, ok := c.ResolveVideoTarget(t.Context(), "b23.tv/Q3o2"); !ok || aid != 42 {
		t.Fatal(aid, ok)
	}
}

func TestDecodeDanmaku(t *testing.T) {
	// id 300, progress 1500ms, top, 25px, white, mid hash "hash", text "嗨", fixed32.
	elem := []byte{8, 0xac, 2, 16, 0xdc, 11, 24, 5, 32, 25, 40, 255, 255, 255, 7, 50, 4, 'h', 'a', 's', 'h', 58, 3, 0xe5, 0x97, 0xa8, 69, 0, 0, 0, 0}
	data := append([]byte{10, byte(len(elem))}, elem...)
	data = append(data, 16, 1, 10, 3, 58, 1, 'B')
	items, err := DecodeDanmaku(data)
	if err != nil || len(items) != 2 || items[0] != (DanmakuItem{ID: 300, TimeSec: 1.5, Mode: 5, FontSize: 25, Color: 0xffffff, MidHash: "hash", Text: "嗨"}) || items[1].Text != "B" {
		t.Fatal(items, err)
	}
	for _, bad := range [][]byte{{10, 2, 8}, {10, 1, 8}, {10, 2, 58, 4}, {0}, {10, 1, 15}, bytes.Repeat([]byte{255}, 11)} {
		if _, err := DecodeDanmaku(bad); err == nil {
			t.Errorf("accepted malformed message %x", bad)
		}
	}
}

func TestGuestFeedAndSearch(t *testing.T) {
	c := NewClient()
	calls := map[string]int{}
	c.http.Transport = roundTrip(func(r *http.Request) *http.Response {
		calls[r.URL.Path]++
		if r.Header.Get("Origin") != site || r.Referer() != site+"/" || r.UserAgent() == "" {
			t.Fatal(r.Header)
		}
		switch r.URL.Path {
		case "/x/frontend/finger/spi":
			return response(`{"code":0,"data":{"b_3":"a","b_4":"b"}}`)
		case navPath:
			return response(`{"code":-101,"data":{"wbi_img":{"img_url":"https://i/7cd084941338484aae1ad9425b84077c.png","sub_url":"https://i/4932caff0ff746eab6f01bf08b70ac45.png?v=1"}}}`)
		}
		if cookie, err := r.Cookie("buvid3"); err != nil || cookie.Value != "a" || len(r.URL.Query().Get("w_rid")) != 32 {
			t.Fatal(r.URL, r.Header)
		}
		if r.URL.Path == "/x/web-interface/wbi/search/type" {
			return response(`{"code":0,"data":{"result":[{"bvid":"BV17x411w7KC","title":"<em class='keyword'>茶</em>&amp;水","duration":"1:02:03","pic":"//i/a"}]}}`)
		}
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		io.WriteString(z, `{"code":0,"data":{"item":[{"id":123,"bvid":"BV17x411w7KC","rcmd_reason":{"content":"热门"}},{"bvid":"BV17x411w7KC","rcmd_reason":"音乐"},{"id":5}]}}`)
		z.Close()
		res := response(b.String())
		res.Header.Set("Content-Encoding", "gzip")
		return res
	})
	rows, err := c.HomeFeed(t.Context(), 0)
	if err != nil || len(rows) != 2 || rows[0].AID != 123 || rows[0].Reason != "热门" || rows[1].Reason != "音乐" {
		t.Fatal(rows, err)
	}
	rows, err = c.SearchVideos(t.Context(), "茶 水", 1)
	if err != nil || len(rows) != 1 || rows[0].Title != "茶&水" || rows[0].DurationSec != 3723 || rows[0].CoverURL != "https://i/a" {
		t.Fatal(rows, err)
	}
	if calls[navPath] != 1 || calls["/x/frontend/finger/spi"] != 1 {
		t.Fatal(calls)
	}
}

func TestQRAndWatchLater(t *testing.T) {
	c := NewClient()
	c.SetCookies(AuthCookies{Buvid3: "guest"})
	status := 86090
	c.http.Transport = roundTrip(func(r *http.Request) *http.Response {
		if r.Method == "POST" {
			if r.FormValue("csrf") != "token" || r.FormValue("bvid") != "BV17x411w7KC" || !strings.Contains(r.Header.Get("Cookie"), "SESSDATA=abc%2C") {
				t.Fatal(r.Header, r.Form)
			}
			return response(`{"code":0}`)
		}
		res := response(`{"code":0,"data":{"code":` + num(int64(status)) + `}}`)
		res.Header.Add("Set-Cookie", "SESSDATA=abc%2C; HttpOnly; Secure")
		res.Header.Add("Set-Cookie", "bili_jct=token; Path=/")
		return res
	})
	if state, _, err := c.PollQR(t.Context(), "key"); err != nil || state != QRScanned || c.IsLoggedIn() {
		t.Fatal(state, err)
	}
	status = 0
	state, a, err := c.PollQR(t.Context(), "key")
	if err != nil || state != QRConfirmed || a.Buvid3 != "guest" || !c.IsLoggedIn() {
		t.Fatal(state, err)
	}
	if err := c.AddWatchLater(t.Context(), "BV17x411w7KC"); err != nil {
		t.Fatal(err)
	}
	c.Logout()
	if c.IsLoggedIn() || c.AddWatchLater(t.Context(), "BV17x411w7KC") == nil {
		t.Fatal("logout retained credentials")
	}
}

func TestStreamSelection(t *testing.T) {
	var d playData
	err := json.Unmarshal([]byte(`{"accept_quality":[120,80],"accept_description":["4K","1080P"],"dash":{"video":[{"id":120,"baseUrl":"4k"},{"id":80,"base_url":"hevc","codecid":12},{"id":80,"baseUrl":"avc","codecs":"avc1","width":1920}],"audio":[{"baseUrl":"a","bandwidth":2},{"baseUrl":"b","bandwidth":3}]}}`), &d)
	if err != nil {
		t.Fatal(err)
	}
	s, err := d.stream(80, "auto")
	if err != nil || s.VideoURL != "avc" || s.AudioURL != "b" || s.Width != 1920 || s.QualityLabel != "1080P" || len(s.Qualities) != 2 {
		t.Fatal(s, err)
	}
	if s, err = d.stream(64, "auto"); err != nil || s.VideoURL != "avc" {
		t.Fatal(s, err)
	}
	d = playData{}
	if err = json.Unmarshal([]byte(`{"quality":64,"durl":[{"url":"mp4"}]}`), &d); err != nil {
		t.Fatal(err)
	}
	if s, err = d.stream(64, "auto"); err != nil || s.VideoURL != "mp4" || s.AudioURL != "" {
		t.Fatal(s, err)
	}
}

func TestDynamicForward(t *testing.T) {
	c := NewClient()
	c.http.Transport = roundTrip(func(r *http.Request) *http.Response {
		return response(`{"code":0,"data":{"has_more":true,"offset":"next","items":[{
 "id_str":"123","type":"DYNAMIC_TYPE_FORWARD",
 "modules":{"module_author":{"name":"甲"},"module_dynamic":{"desc":{"text":"转发"}},"module_stat":{"like":{"count":7}}},
 "orig":{"modules":{"module_author":{"name":"乙","mid":42},"module_dynamic":{"major":{"archive":{"aid":"999","bvid":"BV17x411w7KC","title":"投稿","duration_text":"03:12","stat":{"play":"1.5万"}}}}}}
 }]}}`)
	})
	posts, offset, more, err := c.DynamicFeed(t.Context(), "")
	if err != nil || len(posts) != 1 || offset != "next" || !more {
		t.Fatal(posts, offset, more, err)
	}
	p := posts[0]
	if p.Author != "甲" || p.QuoteSource != "乙" || p.QuoteTitle != "投稿" || p.Likes != 7 || p.Video == nil || p.Video.AID != 999 || p.Video.Views != 15000 || p.Video.DurationSec != 192 {
		t.Fatal(p)
	}
	if p.Type != "forward" || p.CommentOID != 123 || p.CommentType != 17 || p.Video.AuthorMID != 42 {
		t.Fatal("forward lost its own thread or the uploader", p)
	}
}

func TestCommentCursor(t *testing.T) {
	c := NewClient()
	c.SetCookies(AuthCookies{Buvid3: "guest", Buvid4: "device"})
	c.http.Transport = roundTrip(func(r *http.Request) *http.Response {
		if r.URL.Path == navPath {
			return response(`{"code":0,"data":{"wbi_img":{"img_url":"https://i/7cd084941338484aae1ad9425b84077c.png","sub_url":"https://i/4932caff0ff746eab6f01bf08b70ac45.png"}}}`)
		}
		q := r.URL.Query()
		if q.Get("mode") != "3" || q.Get("oid") != "123" {
			t.Fatal(q)
		}
		if q.Get("next") == "0" {
			return response(`{"code":0,"data":{"cursor":{"all_count":9,"pagination_reply":{"next_offset":"token"}},"replies":[{"rpid":9007199254740993,"replies":[{"content":{"message":"回复"}}]}]}}`)
		}
		if q.Get("pagination_str") != `{"offset":"token"}` {
			t.Fatal(q)
		}
		return response(`{"code":0,"data":{"cursor":{"is_end":true,"next":3}}}`)
	})
	rows, total, next, err := c.FetchComments(t.Context(), 123, true, 0)
	if err != nil || len(rows) != 1 || total != 9 || next == 0 || rows[0].RPID != 9007199254740993 || len(rows[0].Replies) != 1 || rows[0].Replies[0].Content != "回复" {
		t.Fatal(rows, total, next, err)
	}
	if _, _, end, err := c.FetchComments(t.Context(), 123, true, next); err != nil || end != 0 {
		t.Fatal(end, err)
	}
}

func TestDynamicPageAndUpdateCount(t *testing.T) {
	c := NewClient()
	c.http.Transport = roundTrip(func(r *http.Request) *http.Response {
		switch r.URL.Path {
		case "/x/polymer/web-dynamic/v1/feed/all":
			return response(`{"code":0,"data":{"update_baseline":"123456","items":[
 {"modules":{"module_author":{"mid":"42","pub_ts":"1735020000"},"module_stat":{"like":{"count":"37"},"comment":{"count":"5"},"forward":{"count":"2"}},"module_dynamic":{"major":{"archive":{"bvid":"BV17x411w7KC"}}}}},
 {"modules":{"module_author":{"mid":"43","pub_ts":""},"module_dynamic":{"major":{"archive":{"bvid":"BV17x411w7KC"}}}}}
 ]}}`)
		case "/x/polymer/web-dynamic/v1/feed/all/update":
			if r.URL.Query().Get("update_baseline") != "123456" || r.URL.Query().Get("type") != "all" {
				t.Fatal(r.URL)
			}
			return response(`{"code":0,"data":{"update_num":17}}`)
		default:
			t.Fatal(r.URL)
			return nil
		}
	})
	page, err := c.DynamicFeedPage(t.Context(), "")
	if err != nil || page.UpdateBaseline != "123456" || len(page.Posts) != 2 {
		t.Fatal(page, err)
	}
	first, second := page.Posts[0], page.Posts[1]
	if first.AuthorMID != 42 || first.Likes != 37 || first.Shares != 2 || first.Comments != 5 || first.Video == nil || first.Video.PubDate != 1735020000 || second.Video == nil || second.Video.PubDate != 0 {
		t.Fatal(first, second)
	}
	if n, err := c.DynamicUpdateCount(t.Context(), page.UpdateBaseline); err != nil || n != 17 {
		t.Fatal(n, err)
	}
}

func TestGuestCommentsSkipBuvid(t *testing.T) {
	const navBody = `{"code":0,"data":{"wbi_img":{"img_url":"https://i/7cd084941338484aae1ad9425b84077c.png","sub_url":"https://i/4932caff0ff746eab6f01bf08b70ac45.png"}}}`
	for _, seeded := range []bool{false, true} {
		name := "clean guest"
		if seeded {
			name = "seeded buvid jar"
		}
		t.Run(name, func(t *testing.T) {
			c := NewClient()
			if seeded {
				c.SetCookies(AuthCookies{Buvid3: "guest", Buvid4: "device", BNut: "1"})
			}
			calls := map[string]int{}
			c.http.Transport = roundTrip(func(r *http.Request) *http.Response {
				calls[r.URL.Path]++
				switch r.URL.Path {
				case "/x/frontend/finger/spi":
					t.Error("guest comments called EnsureBuvid")
					return response(`{"code":0,"data":{"b_3":"x","b_4":"y"}}`)
				case navPath:
					return response(navBody)
				case "/x/v2/reply/wbi/main":
					if r.Header.Get("Cookie") != "" {
						t.Errorf("guest comments sent cookies: %q", r.Header.Get("Cookie"))
					}
					q := r.URL.Query()
					if len(q.Get("w_rid")) != 32 || q.Get("oid") != "123" || q.Get("mode") != "2" {
						t.Fatal(q)
					}
					if q.Get("next") == "0" {
						return response(`{"code":0,"data":{"cursor":{"next":20,"all_count":50,"pagination_reply":{"next_offset":"token"}},"replies":[
						 {"rpid":1,"content":{"message":"a"}},{"rpid":2,"content":{"message":"b"}},
						 {"rpid":3,"content":{"message":"c"}},{"rpid":4,"content":{"message":"d"}}]}}`)
					}
					if q.Get("pagination_str") != `{"offset":"token"}` {
						t.Fatal(q)
					}
					return response(`{"code":0,"data":{"cursor":{"is_end":true,"next":0},"replies":[{"rpid":5,"content":{"message":"e"}}]}}`)
				default:
					t.Error(r.URL)
					return nil
				}
			})
			rows, total, next, err := c.FetchComments(t.Context(), 123, false, 0)
			if err != nil || len(rows) != 4 || total != 50 || next != 20 {
				t.Fatal(rows, total, next, err)
			}
			rows, _, end, err := c.FetchComments(t.Context(), 123, false, next)
			if err != nil || len(rows) != 1 || rows[0].RPID != 5 || end != 0 {
				t.Fatal(rows, end, err)
			}
			if calls["/x/v2/reply/wbi/main"] != 2 || calls[navPath] != 1 {
				t.Fatal(calls)
			}
		})
	}
}

func TestRegionFeedFallback(t *testing.T) {
	c := NewClient()
	c.SetCookies(AuthCookies{Buvid3: "3", Buvid4: "4"})
	c.mixin, c.expires = "test", time.Now().Add(time.Hour)
	rankingCalls := map[string]int{}
	newlistCalls := map[string]int{}
	archiveJSON := func(bvid string) string {
		return `{"bvid":"` + bvid + `","aid":42,"title":"T","pic":"//pic","duration":10,"pubdate":5,"owner":{"mid":7,"name":"UP","face":"//face"},"stat":{"view":9,"danmaku":2}}`
	}
	c.http.Transport = roundTrip(func(r *http.Request) *http.Response {
		switch r.URL.Path {
		case "/x/web-interface/newlist":
			rid, pn := r.URL.Query().Get("rid"), r.URL.Query().Get("pn")
			newlistCalls[rid]++
			if r.URL.Query().Get("ps") != "20" || pn == "" {
				t.Fatal(r.URL)
			}
			if rid == "167" && pn == "2" {
				return response(`{"code":0,"data":{"archives":[` + archiveJSON("BV167P2") + `]}}`)
			}
			return response(`{"code":0,"data":{"archives":[` + archiveJSON("BV"+rid+"P1") + `,` + archiveJSON("BV"+rid+"P1B") + `]}}`)
		case "/x/web-interface/ranking/v2":
			rid := r.URL.Query().Get("rid")
			rankingCalls[rid]++
			if r.URL.Query().Get("w_rid") == "" {
				t.Fatal(r.URL)
			}
			if rid == "36" {
				return response(`{"code":-400,"message":"请求错误"}`)
			}
			var list []string
			for i := 0; i < 25; i++ {
				list = append(list, archiveJSON("BVRANK"+num(int64(i))))
			}
			return response(`{"code":0,"data":{"list":[` + strings.Join(list, ",") + `]}}`)
		default:
			t.Error(r.URL)
			return nil
		}
	})
	if rows, err := c.RegionFeed(t.Context(), 13, 1); err != nil || len(rows) != 2 || rows[0].BVID != "BV13P1" || rankingCalls["13"] != 0 {
		t.Fatal(rows, err, rankingCalls)
	}
	if rows, err := c.RegionFeed(t.Context(), 13, 2); err != nil || rows != nil {
		t.Fatal("repeated newlist page should end pagination", rows, err)
	}
	if rows, err := c.RegionFeed(t.Context(), 167, 2); err != nil || len(rows) != 1 || rows[0].BVID != "BV167P2" {
		t.Fatal(rows, err)
	}
	if rows, err := c.RegionFeed(t.Context(), 36, 1); err != nil || len(rows) != 2 || rows[0].BVID != "BV36P1" || newlistCalls["36"] != 1 {
		t.Fatal(rows, err, newlistCalls)
	}
	rows, err := c.RegionFeed(t.Context(), 188, 2)
	if err != nil || len(rows) != 5 || rows[0].BVID != "BVRANK20" || rankingCalls["188"] != 1 {
		t.Fatal(rows, err, rankingCalls)
	}
}

func TestUserVideosRiskParamsAndRetry(t *testing.T) {
	const navBody = `{"code":0,"data":{"wbi_img":{"img_url":"https://i/7cd084941338484aae1ad9425b84077c.png","sub_url":"https://i/4932caff0ff746eab6f01bf08b70ac45.png"}}}`
	const okBody = `{"code":0,"data":{"page":{"pn":1,"ps":30,"count":31},"list":{"vlist":[{"bvid":"BV","aid":6,"title":"T","author":"UP","mid":7,"pic":"//cover","length":"0:10","play":5,"video_review":2,"created":10}]}}}`
	checkSpaceRequest := func(t *testing.T, r *http.Request, mid, page string) {
		t.Helper()
		if r.URL.Path != "/x/space/wbi/arc/search" {
			t.Fatal(r.URL)
		}
		if r.Referer() != "https://space.bilibili.com/"+mid+"/video" {
			t.Errorf("referer = %q", r.Referer())
		}
		q := r.URL.Query()
		for k, want := range map[string]string{
			"mid": mid, "order": "pubdate", "pn": page, "ps": "30", "tid": "0", "keyword": "",
			"platform": "web", "web_location": "1550101", "order_avoided": "true", "dm_img_list": "[]",
			"dm_img_str": "V2ViR0wgMS4wIChPcGVuR0wgRVMgMi4wIENocm9taXVtKQ", "dm_cover_img_str": "QU5HTEUgKE5WSURJQSkgRDMxMSk",
			"dm_img_inter": `{"ds":[],"wh":[0,0,0],"of":[0,0,0]}`,
		} {
			if q.Get(k) != want {
				t.Errorf("%s = %q, want %q", k, q.Get(k), want)
			}
		}
		if !q.Has("keyword") || len(q.Get("w_rid")) != 32 {
			t.Errorf("keyword present=%v w_rid=%q", q.Has("keyword"), q.Get("w_rid"))
		}
	}
	t.Run("guest params and buvid", func(t *testing.T) {
		c := NewClient()
		calls := map[string]int{}
		c.http.Transport = roundTrip(func(r *http.Request) *http.Response {
			calls[r.URL.Path]++
			switch r.URL.Path {
			case "/x/frontend/finger/spi":
				return response(`{"code":0,"data":{"b_3":"guest3","b_4":"guest4"}}`)
			case navPath:
				return response(navBody)
			case "/x/space/wbi/arc/search":
				checkSpaceRequest(t, r, "7", "1")
				if ck, err := r.Cookie("buvid3"); err != nil || ck.Value != "guest3" {
					t.Errorf("buvid3 cookie = %v %v", ck, err)
				}
				return response(okBody)
			default:
				t.Error(r.URL)
				return nil
			}
		})
		p, err := c.FetchUserVideos(t.Context(), 7, "", 0)
		if err != nil || p.Total != 31 || !p.HasMore || len(p.Items) != 1 || p.Items[0].BVID != "BV" || p.Items[0].Views != 5 {
			t.Fatal(p, err)
		}
		if calls["/x/frontend/finger/spi"] != 1 || calls[navPath] != 1 {
			t.Fatal(calls)
		}
	})
	t.Run("-352 then success resets WBI", func(t *testing.T) {
		c := NewClient()
		c.SetCookies(AuthCookies{Buvid3: "3", Buvid4: "4"})
		c.mixin, c.expires = "stale", time.Now().Add(time.Hour)
		attempts, navCalls := 0, 0
		c.http.Transport = roundTrip(func(r *http.Request) *http.Response {
			switch r.URL.Path {
			case navPath:
				navCalls++
				return response(navBody)
			case "/x/space/wbi/arc/search":
				attempts++
				checkSpaceRequest(t, r, "7", "1")
				if attempts == 1 {
					return response(`{"code":-352,"message":"风控校验失败"}`)
				}
				return response(okBody)
			default:
				t.Error(r.URL)
				return nil
			}
		})
		p, err := c.FetchUserVideos(t.Context(), 7, "pubdate", 1)
		if err != nil || !p.HasMore || len(p.Items) != 1 {
			t.Fatal(p, err)
		}
		if attempts != 2 || navCalls != 1 || c.mixin == "stale" {
			t.Fatal(attempts, navCalls, c.mixin)
		}
	})
	t.Run("HTTP 412 retries once then succeeds", func(t *testing.T) {
		c := NewClient()
		c.SetCookies(AuthCookies{Buvid3: "3", Buvid4: "4"})
		c.mixin, c.expires = "stale", time.Now().Add(time.Hour)
		attempts, navCalls := 0, 0
		c.http.Transport = roundTrip(func(r *http.Request) *http.Response {
			switch r.URL.Path {
			case navPath:
				navCalls++
				return response(navBody)
			case "/x/space/wbi/arc/search":
				attempts++
				checkSpaceRequest(t, r, "7", "1")
				if attempts == 1 {
					res := response("blocked")
					res.StatusCode = http.StatusPreconditionFailed
					return res
				}
				return response(okBody)
			default:
				t.Error(r.URL)
				return nil
			}
		})
		p, err := c.FetchUserVideos(t.Context(), 7, "pubdate", 1)
		if err != nil || len(p.Items) != 1 || attempts != 2 || navCalls != 1 {
			t.Fatal(p, err, attempts, navCalls)
		}
	})
	t.Run("HTTP 412 stops after one retry", func(t *testing.T) {
		c := NewClient()
		c.SetCookies(AuthCookies{Buvid3: "3", Buvid4: "4"})
		c.mixin, c.expires = "stale", time.Now().Add(time.Hour)
		attempts := 0
		c.http.Transport = roundTrip(func(r *http.Request) *http.Response {
			switch r.URL.Path {
			case navPath:
				return response(navBody)
			case "/x/space/wbi/arc/search":
				attempts++
				res := response("blocked")
				res.StatusCode = http.StatusPreconditionFailed
				return res
			default:
				t.Error(r.URL)
				return nil
			}
		})
		if _, err := c.FetchUserVideos(t.Context(), 7, "pubdate", 1); err == nil || !strings.Contains(err.Error(), "HTTP 412") || attempts != 2 {
			t.Fatal(err, attempts)
		}
	})
}

func TestSpaceTarget(t *testing.T) {
	for _, s := range []string{"space.bilibili.com/42", "https://space.bilibili.com/42/dynamic?a=1"} {
		if d, ok := ParseLink(s); !ok || d.MID != 42 {
			t.Fatal(s, d)
		}
	}
	for _, s := range []string{"space.bilibili.com.evil/42", "https://space.bilibili.com/-42", "https://user@space.bilibili.com/42", "space.bilibili.com/0"} {
		if _, ok := ParseLink(s); ok {
			t.Fatal(s)
		}
	}
	client := NewClientWithTransport(roundTrip(func(r *http.Request) *http.Response {
		res := response("")
		res.StatusCode = 302
		res.Header.Set("Location", "https://space.bilibili.com/42/video")
		return res
	}))
	if d, ok := client.ResolveLink(t.Context(), "b23.tv/short"); !ok || d.MID != 42 {
		t.Fatal(d)
	}
}
