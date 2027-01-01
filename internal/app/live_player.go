package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) startLivePlayback(id tabs.TabID, v media.Video) {
	a.endPlayback()
	a.ctrl.SetRate(1)
	ctx, cancel := context.WithCancel(a.session)
	b := playbackBase(ctx, cancel, id)
	b.live = &liveState{dmColor: ui.NewSignal(uint32(0xffffff))}
	b.live.startedAt = time.Now()
	b.live.room = ui.NewSignal(bili.LiveRoom{RoomID: v.RoomID, Title: v.Title, Uname: v.Author, UID: v.AuthorMID, Cover: v.CoverURL, LiveStatus: -1})
	b.live.online = ui.NewSignal(int64(0))
	b.live.chat = ui.NewSignalFunc([]bili.LiveMessage(nil), nil)
	b.live.chatError = ui.NewSignal(false)
	a.live.Set(b)
	a.loadLiveStream(b, 0)
}

func (a *App) loadLiveStream(b *playback, qn int) {
	if b.ctx.Err() != nil {
		return
	}
	if b.cancelStream != nil {
		b.cancelStream()
	}
	ctx, cancel := context.WithCancel(b.ctx)
	b.cancelStream = cancel
	if !b.recovering {
		b.refreshed = false
	}
	b.recovering = false
	b.stream.Set(nil)
	b.videoIdx, b.videoURLs = 0, nil
	b.videoAttempts = routeAttempts{}
	a.ctrl.Stop()
	client, r := a.bili, b.live.room.Peek()
	roomID := r.RoomID
	// Resolve short room IDs and stream metadata concurrently. Only the latest
	// request may start playback, even if its predecessor is already queued.
	var stream *bili.LiveStream
	ready := qn != 0
	play := func() {
		if stream == nil || !ready {
			return
		}
		st := stream
		if len(st.URLs) == 0 || r.LiveStatus == 0 || r.LiveStatus == 2 {
			b.stream.Set(&streamInfo{err: errors.New("直播流不可用")})
			return
		}
		if r.LiveStatus < 0 {
			r.LiveStatus = 1
			b.live.room.Set(r)
			a.connectLiveChat(b)
		}
		b.videoURLs, b.qualities, b.qn = st.URLs, st.Qualities, st.QN
		err := a.loadMedia(b.id, player.MediaSource{ID: a.sourceID(b.id, a.video(b.id).ID), Title: r.Title, Author: r.Uname, Kind: player.KindLive, PathOrURL: st.URLs[0], Headers: st.Headers, AspectRatio: 16.0 / 9})
		b.stream.Set(&streamInfo{st.Qualities, st.QNLabel, err})
		if err != nil {
			a.recoverStream(b, a.loadPart)
		} else {
			b.loadedAt = time.Now()
		}
		if a.tabs.ActiveID.Peek() != b.id {
			a.background()
		}
	}
	if !ready {
		fetchPlayback(a, ctx, func(ctx context.Context) (bili.LiveRoom, error) { return client.FetchLiveRoomInfo(ctx, roomID) }, func(info bili.LiveRoom, err error) {
			ready = true
			if err == nil {
				if info.UID == 0 {
					info.UID = r.UID
				}
				if info.Uname == "" {
					info.Uname = r.Uname
				}
				if info.Title == "" {
					info.Title = r.Title
				}
				if info.Cover == "" {
					info.Cover = r.Cover
				}
				r = info
				b.live.room.Set(r)
				b.live.online.Set(r.Online)
				a.tabs.UpdateVideo(b.id, func(v *media.Video) {
					v.Identity = media.Live(r.RoomID)
					v.Title, v.Author, v.AuthorMID, v.CoverURL = r.Title, r.Uname, r.UID, r.Cover
				})
				if a.auth.Peek().IsSignedIn() {
					a.fetchFollow(b, r.UID)
				}
				a.connectLiveChat(b)
			}
			play()
		})
	}
	fetchPlayback(a, ctx, func(ctx context.Context) (bili.LiveStream, error) { return client.FetchLivePlayStream(ctx, roomID, qn) }, func(st bili.LiveStream, err error) {
		if err != nil {
			b.stream.Set(&streamInfo{err: err})
			return
		}
		stream = &st
		play()
	})
}

func (a *App) connectLiveChat(b *playback) {
	r := b.live.room.Peek()
	if b.ctx.Err() != nil || b.live.cancelChat != nil || r.LiveStatus != 1 || a.tabs.ActiveID.Peek() != b.id {
		return
	}
	ctx, cancel := context.WithCancel(b.ctx)
	b.live.cancelChat = cancel
	b.live.chatError.Set(false)
	client := a.bili
	uid, _ := strconv.ParseInt(client.Cookies().DedeUserID, 10, 64)
	if uid == 0 {
		uid, _ = strconv.ParseInt(a.auth.Peek().Account.UID, 10, 64)
	}
	fetchPlayback(a, ctx, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, client.StreamLiveChat(ctx, r.RoomID, uid, func(batch []bili.LiveMessage) { a.dispatchLiveBatch(ctx, b, batch) })
	}, func(_ struct{}, err error) { cancel(); b.live.cancelChat = nil; b.live.chatError.Set(err != nil) })
}

func (a *App) dispatchLiveBatch(ctx context.Context, b *playback, batch []bili.LiveMessage) {
	if ctx.Err() != nil || len(batch) == 0 {
		return
	}
	a.post(func() {
		if ctx.Err() != nil || b.ctx.Err() != nil || !b.isLive() {
			return
		}
		at := time.Since(b.live.startedAt).Seconds()
		uid := a.auth.Peek().Account.UID
		var chat []bili.LiveMessage
		var items []bili.DanmakuItem
		for _, msg := range batch {
			switch msg.Kind {
			case "popularity":
				b.live.online.Set(int64(msg.Popularity))
			case "danmaku":
				if chat == nil {
					chat = slices.Clone(b.live.chat.Peek())
					if old := b.dm.Peek(); old != nil {
						items = slices.Clone(old.items)
					}
				}
				b.live.chatSequence++
				chat = append(chat, msg)
				sender := strconv.FormatInt(msg.AuthorUID, 10)
				items = append(items, bili.DanmakuItem{Own: msg.AuthorUID > 0 && sender == uid, TimeSec: at, Mode: 1, FontSize: 25, Color: msg.Color, Text: msg.Text, MidHash: sender})
			}
		}
		if len(chat) > 0 {
			b.live.chat.Set(slices.Clone(chat[max(0, len(chat)-200):]))
			items = items[max(0, len(items)-200):]
			for len(items) > 0 && items[0].TimeSec < at-20 {
				items = items[1:]
			}
			b.dm.Set(&result[bili.DanmakuItem]{items: slices.Clone(items)})
		}
	})
}

func (a *App) sendLiveDanmaku(b *playback) {
	msg := strings.TrimSpace(b.bullet.Peek())
	if b.ctx.Err() != nil || msg == "" || b.sending.Peek() || !a.requireLogin() {
		return
	}
	client, id, color := a.bili, b.live.room.Peek().RoomID, b.colorSignal().Peek()
	b.sending.Set(true)
	fetchPlayback(a, b.ctx, func(ctx context.Context) (string, error) { return msg, client.SendLiveDanmaku(ctx, id, msg, color) }, func(sent string, err error) {
		b.sending.Set(false)
		if err != nil {
			a.writeError(err)
			return
		}
		if strings.TrimSpace(b.bullet.Peek()) == sent {
			b.bullet.Set("")
		}
		a.toast("弹幕已发送")
	})
}

func (a *App) liveBar(id tabs.TabID, p theme.Palette) {
	ui.DynamicOn(a.live.Get, func(b *playback) {
		if b == nil || b.id != id || b.isVOD() {
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Box().Style(s.Size(8)).Draw(func(paint *ui.Painter, r ui.Rect) {
				alpha := float32(1)
				if !theme.ReduceMotion.Peek() && !paint.ReduceMotion() && a.ctrl.Status.Peek() == player.Playing {
					alpha = .74 + .26*float32(math.Cos(time.Since(b.live.startedAt).Seconds()*4))
					paint.AnimationFrameRate(24)
				}
				paint.Fill(r, s.RGBA(255, 117, 110, alpha), 4)
			})
			ui.Text("LIVE").Style(theme.Caption, s.FontWeight(700), s.TextColor(s.Hex("#ff756e")))
			ui.Text(func() string {
				switch a.ctrl.Status.Get() {
				case player.Playing:
					return "直播中"
				case player.Paused:
					return "已暂停"
				case player.Error, player.Ended:
					return "已断开"
				}
				if st := b.stream.Get(); st != nil && st.err != nil {
					return "暂不可用"
				}
				return "连接中"
			}).Style(theme.Caption)
			ui.Text(func() string { return countLabel(b.live.online.Get()) + " 人气" }).Style(theme.Caption, s.TextColor(p.TextMuted))
			ui.Spacer()
			w.IconButton(w.RefreshCw, "重新连接直播", func() { a.startLivePlayback(id, a.video(id)) }, s.Size(28))
		})
	})
}

func (a *App) liveRoomDrawer(b *playback, chat bool, p theme.Palette) {
	if !chat {
		drawerScroll(ui.ScrollView(), nil, p).Style(s.Size(s.Fill), s.Padding(12, 14, 18), s.Gap(10)).Children(func() {
			ui.DynamicOn(b.live.room.Get, func(r bili.LiveRoom) {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Row().Label("查看主播空间").OnClick(func() { a.openUser(r.UID, r.Uname, r.Face) }).Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Cursor(s.CursorPointer)).Children(func() {
						ui.Box().Style(s.Size(36)).Children(func() { liveAvatar(r, p) })
						ui.Text(r.Uname).Style(theme.Body, s.MaxLines(1))
					})
					a.followButton(r.UID)
				})
				ui.Text(r.Title).Style(theme.SectionTitle)
				ui.Text(fmt.Sprintf("房间号 %d  ·  %s", r.RoomID, r.AreaName)).Style(theme.Caption, s.TextColor(p.TextMuted))
				ui.Text(func() string { return countLabel(b.live.online.Get()) + " 人气" }).Style(theme.Body)
			})
		})
		return
	}
	scroll := ui.NewScrollState()
	ui.Column().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.MinHeight(0), s.Padding(12, 14, 18), s.Gap(8)).Children(func() {
		ui.Show(b.live.chatError.Get, func() { ui.Button("重新连接弹幕").OnClick(func() { a.connectLiveChat(b) }) })
		query := ui.NewSignal("")
		// Keep sequence numbers with messages so search results retain stable row keys.
		type row struct {
			seq          int64
			author, text string
		}
		messages := ui.NewMemoFunc(func() []row {
			messages := b.live.chat.Get()
			rows := make([]row, len(messages))
			for i, m := range messages {
				rows[i] = row{b.live.chatSequence - int64(len(messages)-i), m.Author, m.Text}
			}
			return rows
		}, nil)
		rows := drawerMatches(a, query, messages.Get, func(m row, q string) bool {
			return strings.Contains(strings.ToLower(m.text), q) || strings.Contains(strings.ToLower(m.author), q)
		})
		ui.DynamicOn(func() bool { return len(rows()) == 0 }, func(empty bool) {
			if empty {
				ui.Dynamic(func() {
					if strings.TrimSpace(query.Get()) != "" {
						w.EmptyState(p, w.Search, "没有匹配的弹幕")
						return
					}
					if b.live.chatError.Get() {
						ui.Spacer()
						return
					}
					w.EmptyState(p, w.Danmaku, "暂无直播弹幕")
				})
				return
			}
			drawerScroll(ui.ScrollView(), scroll, p).Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.MinHeight(0), s.Gap(1)).Children(func() {
				ui.For(rows, func(m row) int64 { return m.seq }, func(m row) {
					w.ContextMenu(ui.Row(), func(menu *w.Menu) {
						menu.CopyText("复制弹幕", m.text)
					}).Label(m.author+"  "+m.text).Style(theme.HoverMotion(), s.Padding(4, 8), s.Gap(6), s.Align(s.Start), s.Radius(theme.RadiusSM), s.Hover(s.Background(p.OverlayHover))).Children(func() {
						ui.Text(m.author).Style(theme.Caption, s.MaxWidth(90), s.MaxLines(1), s.TextColor(p.AccentText))
						ui.Text(m.text).Style(s.FontSize(13), s.TextColor(p.Text), s.Width(s.Fill))
					})
				})
			})
		})
		const followGap = 40
		ui.Show(func() bool { return scroll.MaxY()-scroll.Y() > followGap }, func() {
			w.ActionButton(ui.Button(""), w.ChevronDown, "回到最新").OnClick(func() { scroll.ScrollTo(0, scroll.MaxY()) }).Style(s.AlignSelf(s.Center))
		})
		ui.Watch(scroll.MaxY, func(y, old float32) {
			if scroll.Y() >= old-followGap {
				scroll.ScrollTo(0, y)
			}
		})
		a.danmakuComposer(b, p, query)
	})
}
