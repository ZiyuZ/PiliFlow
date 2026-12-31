package app

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) commentComposer(b *commentState, p theme.Palette) {
	ui.DynamicOn(a.auth.Get, func(auth AuthSnapshot) {
		if !auth.IsSignedIn() {
			ui.Button("登录后发表评论").OnClick(func() { a.loginOpen.Set(true) })
			return
		}
		ui.DynamicOn(b.replying.Get, func(c *bili.Comment) {
			if c != nil {
				w.RemovableChip(p, "回复 @"+c.Author, "取消回复", nil, func() { b.replying.Set(nil) })
			}
		})
		send := func() {
			msg := strings.TrimSpace(b.comment.Peek())
			list := b.comments.Peek()
			if msg == "" || b.posting.Peek() || list == nil || b.commentsBusy() || !a.requireLogin() {
				return
			}
			target := b.replying.Peek()
			var root, parent int64
			if target != nil {
				root, parent = b.replyRoot, target.RPID
			}
			b.posting.Set(true)
			client, oid, typ := a.bili, b.oid, b.typ
			fetchPlayback(a, b.ctx, func(ctx context.Context) (bili.Comment, error) {
				return client.PostCommentByType(ctx, oid, typ, msg, root, parent)
			}, func(c bili.Comment, err error) {
				b.posting.Set(false)
				if err != nil {
					a.writeError(err)
					return
				}
				next := *b.comments.Peek()
				next.total++
				if root == 0 {
					next.items = append([]bili.Comment{c}, next.items...)
				} else {
					c.ParentID = parent
					next.items = slices.Clone(next.items)
					for i, v := range next.items {
						if v.RPID == root {
							next.items[i].ReplyCount++
							next.items[i].Replies = append(slices.Clip(v.Replies), c)
							break
						}
					}
				}
				b.comments.Set(&next)
				if strings.TrimSpace(b.comment.Peek()) == msg && target == b.replying.Peek() {
					b.comment.Set("")
					b.replying.Set(nil)
					if b.mode.Peek() == commentWrite {
						b.mode.Set(commentRead)
					}
				}
				a.toast("评论已发送")
			})
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			dismiss := func() { b.mode.Set(commentRead) }
			input := ui.TextInput(b.comment).Placeholder("发表评论…").OnSubmit(send).OnTextKey(w.DismissOnEscape(dismiss)).AutoFocus(ui.FocusOptions{PreventScroll: true}).Label("发表评论").Style(s.Width(0), s.MinWidth(0), s.Grow(1), s.Height(36))
			ui.Watch(b.replying.Get, func(target, prev *bili.Comment) {
				if target != nil && target != prev {
					input.Focus(ui.FocusOptions{PreventScroll: true})
				}
			})
			ui.PrimaryButton("发送").Style(s.Height(36), s.NoShrink(true), s.Padding(0, 14)).Disabled(func() bool {
				list := b.comments.Get()
				return list == nil || list.loading || b.posting.Get() || strings.TrimSpace(b.comment.Get()) == ""
			}).OnClick(send)
			w.IconButton(w.X, "收起评论框并保留草稿", dismiss, s.Size(28))
		})
	})
}

func (a *App) danmakuComposer(b *playback, p theme.Palette, query *ui.Signal[string]) {
	searching := ui.NewSignal(false)
	label := "搜索已加载的弹幕"
	if b.isLive() {
		label = "搜索最近的直播弹幕"
	}
	search := func() { w.IconButton(w.Search, label, func() { searching.Set(true) }, s.Size(28)) }
	w.SearchToolbar(searching.Get, query, label, func() { searching.Set(false) }, func() {
		ui.DynamicOn(a.auth.Get, func(auth AuthSnapshot) {
			if !auth.IsSignedIn() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
					ui.Button("登录后发送弹幕").OnClick(func() { a.loginOpen.Set(true) })
					ui.Spacer()
					search()
				})
				return
			}
			send := func() {
				if b.isLive() {
					a.sendLiveDanmaku(b)
					return
				}
				msg := strings.TrimSpace(b.bullet.Peek())
				if msg == "" || b.sending.Peek() || b.vod.dmCtx == nil || !a.requireLogin() {
					return
				}
				b.sending.Set(true)
				size, color := b.vod.dmSize.Peek(), b.colorSignal().Peek()
				mode := []int{1, 5, 4}[b.vod.mode.Peek()]
				client, aid, cid, at := a.bili, b.vod.detail.Peek().AID, b.vod.dmCID, a.ctrl.Position.Peek()
				fetchPlayback(a, b.vod.dmCtx, func(ctx context.Context) (int64, error) {
					return client.PostDanmaku(ctx, aid, cid, at.Milliseconds(), msg, mode, size, color)
				}, func(id int64, err error) {
					b.sending.Set(false)
					if err != nil {
						a.writeError(err)
						return
					}
					if id == 0 {
						id = -time.Now().UnixNano()
					}
					item := bili.DanmakuItem{Own: true, ID: id, TimeSec: at.Seconds(), Text: msg, Mode: mode, FontSize: size, Color: color}
					key := segmentKey{cid, b.vod.segmentAt(item.TimeSec)}
					entry := a.media.entry(b.id, a.video(b.id).ID)
					entry.posted[key] = append(entry.posted[key], item)
					a.addDanmakuItems(b, []bili.DanmakuItem{item})
					if strings.TrimSpace(b.bullet.Peek()) == msg {
						b.bullet.Set("")
					}
					if !a.cfg.Peek().Player.DanmakuEnabled {
						a.toast("弹幕已发送，开启弹幕后可见")
					}
				})
			}
			ui.Column().Style(s.Width(s.Fill), s.Padding(8, 10), s.Gap(6), s.Radius(theme.RadiusMD), s.Background(p.Bg), s.BorderWidth(1), s.BorderColor(p.Hairline)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
					ui.TextInput(b.bullet).Placeholder("发送弹幕…").OnSubmit(send).Label("发送弹幕").Style(s.Width(0), s.MinWidth(0), s.Grow(1))
					if b.isVOD() {
						labels := []string{"滚动", "顶部", "底部"}
						w.MenuButton(ui.ButtonBase().Label("弹幕位置").Style(s.Gap(2), s.Padding(5), s.Cursor(s.CursorPointer), s.TextColor(p.TextSecondary)), func(m *w.Menu) {
							for i, label := range labels {
								m.Radio(label, i == b.vod.mode.Get()).OnClick(func() { b.vod.mode.Set(i) })
							}
						}).Children(func() {
							ui.Text(func() string { return labels[b.vod.mode.Get()] }).Style(theme.Caption)
							ui.Icon(w.ChevronDown).Style(s.Size(12))
						})
					}
					search()
					ui.PrimaryButton("发送").Disabled(func() bool { return b.sending.Get() || strings.TrimSpace(b.bullet.Get()) == "" }).OnClick(send)
				})
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(2)).Children(func() {
					if b.isVOD() {
						sizes := []int{18, 25}
						labels := []string{"小 18", "标准 25"}
						seg := w.SegmentedControl(p, labels, func() int { return slices.Index(sizes, b.vod.dmSize.Get()) },
							func(i int) { b.vod.dmSize.Set(sizes[i]) }, 120)
						seg.Label("弹幕字号")
						for i, label := range labels {
							seg.Choice(i).Label("字号 " + label).Style(s.Padding(3, 4))
						}
					}
					ui.Spacer()
					for _, sw := range []struct {
						name  string
						value uint32
					}{{"白", 0xffffff}, {"粉", 0xfb7299}, {"红", 0xfe0302}, {"橙", 0xff7204}, {"黄", 0xffff00}, {"绿", 0x00cd00}, {"蓝", 0x1982ff}, {"紫", 0xcc0273}} {
						v := sw.value
						ui.ButtonBase().Label("弹幕颜色 "+sw.name).Style(s.Size(19), s.Align(s.Center), s.Justify(s.Center), s.Radius(11), s.Cursor(s.CursorPointer), s.When(func() bool { return b.colorSignal().Get() == v }, s.BorderWidth(2), s.BorderColor(p.Accent))).OnClick(func() { b.colorSignal().Set(v) }).Children(func() {
							ui.Box().Style(s.Size(14), s.Radius(7), s.BorderWidth(1), s.BorderColor(p.Hairline), s.Background(s.RGBA(uint8(v>>16), uint8(v>>8), uint8(v), 1)))
						})
					}
				})
			})
		})
	})
}
