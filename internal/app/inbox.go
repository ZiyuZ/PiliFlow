package app

import (
	"context"
	"fmt"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type inboxState struct {
	kind       *ui.Signal[int]
	unread     *ui.Signal[bili.Unread]
	page       *ui.Signal[*bili.MessagePage]
	loading    *ui.Signal[bool]
	problem    *ui.Signal[string]
	poll, read uint64
	cancel     context.CancelFunc
}

func newInbox() *inboxState {
	return &inboxState{kind: ui.NewSignal(0), unread: ui.NewSignal(bili.Unread{}), page: ui.NewSignal((*bili.MessagePage)(nil)), loading: ui.NewSignal(false), problem: ui.NewSignal("")}
}
func (in *inboxState) stop() {
	if in.cancel != nil {
		in.cancel()
		in.cancel = nil
	}
	in.loading.Set(false)
}
func (in *inboxState) reset() {
	in.stop()
	in.poll++
	in.read++
	in.unread.Set(bili.Unread{})
	in.page.Set(nil)
	in.kind.Set(0)
	in.problem.Set("")
}
func (a *App) pollMessages(ctx context.Context) {
	if ctx == nil || ctx.Err() != nil || a.bili == nil || !a.auth.Peek().IsSignedIn() {
		return
	}
	in := a.inbox
	in.poll++
	ticket := in.poll
	fetchPlayback(a, ctx, a.bili.UnreadMessages, func(n bili.Unread, err error) {
		if ticket != in.poll || !a.auth.Peek().IsSignedIn() {
			return
		}
		if err != nil {
			a.expireAuth(err)
			return
		}
		in.unread.Set(n)
	})
}
func (a *App) loadMessages(more bool) {
	in := a.inbox
	if a.bili == nil || !a.auth.Peek().IsSignedIn() {
		return
	}
	kind := bili.MessageKind(in.kind.Peek())
	var base *bili.MessagePage
	var cursor bili.MessageCursor
	if more {
		base = in.page.Peek()
		if base == nil || !base.More || in.loading.Peek() {
			return
		}
		cursor = base.Next
	} else {
		in.page.Set(nil)
	}
	in.stop()
	ctx, cancel := context.WithCancel(a.session)
	in.cancel = cancel
	in.problem.Set("")
	in.loading.Set(true)
	client := a.bili
	fetchPlayback(a, ctx, func(ctx context.Context) (bili.MessagePage, error) {
		page, err := client.Messages(ctx, kind, cursor)
		if err != nil || base == nil {
			return page, err
		}
		page.Items = mergePage(base.Items, page.Items, func(m bili.Message) (int64, bool) { return m.ID, true })
		return page, nil
	}, func(page bili.MessagePage, err error) {
		in.stop()
		if err != nil {
			if !a.expireAuth(err) {
				in.problem.Set(friendlyError(err))
			}
			return
		}
		in.page.Set(&page)
		if more {
			return
		}
		n := in.unread.Peek()
		previous := n[kind]
		n[kind] = 0
		in.poll++
		in.unread.Set(n)
		if kind != bili.SystemNotices || page.ReadCursor <= 0 || previous <= 0 {
			return
		}
		in.read++
		gen := in.read
		fetchPlayback(a, a.session, func(ctx context.Context) (bool, error) { return true, client.MarkSystemRead(ctx, page.ReadCursor) }, func(_ bool, err error) {
			if err != nil && gen == in.read && a.auth.Peek().IsSignedIn() {
				current := in.unread.Peek()
				current[kind] = max(current[kind], previous)
				in.unread.Set(current)
				a.writeError(err)
			}
		})
	})
}
func (a *App) messageCenter(p theme.Palette, scroll *ui.ScrollState) {
	in := a.inbox
	if a.bili == nil {
		w.StateCard(p, w.Bell, "暂无消息", "", "", nil)
		return
	}
	ui.OnCleanup(in.stop)
	ui.Watch(scroll.Y, func(y, prev float32) {
		if y > prev && scroll.MaxY()-y <= 180 && in.problem.Peek() == "" {
			a.loadMessages(true)
		}
	})
	ui.OnCleanup(ui.Current().After(0, func() { a.loadMessages(false) }))
	refresh := func() { scroll.ScrollTo(0, 0); a.loadMessages(false) }
	ui.Column().Style(s.Size(s.Fill), s.PaddingTop(theme.PagePadY), s.Gap(16)).Children(func() {
		ui.Row().Style(a.feedContent(), s.Align(s.Center), s.Gap(14)).Children(func() {
			ui.Text("消息").Style(theme.PageTitle, s.NoShrink(true), s.TextColor(p.Text), s.AlignSelf(s.Baseline))
			w.FilterStrip(p, a.filterScroll(tabs.SectionMessages), "消息分类", func(add w.FilterButton) {
				for i, name := range messageKinds {
					add(name, func() bool { return in.kind.Get() == i }, func() { in.kind.Set(i); refresh() }, func() {
						ui.DynamicOn(func() int { return in.unread.Get()[i] }, func(n int) {
							if n > 0 {
								w.Badge(p, fmt.Sprint(n))
							}
						})
					})
				}
			}).Style(s.Width(0), s.Grow(1), s.AlignSelf(s.Baseline))
			a.topButton(p, scroll)
			w.IconButton(w.RefreshCw, "刷新消息", refresh)
		})
		ui.Column().Style(s.Width(s.Fill), s.Height(0), s.Grow(1)).Children(func() {
			ui.DynamicOn(func() bool { return in.page.Get() != nil && len(in.page.Get().Items) > 0 }, func(has bool) {
				if !has {
					ui.Dynamic(func() {
						switch {
						case in.loading.Get():
							ui.Column().Label("正在加载消息").Style(a.feedContent(), s.Gap(theme.CardGap), s.Overflow(s.Clip)).Children(func() {
								for range 5 {
									ui.Box().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(16), s.Radius(theme.RadiusMD), s.Background(p.Surface)).Children(func() { w.CommentSkeleton(p) })
								}
							})
						case in.problem.Get() != "":
							w.StateCard(p, w.Bell, "消息加载失败", in.problem.Get(), "重试", refresh)
						case in.page.Get() != nil && in.page.Get().More:
							w.PageFooter(p, false, false, func() { a.loadMessages(true) })
						default:
							w.StateCard(p, w.Bell, "暂无消息", "收到新消息后会显示在这里", "", nil)
						}
					})
					return
				}
				layout := w.GridLayout{Scroll: scroll, Content: a.feedContent(), Estimate: 120, Footer: func() {
					ui.Dynamic(func() {
						if page := in.page.Get(); page != nil && page.More {
							w.PageFooter(p, in.loading.Get(), in.problem.Get() != "", func() { a.loadMessages(true) })
						}
					})
				}}
				w.VirtualGrid(layout, func() int { return 1 }, func() []bili.Message {
					if page := in.page.Get(); page != nil {
						return page.Items
					}
					return nil
				}, func(m bili.Message) int64 { return m.ID }, func(m bili.Message) { a.notification(p, m) })
			})
		})
	})
}
func notificationTitle(m bili.Message) string {
	if m.Kind == bili.SystemNotices {
		return m.Author
	}
	name := m.Author
	if name == "" {
		name = "用户"
	}
	switch m.Kind {
	case bili.ReceivedLikes:
		shown := 1
		if m.SecondAuthor != "" {
			name += "、" + m.SecondAuthor
			shown++
		}
		if m.Count > shown {
			name += fmt.Sprintf(" 等 %d 人", m.Count)
		}
		if m.Business != "" {
			return name + " 赞了你的" + m.Business
		}
		return name + " 给你点了赞"
	case bili.Mentions:
		if m.Business != "" {
			return name + " 在" + m.Business + "中提到了你"
		}
		return name + " 提到了你"
	default:
		if m.Business == "" {
			return name + " 回复了你"
		}
		if m.Business == "评论" || m.Business == "回复" {
			return name + " 回复了你的" + m.Business
		}
		return name + " 评论了你的" + m.Business
	}
}

func (a *App) notification(p theme.Palette, m bili.Message) {
	when := m.Date
	if m.Time > 0 {
		when = time.Unix(m.Time, 0).Format("2006-01-02 15:04")
	}
	title := notificationTitle(m)
	ui.Row().Style(s.Width(s.Fill), s.Gap(14), s.Padding(16), s.Background(p.Surface), s.Radius(theme.RadiusMD), theme.CardShadow).Children(func() {
		avatar := ui.Box()
		if m.MID > 0 {
			avatar.Label("查看 " + m.Author + " 的空间").OnClick(func() { a.openUser(m.MID, m.Author, m.Avatar) }).Style(s.Cursor(s.CursorPointer))
		}
		avatar.Children(func() { w.Avatar(p, m.Avatar, m.Author, 42) })
		body := ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(7))
		if m.Target != (bili.LinkTarget{}) || m.MID > 0 {
			body.Label("打开消息 " + fmt.Sprint(m.ID)).Group().Style(s.Cursor(s.CursorPointer)).OnClick(func() {
				dest := m.Target
				if dest == (bili.LinkTarget{}) {
					a.openUser(m.MID, m.Author, m.Avatar)
					return
				}
				a.openTarget(dest)
				if dest.AID != 0 || dest.BVID != "" {
					id := a.tabs.ActiveID.Peek()
					tab := tabs.DrawerTabComments
					if m.CommentID > 0 && m.Business != "弹幕" {
						a.pendingComment[id] = commentTarget{m.CommentRoot, m.CommentID}
						if b := a.live.Peek(); b.isVOD() && b.id == id && b.vod.oid > 0 {
							a.openVideoComments(b)
						}
					}
					if m.Business == "弹幕" {
						tab = tabs.DrawerTabDanmaku
					}
					a.tabs.UpdateVideo(id, func(v *tabs.VideoSnapshot) { v.DrawerOpen = true; v.DrawerTab = tab })
				}
			})
		}
		body.Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				ui.Text(title).TooltipTruncated().Style(theme.HoverMotion(), s.GroupHover(s.TextColor(p.AccentText)), theme.CardTitle, s.Width(0), s.Grow(1), s.MinWidth(0), s.MaxLines(2))
				ui.Text(when).Style(theme.Caption, s.NoShrink(true), s.TextColor(p.TextMuted))
			})
			if m.Body != "" {
				ui.Text(m.Body).Style(theme.Body, s.Width(s.Fill), s.LineHeight(1.45))
			}
			if m.Context != "" {
				ui.Text(m.Context).Style(theme.Caption, s.Width(s.Fill), s.MaxLines(3), s.TextColor(p.TextSecondary), s.Padding(8), s.Background(p.Bg), s.Radius(theme.RadiusSM))
			}
		})
	})
}
