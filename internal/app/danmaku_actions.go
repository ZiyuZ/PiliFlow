package app

import (
	"context"
	"slices"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (v *vodState) likeSignal(id int64) *ui.Signal[likeState] {
	if v.dmLikes == nil {
		v.dmLikes = make(map[int64]*ui.Signal[likeState])
	}
	if sig := v.dmLikes[id]; sig != nil {
		return sig
	}
	sig := ui.NewSignal(likeState{})
	v.dmLikes[id] = sig
	return sig
}

func (a *App) likeDanmaku(b *playback, cid, id int64) {
	if a.live.Peek() != b || b.vod.dmCID != cid || !a.requireLogin() {
		return
	}
	sig := b.vod.likeSignal(id)
	old := sig.Peek()
	if old.busy {
		return
	}
	on := !old.on
	sig.Set(likeState{on: on, busy: true})
	client := a.bili
	fetchPlayback(a, b.vod.dmCtx, func(ctx context.Context) (bool, error) { return on, client.LikeDanmaku(ctx, cid, id, on) }, func(on bool, err error) {
		if err != nil {
			sig.Set(old)
			a.writeError(err)
			return
		}
		sig.Set(likeState{on: on})
		if a.live.Peek() == b {
			if on {
				a.toast("已点赞弹幕")
			} else {
				a.toast("已取消点赞")
			}
		}
	})
}

type bulletHit struct {
	b       *playback
	cid, id int64
	text    string
	rect    ui.Rect
}
type bulletHover struct {
	hits     []bulletHit
	selected *ui.Signal[*bulletHit]
}

// Inspect the latest painted lanes from pointer events. Keep the gesture
// surface in charge of clicks and drags until the pointer enters the toolbar.
func (a *App) bulletActions(p theme.Palette, surface ui.Element, h *bulletHover, idle func() bool) {
	ctx := ui.Current()
	var timer func()
	stop := func() {
		if timer != nil {
			timer()
			timer = nil
		}
	}
	ui.OnCleanup(stop)
	clear := func() { stop(); h.selected.Set(nil) }
	leave := func() {
		stop()
		if h.selected.Peek() != nil {
			timer = ctx.After(220*time.Millisecond, clear)
		}
	}
	surface.OnHover(func(in bool) {
		if !in {
			leave()
		}
	})
	surface.OnPointerMove(func(x, y float32) {
		stop()
		if !idle() {
			clear()
			return
		}
		if v := h.selected.Peek(); v != nil {
			if x >= v.rect.X-6 && x <= v.rect.X+v.rect.W+6 && y >= v.rect.Y-5 && y <= v.rect.Y+v.rect.H+5 {
				timer = ctx.After(2500*time.Millisecond, clear)
				return
			}
			clear()
		}
		for _, v := range h.hits {
			r := v.rect
			if x < r.X || x >= r.X+r.W || y < r.Y || y >= r.Y+r.H {
				continue
			}
			timer = ctx.After(170*time.Millisecond, func() {
				if !idle() || v.b != a.live.Peek() || v.b.vod.dmCID != v.cid {
					return
				}
				for _, hit := range h.hits {
					if hit.id != v.id {
						continue
					}
					v.rect.X = x - 110
					v.rect.W = 220
					h.selected.Set(&v)
					timer = ctx.After(2500*time.Millisecond, clear)
					return
				}
			})
			return
		}
	})
	size := surface.Size()
	ui.Watch(func() *playback {
		if !a.cfg.Get().Player.DanmakuEnabled || a.ctrl.AudioOnly.Get() {
			return nil
		}
		return a.live.Get()
	}, func(_, _ *playback) { clear() })
	ui.Show(func() bool { return a.cfg.Get().Player.DanmakuEnabled && !a.ctrl.AudioOnly.Get() }, func() {
		ui.DynamicOn(h.selected.Get, func(v *bulletHit) {
			if v == nil || v.b != a.live.Peek() || v.b.vod.dmCID != v.cid {
				return
			}
			sig := v.b.vod.likeSignal(v.id)
			top := v.rect.Y + v.rect.H
			if top+46 > size.Peek().Height {
				top = max(0, v.rect.Y-42)
			}
			ui.Row().OnPointer(blockStage).OnHover(func(in bool) {
				if in {
					stop()
				} else {
					leave()
				}
			}).Style(theme.PaneMotion(), s.Position(s.Absolute), s.Top(top), s.Left(func() float32 { return max(0, min(v.rect.X, size.Get().Width-220)) }), s.Width(220), s.Height(42), s.Align(s.Center), s.Gap(5), s.Padding(4, 7, 4, 12), s.Background(p.OverlaySurface), s.BorderWidth(1), s.BorderColor(p.OverlayBorder), s.Radius(theme.RadiusMD), theme.OverlayShadow).MaterialFunc(theme.ControlMaterial).Children(func() {
				ui.Text(v.text).TooltipTruncated().Style(theme.Body, s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.TextColor(p.Text))
				w.IconButton(w.ThumbsUp, "点赞弹幕", func() { a.likeDanmaku(v.b, v.cid, v.id) }, s.Size(30), s.Radius(theme.RadiusSM), s.TextColor(p.Text), s.Hover(s.Background(p.OverlayHover)), s.When(func() bool { return sig.Get().on }, s.TextColor(p.Accent))).Disabled(func() bool { return sig.Get().busy }).Tooltip(func() string {
					if sig.Get().on {
						return "取消点赞"
					}
					return "点赞弹幕"
				})
				ui.ButtonBase().Label("复制弹幕").OnClick(func() { ctx.WriteClipboard(v.text); a.toast("已复制弹幕") }).Style(theme.HoverMotion(), s.Padding(5), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.OverlayHover))).Children(func() { ui.Text("复制").Style(theme.Caption, s.TextColor(p.Text)) })
			})
		})
	})
}

func (a *App) danmakuReport(b *playback, p theme.Palette) func(int64, int64, string) {
	open := ui.NewSignal(false)
	var target bulletHit
	w.DialogFrame(p, open, "举报弹幕", 380, 14, func(_ ui.Element, p theme.Palette) {
		v := target
		w.DialogTitle("举报弹幕", "取消举报", func() { open.Set(false) }, nil)
		ui.Text(v.text).TooltipTruncated().Style(theme.Body, s.MaxLines(3), s.Width(s.Fill), s.TextColor(p.Text))
		reasons := []string{"请选择举报原因", "违法违禁", "色情低俗", "赌博诈骗", "人身攻击", "侵犯隐私", "垃圾广告", "引战", "剧透", "恶意刷屏", "视频无关"}
		reason := ui.NewSignal(reasons[0])
		w.Select(reason, reasons).Label("举报原因").Style(s.Width(s.Fill))
		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Spacer()
			ui.Button("取消").OnClick(func() { open.Set(false) })
			ui.PrimaryButton("提交举报").Disabled(func() bool { return reason.Get() == reasons[0] }).OnClick(func() {
				open.Set(false)
				if a.live.Peek() != b || b.vod.dmCID != v.cid || !a.requireLogin() {
					return
				}
				client := a.bili
				code := slices.Index(reasons, reason.Peek())
				fetchPlayback(a, b.vod.dmCtx, func(ctx context.Context) (bool, error) { return true, client.ReportDanmaku(ctx, v.cid, v.id, code) }, func(_ bool, err error) {
					if err != nil {
						a.writeError(err)
					} else {
						a.toast("已提交举报")
					}
				})
			})
		})
	})
	return func(cid, id int64, text string) {
		if a.requireLogin() {
			target = bulletHit{cid: cid, id: id, text: text}
			open.Set(true)
		}
	}
}
