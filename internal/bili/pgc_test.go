package bili

import (
	"errors"
	"net/http"
	"testing"
)

func TestPGCTargets(t *testing.T) {
	c := NewClientWithTransport(roundTrip(func(r *http.Request) *http.Response {
		if r.Header.Get("Cookie") != "" {
			t.Fatal("short link leaked cookies")
		}
		h := make(http.Header)
		h.Set("Location", "https://www.bilibili.com/bangumi/play/ep42?from=feed")
		return &http.Response{StatusCode: 302, Header: h, Body: http.NoBody}
	}))
	c.SetCookies(AuthCookies{SESSDATA: "s"})
	for _, v := range []string{"EP42", "b23.tv/xyz", "https://m.bilibili.com/bangumi/play/ep42/"} {
		if link, ok := c.ResolveLink(t.Context(), v); !ok || link.EpisodeID != 42 {
			t.Fatal(v, link)
		}
	}
	if link, ok := ParseLink("bilibili.com/bangumi/play/ss5?share=1"); !ok || link.SeasonID != 5 {
		t.Fatal(link)
	}
	for _, v := range []string{"ep0", "ss-4", "ss5/video", "www.bilibili.com.evil/bangumi/play/ep42", "bilibili.com/bangumi/play/ep42/no"} {
		if _, ok := ParseLink(v); ok {
			t.Fatal(v)
		}
	}
}
func TestPGCRequests(t *testing.T) {
	var actions []string
	c := NewClientWithTransport(roundTrip(func(r *http.Request) *http.Response {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/x/click-interface/web/heartbeat":
			if r.FormValue("type") != "4" || r.FormValue("epid") != "2" || r.FormValue("sid") != "7" || r.FormValue("played_time") != "23" || r.FormValue("csrf") != "token" {
				t.Fatal(r.Form)
			}
			return response(`{"code":0}`)
		case "/pgc/view/web/season":
			if (q.Get("season_id") == "7") == (q.Get("ep_id") == "2") {
				t.Fatal(q)
			}
			return response(`{"code":0,"result":{"season_id":7,"title":"测试","rating":{"score":9.2},"total":12,"episodes":[{"id":2,"aid":12,"cid":34,"title":"1","long_title":"开始","duration":60000,"badge":"大会员"}],"section":[{"title":"花絮","episodes":[{"id":3,"badge":"预告"}]}],"seasons":[{"season_id":8}]}}`)
		case "/pgc/view/web/season/user/status":
			return response(`{"code":0,"result":{"follow":1,"progress":{"last_ep_id":2,"last_time":30}}}`)
		case "/pgc/player/web/v2/playurl":
			if q.Get("ep_id") == "3" {
				return response(`{"code":-10403,"message":"地区限制"}`)
			}
			if q.Get("cid") != "34" || q.Get("qn") != "80" || q.Get("fnval") != "4048" {
				t.Fatal(q)
			}
			return response(`{"code":0,"result":{"video_info":{"is_preview":1,"dash":{"video":[{"id":80,"base_url":"https://v","backup_url":["https://backup"]},{"id":64,"baseUrl":"https://sd"}],"audio":[{"baseUrl":"https://a"}]}}}}`)
		case "/pgc/web/follow/add", "/pgc/web/follow/del":
			if r.Method != "POST" || r.FormValue("csrf") != "token" || r.FormValue("season_id") != "7" {
				t.Fatal(r)
			}
			actions = append(actions, r.URL.Path)
			return response(`{"code":0,"result":{"toast":"成功"}}`)
		case "/x/space/bangumi/follow/list":
			if q.Get("vmid") != "42" || q.Get("pn") != "2" || q.Get("type") != "2" {
				t.Fatal(q)
			}
			return response(`{"code":0,"data":{"list":[{"season_id":7,"progress":"看到第2话"}],"total":16}}`)
		}
		t.Fatal(r.URL)
		return nil
	}))
	ctx := t.Context()
	c.SetCookies(AuthCookies{SESSDATA: "s", BiliJCT: "token"})
	if err := c.ReportEpisodeHeartbeat(ctx, 12, 34, 23, 7, 2, 1); err != nil {
		t.Fatal(err)
	}
	for _, ep := range []int64{0, 2} {
		s, err := c.FetchSeason(ctx, 7, ep)
		if err != nil || s.Rating.Score != 9.2 || s.Total != 12 || len(s.Episodes) != 1 || s.Episodes[0].Name() != "1 开始" || s.Episodes[0].Duration != 60000 || s.Seasons[0].ID != 8 {
			t.Fatal(s, err)
		}
		if e, ok := s.Episode(3); !ok || !e.Preview() {
			t.Fatal(e)
		}
	}
	if st, err := c.FetchSeasonStatus(ctx, 7); err != nil || st.Follow != 1 || st.Progress.Time != 30 || st.Progress.EpisodeID != 2 {
		t.Fatal(st, err)
	}
	for _, on := range []bool{true, false} {
		if err := c.FollowSeason(ctx, 7, on); err != nil {
			t.Fatal(err)
		}
	}
	if len(actions) != 2 || actions[0] != "/pgc/web/follow/add" || actions[1] != "/pgc/web/follow/del" {
		t.Fatal(actions)
	}
	if items, more, err := c.FollowedSeasons(ctx, 42, 2, 2); err != nil || more || len(items) != 1 || items[0].Progress == "" {
		t.Fatal(items, more, err)
	}
	if s, err := c.FetchPGCStream(ctx, 2, 34, "", 80, "auto"); err != nil || !s.Preview || s.AudioURL != "https://a" || len(s.VideoURLs) != 2 || s.Quality != 80 {
		t.Fatal(s, err)
	}
	var restrict PlaybackRestriction
	if _, err := c.FetchPGCStream(ctx, 3, 0, "", 80, "auto"); !errors.As(err, &restrict) {
		t.Fatal(err)
	}
}
