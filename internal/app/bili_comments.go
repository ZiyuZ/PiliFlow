package app

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/filter"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/netimage"
)

type commentState struct {
	ctx            context.Context
	oid            int64
	typ            int
	threads        map[int64]*replyThread
	replyRoot      int64
	commentPending bool
	cancelComments context.CancelFunc
	comments       *ui.Signal[*commentList]
	comment        *ui.Signal[string]
	replying       *ui.Signal[*bili.Comment]
	posting        *ui.Signal[bool]
}

func newCommentState(ctx context.Context, oid int64, typ int) *commentState {
	return &commentState{ctx: ctx, oid: oid, typ: typ,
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
	fetchPlayback(a, b.ctx, func(ctx context.Context) (struct{}, error) {
		if remove {
			return struct{}{}, api.DeleteCommentByType(ctx, b.oid, b.typ, c.RPID)
		}
		return struct{}{}, api.LikeCommentByType(ctx, b.oid, b.typ, c.RPID, !c.Liked)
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
	fetchPlayback(a, b.ctx, func(ctx context.Context) (replies, error) {
		rows, total, more, err := api.FetchCommentRepliesByType(ctx, b.oid, b.typ, c.RPID, page)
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
					v.Replies = append(slices.Clip(v.Replies), r.rows...)
				}
			}
		}
		b.comments.Set(&next)
	})
}

func (a *App) commentContent(c bili.Comment, p theme.Palette) {
	type piece struct{ text, url string }
	var parts []piece
	rest := c.Content
	for len(c.Emotes) > 0 {
		start, url, key := len(rest), "", ""
		for emote, image := range c.Emotes {
			if i := strings.Index(rest, emote); emote != "" && i >= 0 && i < start {
				start, url, key = i, image, emote
			}
		}
		if key == "" {
			break
		}
		parts = append(parts, piece{rest[:start], url})
		rest = rest[start+len(key):]
	}
	if len(parts) == 0 {
		ui.Text(c.Content).Style(theme.Body, s.LineHeight(1.5))
	} else {
		ui.Row().Style(s.Wrap(true), s.Align(s.Center), s.Gap(2)).Children(func() {
			for _, part := range parts {
				if part.text != "" {
					ui.Text(part.text).Style(theme.Body)
				}
				ui.Box().Style(s.Size(20)).Children(func() { w.RemoteImage(part.url, 64) })
			}
			if rest != "" {
				ui.Text(rest).Style(theme.Body)
			}
		})
	}
	if len(c.Pictures) > 0 {
		cols := min(3, len(c.Pictures))
		if len(c.Pictures) == 4 {
			cols = 2
		}
		ui.Box().Style(s.Width(s.Fill), s.MaxWidth(312), s.Columns(s.Repeat(cols, s.Fr(1))), s.Gap(5)).Children(func() {
			for i, pic := range c.Pictures {
				size := s.Of(s.Width(s.Fill), s.Height(96))
				if cols == 1 {
					size = s.Of(s.Width(s.Fill), s.MaxWidth(260), s.Height(168))
				}
				ui.Box().Label(fmt.Sprintf("查看评论图片 %d", i+1)).Style(size, s.Background(p.Bg), s.BorderWidth(1), s.BorderColor(p.Hairline), s.Radius(theme.RadiusSM), s.Overflow(s.Clip), s.Cursor(s.CursorPointer)).OnClick(func() { a.openLightbox(c.Pictures, i) }).Children(func() { w.RemoteImageContain(fullImageURL(pic), 480) })
			}
		})
	}
}

type lightboxState struct {
	pics  []string
	index int
}

func fullImageURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	} else if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	u.Scheme = "https"
	u.Path, _, _ = strings.Cut(u.Path, "@")
	return u.String()
}

func (a *App) openLightbox(pics []string, index int) {
	if index >= 0 && index < len(pics) {
		a.imageLightbox.Set(lightboxState{pics, index})
	}
}

func (a *App) lightboxDialog(p theme.Palette) {
	open := ui.NewSignal(len(a.imageLightbox.Peek().pics) > 0)
	ui.Watch(func() bool { return len(a.imageLightbox.Get().pics) > 0 }, func(v, _ bool) { open.Set(v) })
	ui.Watch(open.Get, func(v, _ bool) {
		if !v {
			a.imageLightbox.Set(lightboxState{})
		}
	})
	ui.Dialog(open, func(panel ui.Element) {
		panel.Label("图片预览").Style(s.Width(s.Percent(86)), s.MaxWidth(1120), s.Height(s.Percent(84)), s.MaxHeight(780), s.Padding(14), s.Gap(10), s.Radius(theme.RadiusLG), s.Background(p.Surface))
		n := len(a.imageLightbox.Peek().pics)
		step := func(delta int) func() {
			return func() { v := a.imageLightbox.Peek(); v.index = (v.index + n + delta) % n; a.imageLightbox.Set(v) }
		}
		current := func() string {
			v := a.imageLightbox.Get()
			if len(v.pics) == 0 {
				return ""
			}
			return fullImageURL(v.pics[v.index])
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text("图片预览").Style(theme.SectionTitle)
			if n > 1 {
				ui.Text(func() string { return fmt.Sprintf("%d / %d", a.imageLightbox.Get().index+1, n) }).Style(theme.Caption, theme.Tabular)
				w.IconButton(w.ChevronLeft, "上一张", step(-1))
				w.IconButton(w.ChevronRight, "下一张", step(1))
				ui.Shortcut(0, ui.KeyLeft, step(-1))
				ui.Shortcut(0, ui.KeyRight, step(1))
			}
			ui.Spacer()
			ui.Button("保存原图").Disabled(a.savingImage.Get).OnClick(func() { a.saveOriginal(current()) })
			w.IconButton(w.ExternalLink, "浏览器打开原图", func() {
				if raw := current(); raw != "" {
					if err := mygo.Shell.OpenExternal(raw); err != nil {
						a.toast("无法打开浏览器")
					}
				}
			})
			w.IconButton(w.X, "关闭图片", func() { open.Set(false) })
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.MinHeight(0), s.Align(s.Center), s.Justify(s.Center), s.Overflow(s.Clip)).Children(func() {
			ui.DynamicOn(current, func(raw string) {
				if raw != "" {
					netimage.Image(raw, netimage.Options{Fit: ui.Contain, MaxSide: 0}).Style(s.Size(s.Fill))
				}
			})
		})
	})
}

func (a *App) commentRow(b *commentState, c bili.Comment, root int64, p theme.Palette) {
	ui.Show(func() bool { return !a.blockedComment(c) }, func() { a.visibleComment(b, c, root, p) })
}

func (a *App) blockedComment(c bili.Comment) bool {
	return a.filterEngine().MatchComment(filter.CommentInput{Author: c.Author, AuthorMID: c.AuthorMID, AuthorLevel: c.AuthorLevel, Content: c.Content, HasPictures: len(c.Pictures) > 0})
}

func (a *App) visibleComment(b *commentState, c bili.Comment, root int64, p theme.Palette) {
	row := s.Of(s.Padding(10, 2), s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.Hairline))
	if root != 0 {
		row = s.Of(s.Padding(4, 0))
	}
	author := func() {
		if d := a.dynamicComments.Peek(); c.AuthorMID > 0 && d != nil && d.state == b && !a.cfg.Peek().Navigation.OpenUserInBackground {
			a.closeDynamicComments()
		}
		a.openUser(c.AuthorMID, c.Author, c.AuthorFace)
	}
	ui.Row().PopoverMenu(func(m *ui.Menu) {
		styleMenu(m)
		m.Item("复制评论内容").OnClick(func() { mygo.Clipboard.WriteText(c.Content) })
		if c.AuthorMID > 0 {
			m.Item("查看主页").OnClick(author)
			m.Item("屏蔽该评论用户").OnClick(func() { a.blockCommentUser(c.AuthorMID, c.Author) })
		}
	}).Style(s.Align(s.Start), s.Gap(8), row).Children(func() {
		ui.Box().Style(s.Cursor(s.CursorPointer)).OnClick(author).Children(func() { face(c.AuthorFace, c.Author, p) })
		ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
			ui.Row().Style(s.Gap(5), s.Wrap(true)).Children(func() {
				ui.Text(c.Author).Style(theme.Body, s.FontWeight(600), s.Cursor(s.CursorPointer), s.Hover(s.TextColor(p.Accent))).OnClick(author)
				badge := func(label string) {
					ui.Text(label).Style(theme.Micro, s.TextColor(p.Accent), s.Background(p.AccentSoft), s.Padding(2, 5), s.Radius(8))
				}
				if c.Pinned {
					badge("置顶")
				}
				if c.UpLiked {
					badge("UP 觉得很赞")
				}
			})
			ui.Text(time.Unix(c.TimeUnix, 0).Format("2006-01-02 15:04")).Style(theme.Micro, s.TextColor(p.TextMuted))
			a.commentContent(c, p)
			ui.Row().Style(s.Gap(10), s.Wrap(true)).Children(func() {
				style := s.Of(theme.Caption, s.Cursor(s.CursorPointer), s.TextColor(p.TextMuted), s.Hover(s.TextColor(p.Accent)))
				actionButton(ui.ButtonBase(), w.ThumbsUp, countLabel(c.Likes)).Style(style, s.When(func() bool { return c.Liked }, s.TextColor(p.Accent))).OnClick(func() { a.changeComment(a.bili, b, c, root, false) })
				ui.Text("回复").Style(style).OnClick(func() {
					if a.requireLogin() {
						b.replyRoot = root
						if root == 0 {
							b.replyRoot = c.RPID
						}
						b.replying.Set(&c)
					}
				})
				ui.Show(func() bool { return ownsComment(a.auth.Get(), c) }, func() {
					ui.Text("删除").Style(style, s.TextColor(p.Danger)).OnClick(func() { a.changeComment(a.bili, b, c, root, true) })
				})
			})
			if root != 0 {
				return
			}
			thread := b.threads[c.RPID]
			rows := c.Replies
			if thread != nil && !thread.expanded {
				rows = rows[:min(len(rows), thread.preview)]
			}
			ui.Dynamic(func() {
				visible := make([]bili.Comment, 0, len(rows))
				for _, r := range rows {
					if !a.blockedComment(r) {
						visible = append(visible, r)
					}
				}
				if len(visible) == 0 {
					return
				}
				ui.Column().Style(s.Width(s.Fill), s.Padding(6, 10), s.Radius(theme.RadiusSM), s.Background(p.Bg), s.BorderWidth(0, 0, 0, 2), s.BorderColor(p.HairlineStrong)).Children(func() {
					for _, reply := range visible {
						a.visibleComment(b, reply, c.RPID, p)
					}
				})
			})
			link := func(label string, click func()) {
				ui.Text(label).Style(theme.Caption, s.TextColor(p.Accent), s.Cursor(s.CursorPointer)).OnClick(click)
			}
			if thread != nil && thread.expanded {
				if thread.loading {
					ui.Text("正在加载回复…").Style(theme.Caption)
				} else if thread.more {
					link("加载更多回复", func() { a.loadThread(a.bili, b, c) })
				}
				link("收起回复", func() { thread.expanded = false; next := *b.comments.Peek(); b.comments.Set(&next) })
			} else if c.ReplyCount > 0 {
				link(fmt.Sprintf("展开全部 %d 条回复", c.ReplyCount), func() {
					if thread != nil && thread.page > 0 {
						thread.expanded = true
						next := *b.comments.Peek()
						b.comments.Set(&next)
						return
					}
					a.loadThread(a.bili, b, c)
				})
			}
		})
	})
}

func (a *App) loadComments(b *commentState, list commentList) {
	if old := b.comments.Peek(); old != nil && b.commentsBusy() && !(old.loading && old.order != list.order) {
		return
	}
	if list.next == 0 {
		clear(b.threads)
		b.replying.Set(nil)
	}
	if b.cancelComments != nil {
		b.cancelComments()
	}
	ctx, cancel := context.WithCancel(b.ctx)
	b.cancelComments = cancel
	list.loading = true
	list.err = nil
	b.comments.Set(&list)
	client, hot, cursor := a.bili, list.order == 0, list.next
	fetchPlayback(a, ctx, func(ctx context.Context) (commentList, error) {
		rows, total, next, err := client.FetchCommentsByType(ctx, b.oid, b.typ, hot, cursor)
		out := list
		if err == nil {
			out.items = append(out.items[:len(out.items):len(out.items)], rows...)
			out.next, out.total = next, total
		}
		return out, err
	}, func(out commentList, err error) {
		out.loading = false
		out.err = err
		b.comments.Set(&out)
	})
}

func (a *App) commentRows(b *commentState, list *commentList, p theme.Palette) {
	for _, c := range list.items {
		a.commentRow(b, c, 0, p)
	}
	switch {
	case list.loading:
		w.CommentSkeleton(p)
	case list.err != nil || list.next != 0:
		icon, label := w.ChevronDown, "加载更多"
		if list.err != nil {
			icon, label = w.RefreshCw, "评论加载失败，重试"
		}
		actionButton(ui.ButtonBase(), icon, label).Style(s.Padding(7, 10), s.Cursor(s.CursorPointer), s.TextColor(p.Accent)).OnClick(func() { a.loadComments(b, *list) })
	case len(list.items) == 0:
		ui.Text("暂无评论").Style(theme.Caption, s.TextColor(p.TextMuted))
	}
}

func (a *App) saveOriginal(raw string) {
	if a.savingImage.Peek() || raw == "" {
		return
	}
	u, err := url.Parse(raw)
	if err != nil {
		return
	}
	name := filepath.Base(u.Path)
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	switch ext {
	case "jpg", "jpeg", "png", "webp", "gif", "avif", "bmp":
	default:
		name, ext = "image.jpg", "jpg"
	}
	a.savingImage.Set(true)
	dest, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: "保存原图", DefaultPath: name, Filters: []mygo.FileFilter{{Name: "图片", Extensions: []string{ext}}}})
	if err != nil || dest == "" {
		a.savingImage.Set(false)
		if err != nil {
			a.toast("无法打开保存窗口")
		}
		return
	}
	go func() {
		err := downloadOriginal(raw, dest)
		a.post(func() {
			a.savingImage.Set(false)
			if err != nil {
				a.toast("保存失败 · " + friendlyError(err))
				return
			}
			a.toast("已保存原图")
		})
	}()
}

func downloadOriginal(raw, dest string) error {
	req, err := http.NewRequest(http.MethodGet, raw, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Referer", "https://www.bilibili.com/")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36")
	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/") {
		return fmt.Errorf("无法获取图片 (%s)", resp.Status)
	}
	const limit = 50 << 20
	f, err := os.CreateTemp(filepath.Dir(dest), ".piliflow-image-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	n, err := io.Copy(f, io.LimitReader(resp.Body, limit+1))
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if n > limit || n == 0 {
		return fmt.Errorf("图片为空或超过 50 MiB")
	}
	return os.Rename(f.Name(), dest)
}
