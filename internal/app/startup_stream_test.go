package app

import (
	"net/http"
	"testing"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
)

type startupTransport struct {
	resumeTransport
	started, tags chan struct{}
}

func (tr *startupTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	switch r.URL.Path {
	case "/x/web-interface/view":
		select {
		case <-tr.started:
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
		return batchResponse("0", `{"aid":7,"bvid":"BV1","cid":12,"duration":60}`), nil
	case "/x/tag/archive/tags":
		select {
		case <-tr.tags:
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
		return batchResponse("0", `[{"tag_name":"abc"}]`), nil
	case "/x/player/wbi/playurl":
		res, err := tr.resumeTransport.RoundTrip(r)
		if tr.plays.Load() == 1 {
			close(tr.started)
		}
		return res, err
	}
	return tr.resumeTransport.RoundTrip(r)
}

func TestParallelStreamBeforeTags(t *testing.T) {
	for _, tc := range []struct {
		cid      int64
		requests int32
	}{{12, 1}, {13, 2}} {
		tr := &startupTransport{started: make(chan struct{}), tags: make(chan struct{})}
		client := bili.NewClientWithTransport(tr)
		client.SetCookies(bili.AuthCookies{Buvid3: "3", Buvid4: "4", BNut: "1"})
		a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
		dispatch := make(chan func(), 32)
		a.SetBili(client, func(f func()) { dispatch <- f })
		t.Cleanup(func() { a.stopSession(); a.ctrl.Close() })
		v := tabs.VideoSnapshot{ID: "BV1", BVID: "BV1", CID: tc.cid}
		id := a.tabs.OpenVideo(v, false)
		a.tabs.Activate(id)
		a.tabs.SetPlaying(id)
		a.startPlayback(id, v)
		b := a.live.Peek()
		for b.stream.Peek() == nil {
			awaitDispatch(t, dispatch)()
		}
		if b.stream.Peek().err != nil || tr.plays.Load() != tc.requests || a.video(id).CID != 12 {
			t.Fatal(b.stream.Peek(), tr.plays.Load(), a.video(id))
		}
		close(tr.tags)
		for len(b.vod.tags.Peek()) == 0 {
			awaitDispatch(t, dispatch)()
		}
	}
}
