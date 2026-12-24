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
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) startLivePlayback(id tabs.TabID, v tabs.VideoSnapshot) {
	a.endPlayback()
	a.ctrl.SetRate(1)
	ctx, cancel := context.WithCancel(a.session)
	b := newPlayback(ctx, cancel, id)
	b.liveStart = time.Now()
	b.room = ui.NewSignal(bili.LiveRoom{RoomID: v.RoomID, Title: v.Title, Uname: v.Author, UID: v.AuthorMID, Cover: v.CoverURL, LiveStatus: -1})
	b.liveOnline = ui.NewSignal(int64(0))
	b.liveChat = ui.NewSignalFunc([]bili.LiveMessage(nil), nil)
	b.chatError = ui.NewSignal(false)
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
	b.stream.Set(nil)
	b.videoIdx, b.videoURLs = 0, nil
	a.ctrl.Stop()
	client, r := a.bili, b.room.Peek()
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
			b.room.Set(r)
			a.connectLiveChat(b)
		}
		b.videoURLs, b.qualities, b.qn = st.URLs, st.Qualities, st.QN
		a.tabs.UpdateVideo(b.id, func(v *tabs.VideoSnapshot) { v.Quality = st.QNLabel })
		err := a.ctrl.Load(player.MediaSource{ID: a.video(b.id).ID, Title: r.Title, Author: r.Uname, Kind: player.KindLive, PathOrURL: st.URLs[0], Headers: st.Headers, AspectRatio: 16.0 / 9})
		b.stream.Set(&streamInfo{st.Qualities, st.QNLabel, err})
		if err != nil {
			a.recoverStream(b, a.loadPart)
		} else {
			a.ctrl.Play()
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
				b.room.Set(r)
				b.liveOnline.Set(r.Online)
				a.tabs.UpdateVideo(b.id, func(v *tabs.VideoSnapshot) {
					v.RoomID = r.RoomID
					v.ID = fmt.Sprintf("live-%d", r.RoomID)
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
	r := b.room.Peek()
	if b.ctx.Err() != nil || b.cancelChat != nil || r.LiveStatus != 1 || a.tabs.ActiveID.Peek() != b.id {
		return
	}
	ctx, cancel := context.WithCancel(b.ctx)
	b.cancelChat = cancel
	b.chatError.Set(false)
	client := a.bili
	uid, _ := strconv.ParseInt(client.Cookies().DedeUserID, 10, 64)
	if uid == 0 {
		uid, _ = strconv.ParseInt(a.auth.Peek().Account.UID, 10, 64)
	}
	fetchPlayback(a, ctx, func(ctx context.Context) (struct{}, error) {
		info, err := client.FetchLiveDanmakuInfo(ctx, r.RoomID)
		if err == nil {
			err = bili.ConnectLiveDanmaku(ctx, r.RoomID, uid, client.Cookies().Buvid3, info, func(msg bili.LiveMessage) { a.dispatchLiveMessage(ctx, b, msg) })
		}
		return struct{}{}, err
	}, func(_ struct{}, err error) { cancel(); b.cancelChat = nil; b.chatError.Set(err != nil) })
}

func (a *App) dispatchLiveMessage(ctx context.Context, b *playback, msg bili.LiveMessage) {
	if ctx.Err() != nil || (msg.Kind != "popularity" && msg.Kind != "danmaku") {
		return
	}
	a.post(func() {
		if ctx.Err() != nil || b.ctx.Err() != nil {
			return
		}
		if msg.Kind == "popularity" {
			b.liveOnline.Set(int64(msg.Popularity))
			return
		}
		b.chatSequence++
		chat := b.liveChat.Peek()
		b.liveChat.Set(append(slices.Clip(chat[max(0, len(chat)-199):]), msg))
		at := time.Since(b.liveStart).Seconds()
		var items []bili.DanmakuItem
		if old := b.dm.Peek(); old != nil {
			items = old.items[max(0, len(old.items)-199):]
			for len(items) > 0 && items[0].TimeSec < at-20 {
				items = items[1:]
			}
		}
		item := bili.DanmakuItem{TimeSec: at, Mode: 1, FontSize: 25, Color: msg.Color, Text: msg.Text, MidHash: strconv.FormatInt(msg.AuthorUID, 10)}
		b.dm.Set(&result[bili.DanmakuItem]{items: append(slices.Clip(items), item)})
	})
}

func (a *App) sendLiveDanmaku(b *playback) {
	msg := strings.TrimSpace(b.bullet.Peek())
	if b.ctx.Err() != nil || msg == "" || b.sending.Peek() || !a.requireLogin() {
		return
	}
	client, id, color := a.bili, b.room.Peek().RoomID, b.dmColor.Peek()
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
		if b == nil || b.id != id || b.room == nil {
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Box().Style(s.Size(8)).Draw(func(paint *ui.Painter, r ui.Rect) {
				alpha := float32(1)
				if !theme.ReduceMotion.Peek() && !paint.ReduceMotion() && a.ctrl.Status.Peek() == player.Playing {
					alpha = .74 + .26*float32(math.Cos(time.Since(b.liveStart).Seconds()*4))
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
			ui.Text(func() string { return countLabel(b.liveOnline.Get()) + " 人气" }).Style(theme.Caption, s.TextColor(p.TextMuted))
			ui.Spacer()
			w.IconButton(w.RefreshCw, "刷新流", func() { a.startLivePlayback(id, a.video(id)) }, s.Size(24))
		})
	})
}

func (a *App) liveRoomDrawer(b *playback, chat bool, p theme.Palette) {
	if !chat {
		ui.ScrollView().Style(s.Size(s.Fill), s.Padding(12, 18), s.Gap(14)).Children(func() {
			ui.DynamicOn(b.room.Get, func(r bili.LiveRoom) {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Row().Label("查看主播空间").OnClick(func() { a.openUser(r.UID, r.Uname, r.Face) }).Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Cursor(s.CursorPointer)).Children(func() {
						ui.Box().Style(s.Size(36)).Children(func() { liveAvatar(r, p) })
						ui.Text(r.Uname).Style(theme.Body, s.MaxLines(1))
					})
					a.followButton(r.UID, b.followed)
				})
				ui.Text(r.Title).Style(theme.SectionTitle)
				ui.Text(fmt.Sprintf("房间号 %d  ·  %s", r.RoomID, r.AreaName)).Style(theme.Caption, s.TextColor(p.TextMuted))
				ui.Text(func() string { return countLabel(b.liveOnline.Get()) + " 人气" }).Style(theme.Body)
			})
		})
		return
	}
	scroll := ui.NewScrollState()
	ui.Column().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.MinHeight(0), s.Padding(8, 16, 16), s.Gap(8)).Children(func() {
		ui.Show(b.chatError.Get, func() { ui.Button("重新连接聊天").OnClick(func() { a.connectLiveChat(b) }) })
		ui.ScrollView().TrackScroll(scroll).Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.MinHeight(0), s.Gap(8)).Children(func() {
			ui.Show(func() bool { return len(b.liveChat.Get()) == 0 }, func() { ui.Text("等待直播弹幕…").Style(theme.Caption, s.TextColor(p.TextMuted)) })
			// A sequence keeps identical messages distinct as the 200-row window slides.
			type row struct {
				seq          int64
				author, text string
			}
			ui.For(func() []row {
				messages := b.liveChat.Get()
				rows := make([]row, len(messages))
				for i, m := range messages {
					rows[i] = row{b.chatSequence - int64(len(messages)-i), m.Author, m.Text}
				}
				return rows
			}, func(m row) int64 { return m.seq }, func(m row) {
				ui.Text(m.author+"  "+m.text).Style(theme.Body, s.TextColor(p.Text), s.Width(s.Fill))
			})
		})
		ui.Watch(scroll.MaxY, func(y, old float32) {
			if scroll.Y() >= old-40 {
				scroll.ScrollTo(0, y)
			}
		})
		a.danmakuComposer(b, p)
	})
}
