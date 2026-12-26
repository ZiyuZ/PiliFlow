package app

import (
	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/egoist/mygo/ui"
	"net/http"
	"sync/atomic"
	"testing"
)

type failedLike struct{ calls atomic.Int32 }

func (tr *failedLike) RoundTrip(r *http.Request) (*http.Response, error) {
	tr.calls.Add(1)
	return batchResponse("-400", "{}"), nil
}
func TestDynamicLikeRollback(t *testing.T) {
	tr := new(failedLike)
	c := bili.NewClientWithTransport(tr)
	a, _, post := playbackWithClient(t, c)
	c.SetCookies(bili.AuthCookies{SESSDATA: "s", BiliJCT: "x"})
	sig := ui.NewSignal(likeState{count: 3})
	a.social.likes["1"] = sig
	a.auth.Set(AuthSnapshot{Status: AuthSignedIn})
	a.toggleDynamicLike("1", sig)
	a.toggleDynamicLike("1", sig)
	if v := sig.Peek(); !v.on || !v.busy || v.count != 4 {
		t.Fatal(v)
	}
	awaitDispatch(t, post)()
	if sig.Peek() != (likeState{count: 3}) || tr.calls.Load() != 1 {
		t.Fatal(sig.Peek(), tr.calls.Load())
	}
}
