package bili

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestMessageContentAndReadingLink(t *testing.T) {
	var row messageRow
	err := json.Unmarshal([]byte(`{"counts":11,"users":[{"mid":1,"nickname":"甲"},{"mid":2,"nickname":"乙"}],"item":{"business":"弹幕","title":"这段真好看","uri":"//www.bilibili.com/video/av201"}}`), &row)
	if err != nil {
		t.Fatal(err)
	}
	m := row.message(ReceivedLikes)
	if m.Kind != ReceivedLikes || m.Author != "甲" || m.SecondAuthor != "乙" || m.Count != 11 || m.MID != 1 || m.Business != "弹幕" || m.Body != "这段真好看" || m.Context != "" || m.Target.AID != 201 {
		t.Fatal(m)
	}
	row.Item.URI = "bilibili://article/741"
	row.Item.Source = "回复内容"
	row.Item.Target = "引用原文"
	m = row.message(Replies)
	if m.Context != "引用原文" || m.Body != "回复内容" || m.Target.ArticleID != 741 {
		t.Fatal(m)
	}
}

func TestNotificationAPI(t *testing.T) {
	c := NewClientWithTransport(roundTrip(func(r *http.Request) *http.Response {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/x/msgfeed/unread":
			return response(`{"code":0,"data":{"reply":3,"at":2,"like":1,"sys_msg":4}}`)
		case "/x/msgfeed/reply":
			if q.Get("reply_time") != "10" || q.Get("id") != "2" {
				t.Fatal(q)
			}
			return response(`{"code":0,"data":{"cursor":{"id":1,"time":9},"items":[{"id":1,"reply_time":9,"user":{"mid":"12","nickname":"甲"},"item":{"native_uri":"bilibili://video/123","source_content":"回复","target_reply_content":"原文"}}]}}`)
		case "/x/msgfeed/at":
			return response(`{"code":0,"data":{"items":[{"id":7,"at_time":12,"item":{"business_id":1,"subject_id":"66"}}]}}`)
		case "/x/msgfeed/like":
			return response(`{"code":0,"data":{"latest":{"items":[{"id":4,"users":[{"mid":3}]}]},"total":{"items":[{"id":4},{"id":2}],"cursor":{"is_end":true}}}}`)
		}
		if _, err := r.Cookie("SESSDATA"); err != nil || r.URL.Host != "message.bilibili.com" {
			t.Fatal(err, r.URL)
		}
		switch r.URL.Path {
		case "/x/sys-msg/query_notify_list":
			return response(`{"code":0,"data":[{"id":4,"cursor":"123456789123456789","title":"系统","content":"{\"web\":\"通知\"}"}]}`)
		case "/x/sys-msg/update_cursor":
			if q.Get("cursor") != "123456789123456789" || q.Get("csrf") != "token" {
				t.Fatal(q)
			}
			return response(`{"code":0}`)
		}
		t.Fatal(r.URL)
		return nil
	}))
	c.SetCookies(AuthCookies{SESSDATA: "s", BiliJCT: "token"})
	ctx := t.Context()
	if n, e := c.UnreadMessages(ctx); e != nil || n.Total() != 10 || n[Mentions] != 2 {
		t.Fatal(n, e)
	}
	if p, e := c.Messages(ctx, Replies, MessageCursor{2, 10}); e != nil || len(p.Items) != 1 || !p.More || p.Next.ID != 1 || p.Items[0].Target.AID != 123 || p.Items[0].Context != "原文" {
		t.Fatal(p, e)
	}
	if p, e := c.Messages(ctx, Mentions, MessageCursor{}); e != nil || len(p.Items) != 1 || p.Items[0].Target.AID != 66 {
		t.Fatal(p, e)
	}
	if p, e := c.Messages(ctx, ReceivedLikes, MessageCursor{}); e != nil || len(p.Items) != 2 || p.Items[0].MID != 3 || p.More {
		t.Fatal(p, e)
	}
	p, e := c.Messages(ctx, SystemNotices, MessageCursor{})
	if e != nil || len(p.Items) != 1 || p.Items[0].Body != "通知" {
		t.Fatal(p, e)
	}
	if e = c.MarkSystemRead(ctx, p.ReadCursor); e != nil {
		t.Fatal(e)
	}
}
