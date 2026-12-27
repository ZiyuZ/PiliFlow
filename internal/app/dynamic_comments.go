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
	state.upMID = post.AuthorMID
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
		w.DialogFrame(p, open, "动态评论", 620, 9, func(panel ui.Element, p theme.Palette) {
			window := ui.Current().Size()
			short := func() bool { return window.Get().Height < 510 }
			panel.Style(s.MaxWidth(s.Percent(90)), s.Height(s.Percent(82)), s.MaxHeight(720), s.Padding(18),
				s.When(short, s.Height(s.Percent(94)), s.Padding(12, 16)))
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
			summary := d.post.Author + text
			ui.Text(summary).Style(theme.Body, s.TextColor(p.TextSecondary), s.MaxLines(2), s.Padding(8, 10), s.Background(p.Bg), s.Radius(theme.RadiusSM), s.When(short, s.MaxLines(1), s.Padding(4, 8)))
			a.thread(b).render(p, scroll)
		})
	})
}
