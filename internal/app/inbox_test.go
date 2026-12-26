package app

import (
	"net/http"
	"testing"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
)

func TestNotificationTitles(t *testing.T) {
	for _, tc := range []struct {
		m    bili.Message
		want string
	}{
		{bili.Message{Kind: bili.ReceivedLikes, Author: "甲", SecondAuthor: "乙", Count: 11, Business: "弹幕"}, "甲、乙 等 11 人 赞了你的弹幕"},
		{bili.Message{Kind: bili.ReceivedLikes, Author: "甲", SecondAuthor: "乙", Count: 2, Business: "评论"}, "甲、乙 赞了你的评论"},
		{bili.Message{Kind: bili.ReceivedLikes, Author: "甲", Count: 11, Business: "评论"}, "甲 等 11 人 赞了你的评论"},
		{bili.Message{Kind: bili.ReceivedLikes, Author: "甲", Business: "评论"}, "甲 赞了你的评论"},
		{bili.Message{Kind: bili.Replies, Author: "甲", Count: 4, Business: "评论"}, "甲 回复了你的评论"},
		{bili.Message{Kind: bili.Mentions, Author: "甲", Business: "动态"}, "甲 在动态中提到了你"},
		{bili.Message{Kind: bili.SystemNotices, Author: "系统维护"}, "系统维护"},
	} {
		if got := notificationTitle(tc.m); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}

type inboxTransport struct{}

func (inboxTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Query().Get("id") != "" {
		return batchResponse("0", `{"items":[{"id":2},{"id":1}]}`), nil
	}
	return batchResponse("0", `{"items":[{"id":2}],"cursor":{"id":2,"time":10}}`), nil
}
func TestMessageCategoryChange(t *testing.T) {
	a, _, post := playbackWithClient(t, bili.NewClientWithTransport(inboxTransport{}))
	a.auth.Set(AuthSnapshot{Status: AuthSignedIn})
	in := a.inbox
	in.unread.Set(bili.Unread{1, 2, 3, 4})
	a.loadMessages(false)
	old := awaitDispatch(t, post)
	in.kind.Set(1)
	a.loadMessages(false)
	old()
	if in.page.Peek() != nil || in.unread.Peek().Total() != 10 {
		t.Fatal("stale message request applied")
	}
	awaitDispatch(t, post)()
	if in.unread.Peek() != (bili.Unread{1, 0, 3, 4}) {
		t.Fatal(in.unread.Peek())
	}
	a.loadMessages(true)
	awaitDispatch(t, post)()
	if p := in.page.Peek(); p.More || len(p.Items) != 2 {
		t.Fatal(p)
	}
}
