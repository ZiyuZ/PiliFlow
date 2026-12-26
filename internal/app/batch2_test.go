package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo/ui"
)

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

type commentStub struct {
	err     error
	liked   bool
	deleted int64
}

func (f *commentStub) LikeCommentByType(_ context.Context, aid int64, typ int, id int64, like bool) error {
	f.liked = like
	return f.err
}
func (f *commentStub) DeleteCommentByType(_ context.Context, aid int64, typ int, id int64) error {
	f.deleted = id
	return f.err
}
func (f *commentStub) FetchCommentRepliesByType(_ context.Context, aid int64, typ int, id int64, page int) ([]bili.Comment, int, bool, error) {
	if aid != 7 || id != 9 {
		return nil, 0, false, errors.New("wrong thread")
	}
	return []bili.Comment{{RPID: int64(10 + page)}}, 2, page < 2, nil
}

func TestBatchCommentActions(t *testing.T) {
	a, b, dispatch := batchPlayback(t)
	c := bili.Comment{RPID: 9, AuthorMID: 42, Likes: 5, ReplyCount: 2, Author: "评论者", Content: "好[赞]", Pinned: true, UpLiked: true}
	b.vod.comments.Set(&commentList{result: result[bili.Comment]{items: []bili.Comment{c}}, total: 1})
	view := ui.NewTester(func() { ui.Column().Children(func() { a.liveDrawer(b, tabs.DrawerTabComments, theme.Resolve(false)) }) }, 500, 800)
	defer view.Close()
	view.Advance(time.Second)
	if _, ok := view.Find("删除"); ok {
		t.Fatal("guest sees delete")
	}
	f := &commentStub{err: errors.New("offline")}
	a.changeComment(f, b.vod.commentState, c, 0, false)
	if !a.loginOpen.Peek() || ownsComment(a.auth.Peek(), c) {
		t.Fatal("guest permissions")
	}
	a.auth.Set(AuthSnapshot{Status: AuthSignedIn, Account: accountInfo{UID: "42"}})
	view.Advance(time.Second)
	input, inputOK := view.Find("发表评论")
	send, sendOK := view.Find("发送")
	order, orderOK := view.Find("评论排序")
	author, authorOK := view.Find("评论者")
	if !inputOK || !sendOK || !orderOK || !authorOK || input.Y != send.Y || input.H != send.H ||
		send.X-input.X-input.W < 7 || order.Y-input.Y-input.H < 20 || author.Y-order.Y-order.H < 10 {
		t.Fatal("comment layout", input, send, order, author)
	}
	for _, label := range []string{"删除", "置顶", "UP 觉得很赞", "展开全部 2 条回复"} {
		if _, ok := view.Find(label); !ok {
			t.Fatal(label)
		}
	}
	if !ownsComment(a.auth.Peek(), c) || ownsComment(a.auth.Peek(), bili.Comment{AuthorMID: 43}) {
		t.Fatal("wrong owner")
	}
	row := func() bili.Comment { return b.vod.comments.Peek().items[0] }
	a.changeComment(f, b.vod.commentState, c, 0, false)
	if !row().Liked || row().Likes != 6 {
		t.Fatal("missing optimistic update")
	}
	awaitDispatch(t, dispatch)()
	if row().Liked || row().Likes != 5 || !f.liked {
		t.Fatal("failed rollback")
	}
	f.err = nil
	for _, like := range []bool{true, false} {
		a.changeComment(f, b.vod.commentState, row(), 0, false)
		awaitDispatch(t, dispatch)()
		if row().Liked != like || f.liked != like {
			t.Fatal("toggle failed")
		}
	}
	for page := 1; page <= 2; page++ {
		a.loadThread(f, b.vod.commentState, row())
		awaitDispatch(t, dispatch)()
		thread := b.vod.threads[9]
		if !thread.expanded || thread.more != (page == 1) || len(row().Replies) != page || row().Replies[page-1].RPID != int64(10+page) {
			t.Fatal("bad page", page)
		}
	}
	a.changeComment(f, b.vod.commentState, row(), 0, true)
	if len(b.vod.comments.Peek().items) != 0 {
		t.Fatal("delete not optimistic")
	}
	awaitDispatch(t, dispatch)()
	if f.deleted != 9 || b.vod.comments.Peek().total != 0 {
		t.Fatal("delete failed")
	}
}

func TestBatchEpisodesDrawer(t *testing.T) {
	a, b, _ := batchPlayback(t)
	b.vod.detail.Peek().Season = &bili.UGCSeason{Title: "测试合集", Sections: []bili.UGCSeasonSection{
		{Title: "上篇", Episodes: []bili.UGCSeasonEpisode{{BVID: "BV1", Title: "第一集"}}},
		{Title: "下篇", Episodes: []bili.UGCSeasonEpisode{{BVID: "BV2", CID: 22, Title: "第二集"}}},
	}}
	b.vod.chapters.Set([]bili.VideoChapter{{Content: "看点一", From: 12.5}})
	view := ui.NewTester(func() { ui.Column().Children(func() { a.liveDrawer(b, tabs.DrawerTabEpisodes, theme.Resolve(false)) }) }, 500, 800)
	defer view.Close()
	view.Advance(time.Second)
	if _, ok := view.Find("合集 · 测试合集"); !ok {
		t.Fatal("missing season")
	}
	for _, label := range []string{"看点一", "全部加入队列", "下篇"} {
		if err := view.Click(label); err != nil {
			t.Fatal(err)
		}
		view.Advance(time.Millisecond * 50)
	}
	if _, ok := view.Find("第二集"); !ok {
		t.Fatal("section switch")
	}
	if q := a.queue.Peek(); len(q) != 2 || q[0].BVID != "BV1" || q[1].CID != 22 || a.queueSource.Peek() != "测试合集" {
		t.Fatal(q)
	}
	if pos := a.ctrl.Position.Peek(); pos != seconds(12.5) {
		t.Fatal(pos)
	}
}
func TestBatchFailover(t *testing.T) {
	a, b, _ := batchPlayback(t)
	b.qn = 120
	b.refreshed = true // Exercise backup and downgrade after same-quality refresh.
	b.videoURLs = []string{"primary", "backup"}
	b.audioURLs = []string{"audio", "audio2"}
	b.qualities = []bili.QualityOption{{QN: 64}, {QN: 120}, {QN: 80, Label: "1080P"}}
	b.stream.Set(&streamInfo{options: b.qualities})
	a.seek(seconds(17))
	loads := 0
	load := func(_ *playback, part int, pos float64, qn int) {
		loads++
		if qn != 80 || pos != 17 {
			t.Fatal(qn, pos)
		}
		b.qn = qn
	}
	a.ctrl.Status.Set(player.Error)
	a.recoverStream(b, load)
	if src := a.ctrl.Source.Peek(); src.PathOrURL != "backup" || src.AudioURL != "" || b.audioIdx != 0 || src.StartAt != seconds(17) || loads != 0 {
		t.Fatal(src)
	}
	a.ctrl.Status.Set(player.Error)
	a.recoverStream(b, load)
	if a.ctrl.Source.Peek().AudioURL != "audio2" {
		t.Fatal("audio backup")
	}
	a.ctrl.Status.Set(player.Error)
	a.recoverStream(b, load)
	a.recoverStream(b, load)
	if loads != 1 || b.stepDowns != 1 {
		t.Fatal("step down count", loads)
	}
}
