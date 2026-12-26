package bili

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestSocialRequests(t *testing.T) {
	up := 1
	c := NewClientWithTransport(roundTrip(func(r *http.Request) *http.Response {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/x/web-interface/nav":
			return response(`{"code":0,"data":{"wbi_img":{"img_url":"https://i/7cd084941338484aae1ad9425b84077c.png","sub_url":"https://i/4932caff0ff746eab6f01bf08b70ac45.png"}}}`)
		case "/x/dynamic/feed/dyn/thumb":
			var b struct {
				ID string `json:"dyn_id_str"`
				Up int
			}
			if json.NewDecoder(r.Body).Decode(&b) != nil || r.Method != "POST" || q.Get("csrf") != "token" || b.Up != up || b.ID != "42" {
				t.Fatal(q, b)
			}
			return response(`{"code":0}`)
		case "/x/relation/tags":
			return response(`{"code":0,"data":[{"tagid":-10,"name":"特别关注"}]}`)
		case "/x/relation/tag":
			if q.Get("tagid") != "-10" || q.Get("mid") != "7" {
				t.Fatal(q)
			}
			return response(`{"code":0,"data":[{"mid":42,"uname":"甲"}]}`)
		case "/x/relation/followings/search":
			if q.Get("name") != "甲" || q.Get("w_rid") == "" {
				t.Fatal(q)
			}
			fallthrough
		case "/x/relation/followings":
			if q.Get("vmid") != "7" || q.Get("pn") != "2" {
				t.Fatal(q)
			}
			return response(`{"code":0,"data":{"total":51,"list":[{"mid":42,"uname":"甲"}]}}`)
		case "/x/polymer/web-dynamic/v1/feed/all":
			if q.Get("host_mid") != "42" {
				t.Fatal(q)
			}
			return response(`{"code":0,"data":{"items":[{"id_str":"42","modules":{"module_stat":{"like":{"status":true,"count":3}}}}]}}`)
		}
		t.Fatal(r.URL)
		return nil
	}))
	c.SetCookies(AuthCookies{SESSDATA: "s", BiliJCT: "token", Buvid3: "3", Buvid4: "4", BNut: "1"})
	ctx := t.Context()
	for up = 1; up <= 2; up++ {
		if err := c.LikeDynamic(ctx, "42", up == 1); err != nil {
			t.Fatal(err)
		}
	}
	if groups, err := c.FollowGroups(ctx); err != nil || len(groups) != 1 || groups[0].ID != -10 {
		t.Fatal(groups, err)
	}
	if users, _, err := c.GroupMembers(ctx, 7, -10, 1); err != nil || len(users) != 1 || users[0].MID != 42 {
		t.Fatal(users, err)
	}
	for _, q := range []string{"", "甲"} {
		if u, more, err := c.Followings(ctx, 7, 2, q); err != nil || more || len(u) != 1 || u[0].Name != "甲" {
			t.Fatal(u, err)
		}
	}
	if d, err := c.DynamicFeedByHost(ctx, "", 42); err != nil || len(d.Posts) != 1 || !d.Posts[0].Liked || d.Posts[0].Likes != 3 {
		t.Fatal(d, err)
	}
}
