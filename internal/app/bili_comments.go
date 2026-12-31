package app

import (
	"context"
	"slices"
	"strconv"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/filter"
	"github.com/egoist/mygo/ui"
)

type commentMode uint8

const (
	commentRead commentMode = iota
	commentSearch
	commentWrite
)

type commentState struct {
	mode                       *ui.Signal[commentMode]
	search, filter, localOrder *ui.Signal[string]
	scroll                     *ui.ScrollState
	focus                      *ui.Signal[int64]
	upMID                      int64
	ctx                        context.Context
	oid                        int64
	typ                        int
	threads                    map[int64]*replyThread
	replyRoot                  int64
	commentPending             bool
	cancelComments             context.CancelFunc
	comments                   *ui.Signal[*commentList]
	comment                    *ui.Signal[string]
	replying                   *ui.Signal[*bili.Comment]
	posting                    *ui.Signal[bool]
}

func newCommentState(ctx context.Context, oid int64, typ int) *commentState {
	return &commentState{ctx: ctx, oid: oid, typ: typ, search: ui.NewSignal(""), filter: ui.NewSignal("全部"), localOrder: ui.NewSignal("默认顺序"), scroll: ui.NewScrollState(), focus: ui.NewSignal(int64(0)),
		mode:     ui.NewSignal(commentRead),
		threads:  make(map[int64]*replyThread),
		comments: ui.NewSignal((*commentList)(nil)),
		comment:  ui.NewSignal(""),
		replying: ui.NewSignal((*bili.Comment)(nil)),
		posting:  ui.NewSignal(false),
	}
}

type commentAPI interface {
	LikeCommentByType(context.Context, int64, int, int64, bool) error
	DeleteCommentByType(context.Context, int64, int, int64) error
	FetchCommentRepliesByType(context.Context, int64, int, int64, int) ([]bili.Comment, int, bool, error)
}
type replyThread struct {
	target                  int64
	page, preview           int
	expanded, more, loading bool
}

func ownsComment(auth AuthSnapshot, c bili.Comment) bool {
	return auth.IsSignedIn() && c.AuthorMID > 0 && strconv.FormatInt(c.AuthorMID, 10) == auth.Account.UID
}

func (b *playback) commentsBusy() bool { return !b.isVOD() || b.vod.commentsBusy() }

func (b *commentState) commentsBusy() bool {
	if b.comments.Peek() == nil || b.commentPending || b.posting.Peek() || b.comments.Peek().loading {
		return true
	}
	for _, t := range b.threads {
		if t.loading {
			return true
		}
	}
	return false
}

// Copy the path to the edited row so the previous list remains a rollback snapshot.
func (a *App) changeComment(api commentAPI, b *commentState, c bili.Comment, root int64, remove bool) {
	if b.comments.Peek() == nil || !a.requireLogin() || remove && !ownsComment(a.auth.Peek(), c) || b.commentsBusy() {
		return
	}
	old := b.comments.Peek()
	next := *old
	next.items = slices.Clone(old.items)
	rows := &next.items
	if root != 0 {
		i := slices.IndexFunc(next.items, func(v bili.Comment) bool { return v.RPID == root })
		if i < 0 {
			return
		}
		r := &next.items[i]
		r.Replies = slices.Clone(r.Replies)
		rows = &r.Replies
		if remove {
			r.ReplyCount = max(0, r.ReplyCount-1)
		}
	}
	i := slices.IndexFunc(*rows, func(v bili.Comment) bool { return v.RPID == c.RPID })
	if i < 0 {
		return
	}
	if remove {
		*rows = slices.Delete(*rows, i, i+1)
		next.total = max(0, next.total-1)
	} else {
		v := &(*rows)[i]
		v.Liked = !c.Liked
		if v.Liked {
			v.Likes++
		} else {
			v.Likes = max(0, v.Likes-1)
		}
	}
	b.commentPending = true
	b.comments.Set(&next)
	oid, typ := b.oid, b.typ
	fetchPlayback(a, b.ctx, func(ctx context.Context) (struct{}, error) {
		if remove {
			return struct{}{}, api.DeleteCommentByType(ctx, oid, typ, c.RPID)
		}
		return struct{}{}, api.LikeCommentByType(ctx, oid, typ, c.RPID, !c.Liked)
	}, func(_ struct{}, err error) {
		b.commentPending = false
		if err != nil {
			b.comments.Set(old)
			a.writeError(err)
			return
		}
		if remove {
			delete(b.threads, c.RPID)
			if target := b.replying.Peek(); target != nil && (target.RPID == c.RPID || b.replyRoot == c.RPID) {
				b.replying.Set(nil)
			}
			a.toast("评论已删除")
		}
	})
}

func (a *App) loadThread(api commentAPI, b *commentState, c bili.Comment) {
	if b.commentsBusy() {
		return
	}
	t := b.threads[c.RPID]
	if t == nil {
		t = &replyThread{preview: len(c.Replies), more: true}
		b.threads[c.RPID] = t
	}
	t.expanded = true
	old := *b.comments.Peek()
	t.loading = true
	b.comments.Set(&old)
	page := t.page + 1
	type replies struct {
		rows  []bili.Comment
		total int
		more  bool
	}
	oid, typ := b.oid, b.typ
	fetchPlayback(a, b.ctx, func(ctx context.Context) (replies, error) {
		rows, total, more, err := api.FetchCommentRepliesByType(ctx, oid, typ, c.RPID, page)
		return replies{rows, total, more}, err
	}, func(r replies, err error) {
		if b.threads[c.RPID] != t {
			return
		}
		t.loading = false
		next := *b.comments.Peek()
		if err != nil {
			a.toast("回复加载失败 · " + friendlyError(err))
		} else {
			t.page, t.more = page, r.more
			next.items = slices.Clone(next.items)
			for i := range next.items {
				v := &next.items[i]
				if v.RPID != c.RPID {
					continue
				}
				v.ReplyCount = r.total
				if page == 1 {
					v.Replies = r.rows
				} else {
					v.Replies = mergePage(v.Replies, r.rows, commentKey)
				}
			}
		}
		b.comments.Set(&next)
		if t.target != 0 {
			if !focusComment(b, commentTarget{id: t.target}) {
				b.focus.Set(c.RPID)
			}
			t.target = 0
		}
	})
}

func blockedComment(engine *filter.Engine, c bili.Comment) bool {
	return engine.MatchComment(filter.CommentInput{Author: c.Author, AuthorMID: c.AuthorMID, AuthorLevel: c.AuthorLevel, Content: c.Content, HasPictures: len(c.Pictures) > 0})
}

func (a *App) loadComments(b *commentState, list commentList) {
	if old := b.comments.Peek(); old != nil && b.commentsBusy() && !(old.loading && (old.order != list.order || list.target.id != 0)) {
		return
	}
	if list.next.Empty() {
		clear(b.threads)
	}
	if b.cancelComments != nil {
		b.cancelComments()
	}
	ctx, cancel := context.WithCancel(b.ctx)
	b.cancelComments = cancel
	list.loading = true
	list.err = nil
	b.comments.Set(&list)
	client, oid, typ := a.bili, b.oid, b.typ
	fetchPlayback(a, ctx, func(ctx context.Context) (commentList, error) {
		rows, total, next, err := client.FetchCommentsByType(ctx, oid, typ, list.order == 0, list.next, list.target.id)
		out := list
		if err == nil {
			out.items = mergePage(list.items, rows, commentKey)
			out.next, out.total = next, total
		}
		return out, err
	}, func(out commentList, err error) {
		out.loading = false
		out.err = err
		target := out.target
		if err == nil {
			out.target = commentTarget{}
		}
		b.comments.Set(&out)
		if err == nil && target.id != 0 && !focusComment(b, target) {
			for _, c := range out.items {
				if c.RPID == target.root && c.ReplyCount > len(c.Replies) {
					a.loadThread(a.bili, b, c)
					if t := b.threads[c.RPID]; t != nil {
						t.target = target.id
					}
					return
				}
			}
			if live := a.live.Peek(); live.isVOD() && live.vod.commentState == b {
				a.toast("未找到这条评论，已打开评论区")
			}
		}
	})
}

// Pinned and ranked comments can overlap both within and across pages.
func commentKey(c bili.Comment) (int64, bool) { return c.RPID, true }

type commentTarget struct{ root, id int64 }

func (a *App) openVideoComments(p *playback) {
	if p.vod.comments.Peek() != nil && a.pendingComment[p.id].id == 0 {
		return
	}
	b := p.vod.commentState
	target := a.pendingComment[p.id]
	delete(a.pendingComment, p.id)
	if target.id != 0 {
		b.filter.Set("全部")
		b.mode.Set(commentRead)
		b.search.Set("")
		b.focus.Set(0)
		if focusComment(b, target) {
			return
		}
	}
	a.loadComments(b, commentList{target: target})
}
func focusComment(b *commentState, target commentTarget) bool {
	list := b.comments.Peek()
	if list == nil {
		return false
	}
	for _, c := range list.items {
		if c.RPID == target.id {
			b.focus.Set(c.RPID)
			return true
		}
		if slices.ContainsFunc(c.Replies, func(r bili.Comment) bool { return r.RPID == target.id }) {
			if t := b.threads[c.RPID]; t != nil && !t.expanded {
				t.expanded = true
				next := *list
				b.comments.Set(&next)
			}
			b.focus.Set(target.id)
			return true
		}
	}
	if target.root != 0 && slices.ContainsFunc(list.items, func(c bili.Comment) bool { return c.RPID == target.root }) {
		b.focus.Set(target.root)
		return target.root == target.id
	}
	return false
}
