package app

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Delay the HUD for cache hits. If the engine still says "playing", check
// for a stopped clock without scheduling a new timer on every frame.
func (a *App) streamWait(id tabs.TabID) func() bool {
	ctx, c := ui.Current(), a.ctrl
	visible := ui.NewSignal(false)
	stalledAt := ui.NewSignal(time.Duration(-1))
	ui.Watch(a.live.Get, func(b, _ *playback) {
		visible.Set(false)
		stalledAt.Set(-1)
		if b == nil || b.id != id {
			return
		}
		ui.Watch(func() player.BackendStatus {
			if c.Waiting() {
				return player.Buffering
			}
			return c.Status.Get()
		}, func(status, _ player.BackendStatus) {
			visible.Set(false)
			stalledAt.Set(-1)
			if status == player.Buffering {
				ui.OnCleanup(ctx.After(180*time.Millisecond, func() { visible.Set(true) }))
				return
			}
			if !b.isVOD() || status != player.Playing {
				return
			}
			last := time.Duration(-1)
			var check, cancel func()
			check = func() {
				pos := c.Position.Peek()
				if pos == last {
					stalledAt.Set(pos)
				} else {
					stalledAt.Set(-1)
				}
				last = pos
				cancel = ctx.After(750*time.Millisecond, check)
			}
			check()
			ui.OnCleanup(func() { cancel() })
		})
	})
	return func() bool {
		pos := stalledAt.Get()
		return visible.Get() || pos >= 0 && pos == c.Position.Get()
	}
}

func (a *App) waitText() string {
	d := a.ctrl.Diag.Get()
	var text string
	switch {
	case a.ctrl.Status.Get() == player.Buffering:
		text = "正在缓冲"
	case d.Seeking:
		target := a.ctrl.Position.Get()
		text = "正在跳转到 " + stamp(target)
		// A DASH video stream can keep filling its cache while the
		// separate audio request or the decoder is still catching up.
		if d.CacheDurationSec > 0 && d.CacheEndSec > target.Seconds() {
			if d.AudioOnly {
				return text + " · 等待音频就绪…"
			}
			return text + " · 等待音视频就绪…"
		}
	case a.ctrl.Status.Get() == player.Loading:
		text = "正在加载"
	default:
		return "正在恢复播放…"
	}
	if speed := cacheSpeed(d); speed != "" && (!d.Seeking || d.PausedForCache || d.CacheSpeedBps > 0) {
		return text + " · 下载 " + speed
	}
	return text + "…"
}

// Scope the retry to one uninterrupted seek. A new target, a route change
// or playback resuming removes the old action along with its timer.
func (a *App) seekRetry(b *playback) {
	type seek struct {
		stream *streamInfo
		target time.Duration
	}
	ui.DynamicOn(func() seek {
		if !a.ctrl.Diag.Get().Seeking {
			return seek{}
		}
		return seek{b.stream.Get(), a.ctrl.Position.Get()}
	}, func(s seek) {
		if s.stream == nil || s.stream.err != nil {
			return
		}
		ready := ui.NewSignal(false)
		ui.OnCleanup(ui.Current().After(5*time.Second, func() { ready.Set(true) }))
		ui.Show(ready.Get, func() {
			ui.Button("从这里重试").OnClick(func() {
				if a.ctrl.Diag.Peek().Seeking && a.ctrl.Position.Peek() == s.target {
					a.switchRoute(b, s.stream, b.videoIdx, b.audioIdx)
				}
			})
		})
	})
}

func (a *App) streamStatus(id tabs.TabID, p theme.Palette, right func() float32, showWait func() bool) {
	ui.DynamicOn(a.live.Get, func(b *playback) {
		if b == nil || b.id != id {
			return
		}
		ui.DynamicOn(func() string {
			st := b.stream.Get()
			if st == nil {
				if b.isLive() {
					return "正在连接直播间…"
				}
				return "正在获取视频…"
			}
			if errors.Is(st.err, player.ErrEngineUnavailable) {
				return "播放引擎初始化失败"
			}
			if b.isLive() && (st.err != nil || a.ctrl.Status.Get() == player.Error || a.ctrl.Status.Get() == player.Ended) {
				if b.live.room.Get().LiveStatus == 2 {
					return "主播正在轮播"
				}
				if b.live.room.Get().LiveStatus == 0 {
					return "主播暂未开播"
				}
				return "直播连接中断"
			}
			if b.isVOD() {
				if st.err == nil && b.isPreview() && a.ctrl.Status.Get() == player.Ended {
					return "试看结束"
				}
				if d := b.vod.detail.Get(); d != nil && d.ChargingExclusive {
					var api *bili.APIError
					if d.RequiresCharge && (errors.Is(st.err, bili.ErrNoPlayableStream) ||
						errors.As(st.err, &api) && (api.Code == -403 || api.Code == -10403)) {
						return "充电专属视频"
					}
				}
			}
			if st.err != nil || a.ctrl.Status.Get() == player.Error {
				return "无法播放视频"
			}
			if showWait() {
				return "正在加载…"
			}
			return ""
		}, func(msg string) {
			if msg == "" {
				return
			}
			ui.Column().Style(theme.FadeMotion(), s.Position(s.Absolute), s.Insets(0), s.Right(right), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				if msg == "充电专属视频" || msg == "试看结束" {
					v := a.video(id)
					description := "完整版的观看要求请以哔哩哔哩页面为准。"
					if v.ChargingExclusive || msg == "充电专属视频" {
						description = "开通对应的充电档位后，刷新即可观看完整版。"
					}
					w.StateCard(p, w.Zap, msg, description, "在哔哩哔哩查看", func() {
						if err := mygo.Shell.OpenExternal(videoLink(v, -1)); err != nil {
							a.toast("无法打开浏览器")
						}
					}, w.ExternalLink)
					ui.Button("刷新").OnClick(a.reloadActive)
				} else if msg == "播放引擎初始化失败" {
					w.StateCard(p, w.Play, msg, "请重试。若仍无法播放，可在「设置 → 数据与诊断」中管理播放引擎。", "重试", func() { a.activate(id) })
				} else if msg == "主播暂未开播" || msg == "主播正在轮播" || msg == "直播连接中断" {
					w.StateCard(p, w.Radio, msg, "请稍后再试。", "重新连接直播", func() { a.startLivePlayback(id, a.video(id)) })
				} else if msg == "无法播放视频" {
					description := "请检查网络连接和账号的播放权限。"
					if st := b.stream.Peek(); st != nil && st.err != nil {
						var api *bili.APIError
						if errors.As(st.err, &api) && api.Code == -101 && !a.auth.Get().IsSignedIn() {
							w.StateCard(p, w.LogIn, msg, friendlyError(st.err), "立即登录", func() { a.loginOpen.Set(true) })
							return
						}
						if errors.Is(st.err, player.ErrAudioUnavailable) {
							description = st.err.Error()
						} else {
							description = friendlyError(st.err)
						}
					}
					w.StateCard(p, w.Play, msg, description, "重试", func() {
						a.remember()
						v := a.video(id)
						if v.IsPGC || b.vod.detail.Peek() == nil {
							a.startPlayback(id, v)
							return
						}
						a.loadPart(b, v.PartIndex, v.PositionSec, b.qn)
					})
				} else {
					ui.Column().Style(s.Align(s.Center), s.Gap(10), s.Background(p.OverlaySurface), s.Padding(14, 20), s.Radius(theme.RadiusMD), s.BorderWidth(1), s.BorderColor(p.OverlayBorder), theme.OverlayShadow).MaterialFunc(theme.ControlMaterial).Children(func() {
						ui.Text(func() string {
							if msg == "正在加载…" {
								return a.waitText()
							}
							return msg
						}).Style(theme.Body, theme.Tabular, s.TextColor(p.Text))
						ui.ProgressBar(func() float64 {
							d := a.ctrl.Diag.Get()
							if d.PausedForCache && d.BufferingPct > 0 && d.BufferingPct < 100 {
								return float64(d.BufferingPct) / 100
							}
							return -1
						}).Style(s.Width(168), s.TextColor(p.Accent))
						if msg == "正在加载…" && b.isVOD() {
							a.seekRetry(b)
						}
					})
				}
			})
		})
	})
}

func (a *App) toggleBullets() {
	a.change(func(c *store.Config) { c.Player.DanmakuEnabled = !c.Player.DanmakuEnabled })
}

func (a *App) openDanmakuDrawer(id tabs.TabID) {
	if a.requireLogin() {
		a.tabs.UpdateVideo(id, func(v *tabs.VideoSnapshot) { v.DrawerOpen = true; v.DrawerTab = tabs.DrawerTabDanmaku })
	}
}

func (a *App) streamControls(id tabs.TabID, p theme.Palette, small bool) {
	ui.DynamicOn(a.live.Get, func(b *playback) {
		if b == nil || b.id != id {
			return
		}
		button := s.Of(theme.TapMotion(), s.Padding(7), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.OverlayHover)))
		if !small && a.controlVisible("弹幕开关") {
			bulletLabel := func() string {
				if a.cfg.Get().Player.DanmakuEnabled {
					return "关闭弹幕"
				}
				return "开启弹幕"
			}
			ui.ButtonBase().Label(bulletLabel).Tooltip(func() string { return a.shortcutHint(bulletLabel(), "danmaku") }).Style(button).OnClick(a.toggleBullets).Children(func() {
				ui.Text("弹").Style(theme.Body, s.FontWeight(600), s.TextColor(p.TextMuted), s.When(func() bool { return a.cfg.Get().Player.DanmakuEnabled }, s.TextColor(p.Accent)))
			})
		}
		if !small && a.controlVisible("发送弹幕") {
			w.IconButton(w.Send, "发送弹幕", func() { a.openDanmakuDrawer(id) }, s.Size(28), s.TextColor(p.TextSecondary), s.Hover(s.TextColor(p.Accent)))
		}
		if b.isVOD() {
			a.subtitleButton(b, p)
		}
		ui.DynamicOn(b.stream.Get, func(st *streamInfo) {
			if st == nil || len(st.options) == 0 {
				return
			}
			label := qualityButtonLabel(st.label)
			quality := ui.ButtonBase().Label("切换清晰度").Style(button, s.MaxWidth(78))
			if label == st.label {
				quality.TooltipTruncated()
			} else {
				quality.Tooltip(st.label)
			}
			w.MenuButton(quality, func(m *w.Menu) {
				a.routeMenu(m, id)
				if b.isVOD() && len(b.vod.audioTracks) > 1 {
					m.Submenu("音轨", a.trackMenu(b, st))
					m.Separator()
				}
				for _, q := range st.options {
					m.Radio(q.Label, q.QN == b.qn).OnClick(func() {
						if q.QN != b.qn {
							if b.isLive() {
								a.loadLiveStream(b, q.QN)
								return
							}
							a.rememberEnd(id)
							a.loadPart(b, a.video(id).PartIndex, a.ctrl.Position.Peek().Seconds(), q.QN)
						}
					})
				}
			}).Children(func() {
				ui.Text(label).Style(theme.Caption, s.MaxLines(1))
			})
		})
	})
}

func (a *App) routeMenu(m *w.Menu, id tabs.TabID) {
	b := a.live.Peek()
	if b == nil || b.id != id {
		return
	}
	st := b.stream.Peek()
	video := len(b.videoURLs) > 1 && !(a.audioMode.Peek() && len(b.audioURLs) > 0)
	audio := len(b.audioURLs) > 1
	if st == nil || st.err != nil || !video && !audio {
		return
	}
	m.Submenu("播放线路", func(m *w.Menu) {
		group := func(prefix string, urls []string, current int, selectRoute func(int)) {
			for i, raw := range urls {
				label := prefix + "主线路"
				if i > 0 {
					label = prefix + "备用线路 " + strconv.Itoa(i)
				}
				item := m.Radio(label, i == current).OnClick(func() { selectRoute(i) })
				if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
					item.Tooltip(u.Hostname())
				}
			}
		}
		if video {
			prefix := ""
			if audio {
				prefix = "视频"
			}
			group(prefix, b.videoURLs, b.videoIdx, func(i int) {
				if i != b.videoIdx && b.stream.Peek() == st {
					b.videoAttempts = routeAttempts{}
					a.switchRoute(b, st, i, b.audioIdx)
				}
			})
		}
		if audio {
			if video {
				m.Separator()
			}
			group("音频", b.audioURLs, b.audioIdx, func(i int) {
				if i != b.audioIdx && b.stream.Peek() == st {
					b.audioAttempts = routeAttempts{}
					a.switchRoute(b, st, b.videoIdx, i)
				}
			})
		}
	})
}

func qualityButtonLabel(label string) string {
	for _, extra := range []string{"60帧", "高码率", "HDR", "杜比"} {
		if strings.Contains(label, extra) {
			base, _, _ := strings.Cut(strings.TrimSpace(label), " ")
			if !strings.Contains(base, extra) {
				return base + " " + extra
			}
		}
	}
	base, _, _ := strings.Cut(strings.TrimSpace(label), " ")
	return base
}

func (a *App) trackMenu(b *playback, st *streamInfo) func(*w.Menu) {
	id := b.id
	return func(m *w.Menu) {
		for _, track := range b.vod.audioTracks {
			m.Radio(track.Label, track.Kind == b.vod.audioKind).OnClick(func() {
				if a.live.Peek() != b || b.stream.Peek() != st || b.vod.audioKind == track.Kind {
					return
				}
				b.vod.audioChoice = track.Kind
				a.rememberEnd(id)
				a.loadPart(b, a.video(id).PartIndex, a.ctrl.Position.Peek().Seconds(), b.qn)
			})
		}
	}
}
