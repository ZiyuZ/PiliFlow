package bili

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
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

func TestStreamSelection(t *testing.T) {
	var d playData
	err := json.Unmarshal([]byte(`{"accept_quality":[120,80],"accept_description":["4K","1080P"],"dash":{"video":[{"id":120,"baseUrl":"4k"},{"id":80,"base_url":"hevc","codecid":12},{"id":80,"baseUrl":"avc","codecs":"avc1","width":1920}],"audio":[{"baseUrl":"a","bandwidth":2},{"baseUrl":"b","bandwidth":3}],"dolby":{"audio":[{"base_url":"//dolby","backup_url":["//backup"]}]},"flac":{"audio":{"baseUrl":"https://lossless"}}}}`), &d)
	if err != nil {
		t.Fatal(err)
	}
	s, err := d.stream(80, "auto")
	if err != nil || s.VideoURL != "avc" || s.AudioURL != "b" || s.Width != 1920 || s.QualityLabel != "1080P" || len(s.Qualities) != 2 {
		t.Fatal(s, err)
	}
	if s.SelectAudio("dolby") != "dolby" || len(s.AudioURLs) != 2 || s.AudioURLs[1] != "https://backup" {
		t.Fatal(s)
	}
	if s.SelectAudio("flac") != "flac" || s.AudioURL != "https://lossless" {
		t.Fatal(s)
	}
	s.AudioTracks = s.AudioTracks[:1]
	if s.SelectAudio("flac") != "standard" || s.AudioURL != "b" {
		t.Fatal(s)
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

func TestParseCookieString(t *testing.T) {
	got, err := ParseCookieString(` Cookie: "SESSDATA=abc%2Cdef; bili_jct=tok; DedeUserID=12345; buvid3=b3; buvid4=b4; b_nut=99; other=x" `)
	if err != nil {
		t.Fatal(err)
	}
	want := AuthCookies{
		SESSDATA:   "abc%2Cdef",
		BiliJCT:    "tok",
		DedeUserID: "12345",
		Buvid3:     "b3",
		Buvid4:     "b4",
		BNut:       "99",
	}
	if got != want {
		t.Fatalf("ParseCookieString = %+v, want %+v", got, want)
	}

	if _, err := ParseCookieString("bili_jct=tok; DedeUserID=1"); err == nil {
		t.Fatal("missing SESSDATA should return an error")
	}
	if _, err := ParseCookieString("SESSDATA=; bili_jct=tok"); err == nil {
		t.Fatal("empty SESSDATA should return an error")
	}
	if _, err := ParseCookieString(""); err == nil {
		t.Fatal("empty cookie string should return an error")
	}

	plain, err := ParseCookieString("SESSDATA=only; DedeUserID=7")
	if err != nil || plain.SESSDATA != "only" || plain.DedeUserID != "7" || plain.BiliJCT != "" {
		t.Fatalf("plain cookies = %+v %v", plain, err)
	}
}

func TestParseSubtitleFileMalformed(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
	}{
		{"empty", "   \n"},
		{"bad json", `{"body":[`},
		{"no timestamps", "just some text"},
		{"bad timing", "1\nnot-a-time --> also-bad\nText\n"},
		{"empty text", "1\n00:00:01,000 --> 00:00:02,000\n\n"},
	} {
		if cues, err := ParseSubtitleFile("bad.srt", []byte(tc.data)); err == nil {
			t.Errorf("%s: expected error, got cues %+v", tc.name, cues)
		}
	}
}
