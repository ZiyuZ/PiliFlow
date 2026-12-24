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
				ui.ButtonBase().Label("取消回复").Style(s.AlignSelf(s.Start), s.Padding(4, 8), s.Gap(6), s.Radius(theme.RadiusSM), s.Background(p.AccentSoft), s.Cursor(s.CursorPointer)).OnClick(func() { b.replying.Set(nil) }).Children(func() {
					ui.Text("回复 @"+c.Author).Style(theme.Caption, s.TextColor(p.Accent))
					ui.Icon(w.X).Style(s.Size(12))
				})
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
			client := a.bili
			fetchPlayback(a, b.ctx, func(ctx context.Context) (bili.Comment, error) {
				return client.PostCommentByType(ctx, b.oid, b.typ, msg, root, parent)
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
				if strings.TrimSpace(b.comment.Peek()) == msg {
					b.comment.Set("")
				}
				if target == b.replying.Peek() {
					b.replying.Set(nil)
				}
				a.toast("评论已发送")
			})
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.TextInput(b.comment).Placeholder("发表评论…").OnSubmit(send).Style(s.Width(s.Fill))
			ui.PrimaryButton("发送").Disabled(func() bool {
				list := b.comments.Get()
				return list == nil || list.loading || b.posting.Get() || strings.TrimSpace(b.comment.Get()) == ""
			}).OnClick(send)
		})
	})
}

func (a *App) danmakuComposer(b *playback, p theme.Palette) {
	ui.DynamicOn(a.auth.Get, func(auth AuthSnapshot) {
		if !auth.IsSignedIn() {
			ui.Button("登录后发送弹幕").OnClick(func() { a.loginOpen.Set(true) })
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
			fetchPlayback(a, b.vod.dmCtx, func(ctx context.Context) (string, error) {
				return msg, client.PostDanmaku(ctx, aid, cid, at.Milliseconds(), msg, mode, size, color)
			}, func(body string, err error) {
				b.sending.Set(false)
				if err != nil {
					a.writeError(err)
					return
				}
				item := bili.DanmakuItem{ID: -time.Now().UnixNano(), TimeSec: at.Seconds(), Text: body, Mode: mode, FontSize: size, Color: color}
				var items []bili.DanmakuItem
				if old := b.dm.Peek(); old != nil {
					items = old.items
				}
				b.dm.Set(&result[bili.DanmakuItem]{items: mergeDanmaku(items, []bili.DanmakuItem{item})})
				if strings.TrimSpace(b.bullet.Peek()) == body {
					b.bullet.Set("")
				}
				if !a.cfg.Peek().Player.DanmakuEnabled {
					a.toast("已发送，当前弹幕显示已关闭")
				}
			})
		}
		ui.Column().Style(s.Width(s.Fill), s.Padding(8, 10), s.Gap(6), s.Radius(theme.RadiusMD), s.Background(p.Bg), s.BorderWidth(1), s.BorderColor(p.Hairline)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.TextInput(b.bullet).Placeholder("发送弹幕…").OnSubmit(send).Style(s.Width(s.Fill))
				if b.isVOD() {
					labels := []string{"滚动", "顶部", "底部"}
					ui.ButtonBase().Label("弹幕位置").Style(s.Gap(2), s.Padding(5), s.Cursor(s.CursorPointer), s.TextColor(p.TextSecondary)).PopoverMenuButton(func(m *ui.Menu) {
						styleMenu(m)
						for i, label := range labels {
							m.Item(label).Radio(i == b.vod.mode.Get()).OnClick(func() { b.vod.mode.Set(i) })
						}
					}).Children(func() {
						ui.Text(func() string { return labels[b.vod.mode.Get()] }).Style(theme.Caption)
						ui.Icon(w.ChevronDown).Style(s.Size(12))
					})
				}
				ui.PrimaryButton("发送").Disabled(func() bool { return b.sending.Get() || strings.TrimSpace(b.bullet.Get()) == "" }).OnClick(send)
			})
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(2)).Children(func() {
				if b.isVOD() {
					for _, opt := range []struct {
						size  int
						label string
					}{{18, "小 18"}, {25, "标准 25"}} {
						ui.Button(opt.label).Label("字号 "+opt.label).Style(theme.Caption, s.Padding(3, 4), s.Radius(theme.RadiusSM), s.When(func() bool { return b.vod.dmSize.Get() == opt.size }, s.Background(p.AccentSoft), s.TextColor(p.AccentText))).OnClick(func() { b.vod.dmSize.Set(opt.size) })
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
}
