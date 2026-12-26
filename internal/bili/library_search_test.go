package bili

import (
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func TestHistoryProgress(t *testing.T) {
	var calls atomic.Int32
	client := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/x/web-interface/history/cursor" {
			t.Error(r.URL)
		}
		fmt.Fprint(w, `{"code":0,"data":{"cursor":{"max":12,"view_at":36},"list":[
			{"history":{"bvid":"BV1","cid":7},"progress":30,"duration":60,"view_at":40},
			{"history":{"bvid":"BV2"},"progress":-1,"duration":90,"view_at":36}]}}`)
	})
	list, maxID, at, err := client.History(t.Context(), 0, 0)
	if err != nil || calls.Load() != 1 || maxID != 12 || at != 36 || len(list) != 2 ||
		list[0].ProgressSec != 30 || list[0].CID != 7 || list[0].ViewedAt != 40 || list[1].ProgressSec != -1 {
		t.Fatal(list, maxID, at, err)
	}
}

func TestLibraryMutations(t *testing.T) {
	ctx := t.Context()
	var c *Client
	cases := []struct {
		name, path, form string
		data             string
		run              func() error
	}{
		{"remove watch later", "/x/v2/history/toview/del", "aid=42", "null", func() error { return c.RemoveWatchLater(ctx, 42) }},
		{"clear watched watch later", "/x/v2/history/toview/del", "viewed=true", "null", func() error { return c.ClearWatchedWatchLater(ctx) }},
		{"clear all watch later", "/x/v2/history/toview/clear", "", "null", func() error { return c.ClearAllWatchLater(ctx) }},
		{"delete history", "/x/v2/history/delete", "kid=archive_42", "null", func() error { return c.DeleteHistoryItem(ctx, 42) }},
		{"clear history", "/x/v2/history/clear", "", "null", func() error { return c.ClearHistory(ctx) }},
		{"set history paused", "/x/v2/history/shadow/set", "switch=true", "null", func() error { return c.SetHistoryPaused(ctx, true) }},
		{"set history resumed", "/x/v2/history/shadow/set", "switch=false", "null", func() error { return c.SetHistoryPaused(ctx, false) }},
		{"edit folder", "/x/v3/fav/folder/edit", "intro=notes&media_id=9&privacy=1&title=New", "null", func() error { return c.EditFavFolder(ctx, 9, "New", "notes", true) }},
		{"delete folder", "/x/v3/fav/folder/del", "media_ids=9", "null", func() error { return c.DeleteFavFolder(ctx, 9) }},
		{"clean invalid favs", "/x/v3/fav/resource/clean", "media_id=9&platform=web", "null", func() error { return c.CleanInvalidFavs(ctx, 9) }},
		{"remove fav video", "/x/v3/fav/resource/deal", "add_media_ids=&del_media_ids=9&rid=42&type=2", "null", func() error { return c.RemoveFavVideo(ctx, 9, 42) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var called atomic.Int32
			c = localClient(t, func(w http.ResponseWriter, r *http.Request) {
				called.Add(1)
				if r.Method != "POST" || r.URL.Path != tc.path || r.ParseForm() != nil {
					t.Error(r.Method, r.URL)
				}
				want, err := url.ParseQuery(tc.form)
				if err != nil {
					t.Error(err)
				}
				want.Set("csrf", "token")
				if !reflect.DeepEqual(r.PostForm, want) {
					t.Errorf("got %v want %v", r.PostForm, want)
				}
				fmt.Fprintf(w, `{"code":0,"data":%s}`, tc.data)
			})
			auth := c.Cookies()
			c.Logout()
			if err := tc.run(); err == nil || err.Error() != "bili: missing CSRF cookie" {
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

func TestFavFolderCreateAndHistoryPaused(t *testing.T) {
	c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/x/v3/fav/folder/add":
			if r.Method != "POST" || r.ParseForm() != nil {
				t.Error(r.Method, r.URL)
			}
			want := url.Values{"title": {"Watch"}, "intro": {"later"}, "privacy": {"1"}, "csrf": {"token"}}
			if !reflect.DeepEqual(r.PostForm, want) {
				t.Errorf("got %v want %v", r.PostForm, want)
			}
			fmt.Fprint(w, `{"code":0,"data":{"id":11,"title":"Watch","media_count":0,"attr":1}}`)
		case "/x/v2/history/shadow":
			if r.Method != "GET" {
				t.Error(r.Method)
			}
			fmt.Fprint(w, `{"code":0,"data":true}`)
		default:
			t.Error(r.URL)
			http.NotFound(w, r)
		}
	})
	folder, err := c.CreateFavFolder(t.Context(), "Watch", "later", true)
	if err != nil || folder != (FavFolder{ID: 11, Title: "Watch", MediaCount: 0, Intro: "", Attr: 1}) {
		t.Fatal(folder, err)
	}
	paused, err := c.FetchHistoryPaused(t.Context())
	if err != nil || !paused {
		t.Fatal(paused, err)
	}
}

func TestFavVideosQuery(t *testing.T) {
	c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/x/v3/fav/resource/list" {
			t.Error(r.URL)
		}
		q := r.URL.Query()
		if q.Get("media_id") != "80" || q.Get("order") != "view" || q.Get("keyword") != "go" || q.Get("pn") != "2" || q.Get("ps") != "20" || q.Get("type") != "0" {
			t.Error(q)
		}
		fmt.Fprint(w, `{"code":0,"data":{"has_more":true,"medias":[
		 {"id":5,"bvid":"BV1","title":"T","cover":"//cover","intro":"desc","duration":90,"pubtime":7,
		  "upper":{"mid":3,"name":"UP","face":"//face"},"cnt_info":{"play":12,"danmaku":4}},
		 {"title":"invalid"}]}}`)
	})
	items, hasMore, err := c.FavVideosQuery(t.Context(), 80, "view", "go", 2)
	want := VideoItem{BVID: "BV1", AID: 5, Title: "T", Author: "UP", AuthorMID: 3, AuthorFace: "https://face", CoverURL: "https://cover", DurationSec: 90, Views: 12, Danmaku: 4, PubDate: 7, Desc: "desc"}
	if err != nil || !hasMore || len(items) != 1 || items[0] != want {
		t.Fatal(items, hasMore, err)
	}

	c = localClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("order") != "mtime" || q.Get("pn") != "1" || q.Has("keyword") {
			t.Error(q)
		}
		fmt.Fprint(w, `{"code":0,"data":{"has_more":false,"medias":[]}}`)
	})
	items, hasMore, err = c.FavVideosQuery(t.Context(), 80, "invalid", "", 0)
	if err != nil || hasMore || len(items) != 0 {
		t.Fatal(items, hasMore, err)
	}
	if rows, err := c.FavVideos(t.Context(), 80, 1); err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
}

func TestSearchVideosFilteredAndUsers(t *testing.T) {
	checkWBI := func(t *testing.T, r *http.Request) {
		t.Helper()
		if r.Method != "GET" || len(r.URL.Query().Get("w_rid")) != 32 {
			t.Error(r.Method, r.URL)
		}
	}
	t.Run("videos", func(t *testing.T) {
		c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
			checkWBI(t, r)
			if r.URL.Path != "/x/web-interface/wbi/search/type" {
				t.Error(r.URL)
			}
			q := r.URL.Query()
			if q.Get("search_type") != "video" || q.Get("keyword") != "go" || q.Get("page") != "2" || q.Get("order") != "click" || q.Get("duration") != "3" || q.Get("tids") != "188" {
				t.Error(q)
			}
			fmt.Fprint(w, `{"code":0,"data":{"num_pages":5,"result":[
			 {"bvid":"BV1","aid":7,"title":"<em class=\"keyword\">Go</em>&amp;Rust","author":"UP","mid":3,"pic":"//pic","upic":"//face","description":"desc","duration":"12:34","play":99,"video_review":8,"pubdate":123},
			 {"title":"invalid"}]}}`)
		})
		opts := SearchOptions{Keyword: "go", Order: "click", Duration: 3, TID: 188, Page: 2}
		items, hasMore, err := c.SearchVideosFiltered(t.Context(), opts)
		want := VideoItem{BVID: "BV1", AID: 7, Title: "Go&Rust", Author: "UP", AuthorMID: 3, AuthorFace: "https://face", CoverURL: "https://pic", DurationSec: 754, Views: 99, Danmaku: 8, PubDate: 123, Desc: "desc"}
		if err != nil || !hasMore || len(items) != 1 || items[0] != want {
			t.Fatal(items, hasMore, err)
		}
		opts.Duration, opts.Page = 9, 5
		c = localClient(t, func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			if q.Has("duration") || q.Has("order") || q.Has("tids") || q.Get("page") != "5" {
				t.Error(q)
			}
			fmt.Fprint(w, `{"code":0,"data":{"num_pages":5,"result":[]}}`)
		})
		_, hasMore, err = c.SearchVideosFiltered(t.Context(), SearchOptions{Keyword: "go", Duration: 9, Page: 5})
		if err != nil || hasMore {
			t.Fatal(hasMore, err)
		}
		c = localClient(t, func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			if q.Has("duration") || q.Has("order") || q.Has("tids") || q.Get("page") != "1" || q.Get("keyword") != "go" {
				t.Error(q)
			}
			fmt.Fprint(w, `{"code":0,"data":{"result":[{"bvid":"BV1","title":"T"}]}}`)
		})
		items, err = c.SearchVideos(t.Context(), "go", 0)
		if err != nil || len(items) != 1 || items[0].BVID != "BV1" {
			t.Fatal(items, err)
		}
	})
	t.Run("users", func(t *testing.T) {
		c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
			checkWBI(t, r)
			q := r.URL.Query()
			if q.Get("search_type") != "bili_user" || q.Get("keyword") != "up" || q.Get("page") != "1" {
				t.Error(q)
			}
			fmt.Fprint(w, `{"code":0,"data":{"num_pages":2,"result":[
			 {"mid":42,"uname":"UP","upic":"//face","usign":"hello","fans":100,"videos":5,"is_upuser":true}]}}`)
		})
		users, hasMore, err := c.SearchUsers(t.Context(), "up", 0)
		want := SearchUserItem{MID: 42, Name: "UP", Face: "https://face", Sign: "hello", Fans: 100, Videos: 5, IsUp: true}
		if err != nil || !hasMore || len(users) != 1 || users[0] != want {
			t.Fatal(users, hasMore, err)
		}
	})
}

func TestSearchSuggestAndHot(t *testing.T) {
	t.Run("suggest", func(t *testing.T) {
		var called atomic.Int32
		c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
			called.Add(1)
			if r.URL.Path != "/main/suggest" {
				t.Error(r.URL)
			}
			q := r.URL.Query()
			if q.Get("term") != "go lang" || q.Get("main_ver") != "v1" || q.Get("func") != "suggest" || q.Get("suggest_type") != "accurate" || q.Get("sub_type") != "tag" || q.Get("tag_num") != "10" {
				t.Error(q)
			}
			fmt.Fprint(w, `{"code":0,"result":{"tag":[
			 {"value":"Go <em>教程</em>","name":"x"},
			 {"value":"Go 教程"},
			 {"value":" "},
			 {"value":"Rust"}]}}`)
		})
		items, err := c.FetchSearchSuggest(t.Context(), "  ")
		if err != nil || items != nil || called.Load() != 0 {
			t.Fatal(items, err, called.Load())
		}
		items, err = c.FetchSearchSuggest(t.Context(), " go lang ")
		if err != nil || !reflect.DeepEqual(items, []string{"Go 教程", "Rust"}) {
			t.Fatal(items, err)
		}
	})
	t.Run("hot", func(t *testing.T) {
		c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/x/web-interface/wbi/search/square" {
				t.Error(r.URL)
			}
			q := r.URL.Query()
			if q.Get("limit") != "15" || len(q.Get("w_rid")) != 32 {
				t.Error(q)
			}
			fmt.Fprint(w, `{"code":0,"data":{"trending":{"list":[
			 {"keyword":"Go","show_name":"Go 热搜","icon":"//icon"},
			 {"keyword":"Rust"}]}}}`)
		})
		items, err := c.FetchHotSearch(t.Context())
		want := []HotSearchItem{{Keyword: "Go", ShowName: "Go 热搜", Icon: "//icon"}, {Keyword: "Rust"}}
		if err != nil || !reflect.DeepEqual(items, want) {
			t.Fatal(items, err)
		}
	})
	t.Run("suggest error", func(t *testing.T) {
		c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{"code":-400,"message":"bad"}`)
		})
		if _, err := c.FetchSearchSuggest(t.Context(), "x"); err == nil || !strings.Contains(err.Error(), "bad") {
			t.Fatal(err)
		}
	})
}
