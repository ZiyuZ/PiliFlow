package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type dynamicDiscussion struct {
	post   bili.DynamicPost
	state  *commentState
	cancel context.CancelFunc
}

func (a *App) closeDynamicComments() {
	if d := a.dynamicComments.Peek(); d != nil {
		d.cancel()
		a.dynamicComments.Set(nil)
	}
}

func (a *App) openDynamicComments(post bili.DynamicPost) {
	if a.bili == nil || post.CommentOID <= 0 {
		return
	}
	a.closeDynamicComments()
	ctx, cancel := context.WithCancel(a.session)
	state := newCommentState(ctx, post.CommentOID, post.CommentType)
	a.loadComments(state, commentList{total: int(post.Comments)})
	a.dynamicComments.Set(&dynamicDiscussion{post, state, cancel})
}

func (a *App) dynamicCommentsDialog(p theme.Palette) {
	ui.DynamicOn(a.dynamicComments.Get, func(d *dynamicDiscussion) {
		if d == nil {
			return
		}
		open := ui.NewSignal(true)
		ui.Watch(open.Get, func(v, _ bool) {
			if !v && a.dynamicComments.Peek() == d {
				a.closeDynamicComments()
			}
		})
		ui.Dialog(open, func(panel ui.Element) {
			panel.Label("动态评论").Style(s.Width(620), s.MaxWidth(s.Percent(90)), s.Height(s.Percent(82)), s.MaxHeight(720), s.Radius(theme.RadiusLG), s.Background(p.Surface), s.BorderWidth(1), s.BorderColor(p.Hairline), s.Padding(18), s.Gap(12))
			b := d.state
			scroll := ui.NewScrollState()
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Text("动态评论").Style(theme.SectionTitle)
				ui.Text(func() string { return fmt.Sprint(b.comments.Get().total) }).Style(theme.Caption, theme.Tabular, s.TextColor(p.TextMuted))
				ui.Spacer()
				w.SegmentedControl(p, []string{"最热", "最新"}, func() int { return b.comments.Get().order }, func(i int) {
					if old := b.comments.Peek(); old.order != i {
						scroll.ScrollTo(0, 0)
						a.loadComments(b, commentList{order: i, total: old.total})
					}
				}, 116)
				w.IconButton(w.X, "关闭动态评论", func() { open.Set(false) }, s.Size(28))
			})
			text := strings.TrimSpace(d.post.Text)
			if text == "" && d.post.Video != nil {
				text = d.post.Video.Title
			}
			if text == "" {
				text = d.post.QuoteTitle
			}
			if text != "" {
				text = " · " + text
			}
			ui.Text(d.post.Author+text).Style(theme.Body, s.TextColor(p.TextSecondary), s.MaxLines(2), s.Padding(8, 10), s.Background(p.Bg), s.Radius(theme.RadiusSM))
			a.commentComposer(b, p)
			ui.ScrollView().TrackScroll(scroll).Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.MinHeight(0)).Children(func() {
				ui.DynamicOn(b.comments.Get, func(list *commentList) { a.commentRows(b, list, p) })
			})
		})
	})
}
