package bili

import (
	"fmt"
	"net/http"
	"testing"
)

func TestDynamicLinkedVideo(t *testing.T) {
	c := NewClient()
	c.http.Transport = roundTrip(func(r *http.Request) *http.Response {
		return response(`{"code":0,"data":{"items":[
			{"id_str":"101","type":"DYNAMIC_TYPE_WORD","modules":{"module_author":{"name":"推荐者","mid":9},
			"module_dynamic":{"desc":{"text":"值得一看"},"additional":{"type":"ADDITIONAL_TYPE_UGC","ugc":{"id_str":"170001","title":"引用","duration":"03:12","cover":"//i.example/cover.jpg","jump_url":"//www.bilibili.com/video/av170001"}}}}},
			{"id_str":"102","type":"DYNAMIC_TYPE_DRAW","modules":{"module_dynamic":{"major":{"draw":{"items":[{"src":"//i.example/img.jpg"}]}},"additional":{"ugc":{"title":"另一条","jump_url":"//www.bilibili.com/video/BV17x411w7KC?from=dynamic"}}}}},
			{"id_str":"103","type":"DYNAMIC_TYPE_WORD","modules":{"module_author":{"name":"推荐者","mid":9},"module_dynamic":{"major":{"archive":{"aid":"170001","bvid":"BV17x411w7KC","title":"分享"}}}}}
		]}}`)
	})
	page, err := c.DynamicFeedPage(t.Context(), "")
	if err != nil || len(page.Posts) != 3 {
		t.Fatal(err, page)
	}
	for i, p := range page.Posts {
		if p.Video == nil || p.Video.BVID != "BV17x411w7KC" || p.Video.AuthorMID != 0 || p.Video.Author != "" || p.Type == "video" || p.CommentOID != int64(101+i) {
			t.Fatal("misattributed link", p, p.Video)
		}
	}
	if page.Posts[0].Video.DurationSec != 192 || page.Posts[0].Text != "值得一看" || len(page.Posts[1].Images) != 1 {
		t.Fatal("lost media", page)
	}
}

func TestDynamicCommentMetadata(t *testing.T) {
	c := NewClient()
	c.http.Transport = roundTrip(func(r *http.Request) *http.Response {
		return response(`{"code":0,"data":{"items":[
			{"id_str":"1","type":"DYNAMIC_TYPE_AV","basic":{"comment_id_str":"111","comment_type":1},
			 "modules":{"module_author":{"name":"A"},"module_dynamic":{"major":{"archive":{"aid":"999","bvid":"BV1","title":"投稿"}}}}},
			{"id_str":"2","type":"DYNAMIC_TYPE_DRAW","basic":{"comment_id_str":"222","comment_type":11},
			 "modules":{"module_author":{"name":"B"},"module_dynamic":{"major":{"draw":{"items":[{"src":"//i/img.jpg"}]}}}}},
			{"id_str":"3","type":"DYNAMIC_TYPE_WORD","basic":{"comment_id_str":"333","comment_type":17},
			 "modules":{"module_author":{"name":"C"},"module_dynamic":{"desc":{"text":"动态正文"}}}},
			{"id_str":"4","type":"DYNAMIC_TYPE_FORWARD","basic":{"comment_id_str":"444","comment_type":17},
			 "modules":{"module_author":{"name":"D"},"module_dynamic":{"desc":{"text":"转发"}}},
			 "orig":{"modules":{"module_author":{"name":"E"},"module_dynamic":{"major":{"archive":{"aid":"888","bvid":"BV2","title":"原投稿"}}}}}}
		]}}`)
	})
	page, err := c.DynamicFeedPage(t.Context(), "")
	if err != nil || len(page.Posts) != 4 {
		t.Fatalf("page=%+v err=%v", page, err)
	}
	want := []struct {
		typ string
		oid int64
		ct  int
	}{
		{"video", 111, 1},
		{"draw", 222, 11},
		{"text", 333, 17},
		{"forward", 444, 17},
	}
	for i, w := range want {
		p := page.Posts[i]
		if p.Type != w.typ || p.CommentOID != w.oid || p.CommentType != w.ct {
			t.Errorf("post[%d] = type=%q oid=%d commentType=%d, want %q/%d/%d", i, p.Type, p.CommentOID, p.CommentType, w.typ, w.oid, w.ct)
		}
	}
}

func TestDynamicCommentMetadataFallback(t *testing.T) {
	c := NewClient()
	c.http.Transport = roundTrip(func(r *http.Request) *http.Response {
		return response(`{"code":0,"data":{"items":[
			{"id_str":"123","type":"DYNAMIC_TYPE_AV",
			 "modules":{"module_author":{"name":"A"},"module_dynamic":{"major":{"archive":{"aid":"999","bvid":"BV1","title":"投稿"}}}}},
			{"id_str":"456","type":"DYNAMIC_TYPE_WORD",
			 "modules":{"module_author":{"name":"B"},"module_dynamic":{"desc":{"text":"正文"}}}},
			{"id_str":"789","type":"DYNAMIC_TYPE_DRAW",
			 "modules":{"module_author":{"name":"C"},"module_dynamic":{"major":{"draw":{"items":[{"src":"//i/img.jpg"}]}}}}}
		]}}`)
	})
	page, err := c.DynamicFeedPage(t.Context(), "")
	if err != nil || len(page.Posts) != 3 {
		t.Fatalf("page=%+v err=%v", page, err)
	}
	if p := page.Posts[0]; p.CommentOID != 999 || p.CommentType != 1 {
		t.Errorf("video fallback = oid %d type %d", p.CommentOID, p.CommentType)
	}
	if p := page.Posts[1]; p.CommentOID != 456 || p.CommentType != 17 {
		t.Errorf("text fallback = oid %d type %d", p.CommentOID, p.CommentType)
	}
	if p := page.Posts[2]; p.CommentOID != 789 || p.CommentType != 17 {
		t.Errorf("draw fallback = oid %d type %d", p.CommentOID, p.CommentType)
	}
}

func TestDynamicFeedOpusDrawTextAndFeatureFlag(t *testing.T) {
	c := NewClient()
	var gotFeatures string
	c.http.Transport = roundTrip(func(r *http.Request) *http.Response {
		gotFeatures = r.URL.Query().Get("features")
		return response(`{"code":0,"data":{"items":[
			{"id_str":"10","type":"DYNAMIC_TYPE_DRAW",
			 "modules":{"module_author":{"name":"图文作者"},
			 "module_dynamic":{"desc":null,"major":{"type":"MAJOR_TYPE_OPUS","opus":{
			   "title":"单图标题",
			   "summary":{"text":"单图正文内容"},
			   "pics":[{"url":"http://i0.hdslb.com/bfs/new_dyn/one.jpg"}]
			 }}}}},
			{"id_str":"11","type":"DYNAMIC_TYPE_DRAW",
			 "modules":{"module_author":{"name":"富文本作者"},
			 "module_dynamic":{"desc":null,"major":{"type":"MAJOR_TYPE_OPUS","opus":{
			   "title":"",
			   "summary":{"text":"","rich_text_nodes":[{"orig_text":"节点1 "},{"text":"节点2"}]},
			   "pics":[{"url":"http://i0.hdslb.com/bfs/new_dyn/two.jpg"}]
			 }}}}}
		]}}`)
	})
	page, err := c.DynamicFeedPage(t.Context(), "")
	if err != nil || len(page.Posts) != 2 {
		t.Fatalf("page=%+v err=%v", page, err)
	}
	if gotFeatures != dynamicFeedFeatures {
		t.Fatalf("features = %q, want %q", gotFeatures, dynamicFeedFeatures)
	}
	if p := page.Posts[0]; p.Type != "draw" || p.Text != "单图标题\n单图正文内容" || len(p.Images) != 1 {
		t.Fatalf("opus single-image post = %+v", p)
	}
	if p := page.Posts[1]; p.Type != "draw" || p.Text != "节点1 节点2" || len(p.Images) != 1 {
		t.Fatalf("opus rich_text_nodes post = %+v", p)
	}
}

func TestCommentAPIsByType(t *testing.T) {
	c := localClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/x/v2/reply/wbi/main":
			q := r.URL.Query()
			wantType := "17"
			if q.Get("oid") == "456" {
				wantType = "1"
			}
			if q.Get("type") != wantType || len(q.Get("w_rid")) != 32 {
				t.Errorf("main query = %v", q)
			}
			fmt.Fprint(w, `{"code":0,"data":{"cursor":{"is_end":true,"all_count":1},"replies":[{"rpid":1,"content":{"message":"hi"}}]}}`)
		case "/x/v2/reply/reply":
			q := r.URL.Query()
			if q.Get("type") != "17" || q.Get("oid") != "123" || q.Get("root") != "5" || q.Get("pn") != "1" || q.Get("ps") != "20" {
				t.Errorf("reply query = %v", q)
			}
			fmt.Fprint(w, `{"code":0,"data":{"page":{"num":1,"size":20,"count":1},"replies":[{"rpid":2,"content":{"message":"reply"}}]}}`)
		case "/x/v2/reply/action", "/x/v2/reply/del", "/x/v2/reply/add":
			if r.Method != http.MethodPost {
				t.Errorf("method = %s", r.Method)
			}
			if err := r.ParseForm(); err != nil {
				t.Error(err)
			}
			f := r.PostForm
			if f.Get("type") != "17" || f.Get("oid") != "123" || f.Get("csrf") != "token" {
				t.Errorf("form = %v", f)
			}
			switch r.URL.Path {
			case "/x/v2/reply/action":
				if f.Get("rpid") != "5" || f.Get("action") != "1" {
					t.Errorf("action form = %v", f)
				}
				fmt.Fprint(w, `{"code":0,"data":{}}`)
			case "/x/v2/reply/del":
				if f.Get("rpid") != "5" {
					t.Errorf("del form = %v", f)
				}
				fmt.Fprint(w, `{"code":0,"data":{}}`)
			case "/x/v2/reply/add":
				if f.Get("message") != "new" || f.Get("root") != "5" || f.Get("parent") != "6" {
					t.Errorf("add form = %v", f)
				}
				fmt.Fprint(w, `{"code":0,"data":{"reply":{"rpid":9,"content":{"message":"new"}}}}`)
			}
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	})

	rows, total, next, err := c.FetchCommentsByType(t.Context(), 123, 17, false, 0)
	if err != nil || len(rows) != 1 || total != 1 || next != 0 {
		t.Fatalf("comments rows=%+v total=%d next=%d err=%v", rows, total, next, err)
	}
	if _, _, _, err := c.FetchCommentsByType(t.Context(), 456, 0, false, 0); err != nil {
		t.Fatalf("default comment type: %v", err)
	}
	replies, count, hasMore, err := c.FetchCommentRepliesByType(t.Context(), 123, 17, 5, 1)
	if err != nil || len(replies) != 1 || count != 1 || hasMore {
		t.Fatalf("replies=%+v count=%d hasMore=%v err=%v", replies, count, hasMore, err)
	}
	if err := c.LikeCommentByType(t.Context(), 123, 17, 5, true); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteCommentByType(t.Context(), 123, 17, 5); err != nil {
		t.Fatal(err)
	}
	comment, err := c.PostCommentByType(t.Context(), 123, 17, "new", 5, 6)
	if err != nil || comment.RPID != 9 || comment.Content != "new" {
		t.Fatalf("post comment = %+v err=%v", comment, err)
	}
}
