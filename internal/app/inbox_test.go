package app

import (
	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"net/http"
	"testing"
)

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
