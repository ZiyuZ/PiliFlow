package app

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
)

func (a *App) AttachSessionPersistence(path, startupPage string) func() {
	snap, path, notice := store.LoadForStartup(path, store.LoadSession)
	a.SetStartupNotices(notice)
	return a.AttachLoadedSession(path, startupPage, snap, nil)
}

func batchResponse(code, data string) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"code":` + code + `,"data":` + data + `}`))}
}

func batchPlayback(t *testing.T) (*App, *playback, chan func()) {
	return playbackWithClient(t, bili.NewClient())
}

func playbackWithClient(t *testing.T, client *bili.Client) (*App, *playback, chan func()) {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	dispatch := make(chan func(), 4)
	a.SetBili(client, func(fn func()) { dispatch <- fn })
	ctx, cancel := context.WithCancel(a.session)
	b := newPlayback(ctx, cancel, a.tabs.OpenVideo(tabs.VideoSnapshot{ID: "BV1", BVID: "BV1"}, false))
	b.vod.oid = 7
	b.vod.detail.Set(&bili.VideoDetail{VideoItem: bili.VideoItem{AID: 7, BVID: "BV1"}})
	a.live.Set(b)
	t.Cleanup(func() { cancel(); a.stopSession(); a.ctrl.Close() })
	if err := a.ctrl.Load(player.MediaSource{ID: "BV1", PathOrURL: "primary", Duration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	return a, b, dispatch
}

func awaitDispatch(t *testing.T, dispatch <-chan func()) func() {
	t.Helper()
	select {
	case fn := <-dispatch:
		return fn
	case <-time.After(3 * time.Second):
		t.Fatal("missing dispatch")
		return nil
	}
}
