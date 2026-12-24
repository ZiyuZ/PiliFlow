package app

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo/ui"
)

type liveTransport struct{ sent chan url.Values }

func (tr liveTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	q := r.URL.Query()
	data := "{}"
	switch r.URL.Path {
	case "/xlive/web-ucenter/user/following":
		data := `{"list":[{"roomid":42,"uname":"关注主播","live_status":1,"title":"我的关注"}]}`
		return batchResponse("0", data), nil
	case "/x/web-interface/nav":
		return batchTransport{}.RoundTrip(r)
	case "/xlive/web-interface/v1/second/getListByArea", "/xlive/web-interface/v1/second/getList":
		if !q.Has("parent_area_id") {
			q.Set("parent_area_id", "0")
		}
		data = fmt.Sprintf(`{"list":[{"roomid":%s,"uid":40,"uname":"主播","title":"分区%s第%s页","live_status":1}],"has_more":1}`, q.Get("page"), q.Get("parent_area_id"), q.Get("page"))
	case "/room/v1/Room/get_info":
		if q.Get("room_id") == "77" {
			return batchResponse("0", `{"room_id":77,"live_status":0,"title":"未开播"}`), nil
		}
		data = fmt.Sprintf(`{"room_id":%s,"title":"直播测试","live_status":1,"online":27,"area_name":"音乐"}`, q.Get("room_id"))
	case "/xlive/web-room/v2/index/getRoomPlayInfo":
		data = fmt.Sprintf(`{"live_status":1,"playurl_info":{"playurl":{"stream":[{"format":[{"codec":[{"current_qn":%s,"accept_qn":[10000,400],"base_url":"/stream.flv","url_info":[{"host":"https://first.example"},{"host":"https://backup.example"}]}]}]}]}}}`, q.Get("qn"))
	case "/msg/send":
		_ = r.ParseForm()
		tr.sent <- r.PostForm
	default:
		return batchResponse("-400", "{}"), nil
	}
	return batchResponse("0", data), nil
}

func liveTestApp(t *testing.T) (*App, chan func(), chan url.Values) {
	old := http.DefaultTransport
	sent := make(chan url.Values, 1)
	http.DefaultTransport = liveTransport{sent}
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	client := bili.NewClient()
	client.SetCookies(bili.AuthCookies{SESSDATA: "test", BiliJCT: "csrf", Buvid3: "3", Buvid4: "4", BNut: "1"})
	dispatch := make(chan func(), 256)
	a.SetBili(client, func(fn func()) { dispatch <- fn })
	t.Cleanup(func() { a.stopSession(); a.ctrl.Close(); http.DefaultTransport = old })
	return a, dispatch, sent
}

func TestBatchLiveBrowse(t *testing.T) {
	a, dispatch, _ := liveTestApp(t)
	a.auth.Set(AuthSnapshot{Status: AuthSignedIn})
	a.jump(tabs.SectionLive)
	view := ui.NewTester(a.View, 1320, 820)
	defer view.Close()
	view.Advance(time.Second)
	for range 2 {
		awaitDispatch(t, dispatch)()
	}
	// Exercise manual pagination before the deferred viewport fill.
	view.Frame()
	for _, name := range []string{"正在直播的关注主播", "关注主播", "分区0第1页"} {
		if _, ok := view.Find(name); !ok {
			t.Fatal(name, view.Texts())
		}
	}
	if err := view.Click("网游"); err != nil {
		t.Fatal(err)
	}
	awaitDispatch(t, dispatch)()
	view.Frame()
	if err := view.Click("加载更多"); err != nil {
		t.Fatal(err)
	}
	awaitDispatch(t, dispatch)()
	view.Advance(time.Second)
	if _, ok := view.Find("分区2第2页"); !ok {
		t.Fatal(view.Texts())
	}
	if err := view.Click("分区2第1页"); err != nil {
		t.Fatal(err)
	}
	id := a.tabs.ActiveID.Peek()
	if v := a.video(id); !v.IsLive || v.RoomID != 1 {
		t.Fatal(v)
	}
	a.openLiveRoom(bili.LiveRoom{RoomID: 1}, false)
	if len(a.tabs.Tabs.Peek()) != 2 {
		t.Fatal("duplicate live tab")
	}
	for !a.live.Peek().live.chatError.Peek() || a.live.Peek().stream.Peek() == nil {
		awaitDispatch(t, dispatch)()
	}
	view.Advance(time.Second)
	if len(view.Untracked())+len(view.OwnedWrites())+len(view.StaticEffects()) != 0 {
		t.Fatal(view.Untracked(), view.OwnedWrites(), view.StaticEffects())
	}
}

func TestBatchLivePlayer(t *testing.T) {
	a, dispatch, _ := liveTestApp(t)
	a.newTab()
	a.search(a.tabs.ActiveID.Peek(), newFeed(), "live.bilibili.com/12345")
	id := a.tabs.ActiveID.Peek()
	if v := a.video(id); !v.IsLive || v.RoomID != 12345 {
		t.Fatal(v)
	}
	b := a.live.Peek()
	for b.stream.Peek() == nil || !b.live.chatError.Peek() {
		awaitDispatch(t, dispatch)()
	}
	if src := a.ctrl.Source.Peek(); src.Kind != player.KindLive || src.Title != "直播测试" || src.PathOrURL != "https://first.example/stream.flv" || len(src.Headers) == 0 {
		t.Fatal(src, b.stream.Peek())
	}
	view := ui.NewTester(a.View, 1320, 820)
	defer view.Close()
	view.Advance(time.Second)
	if _, ok := view.Find("播放进度"); ok {
		t.Fatal("live seek bar")
	}
	for _, label := range []string{"刷新流", "切换清晰度", "仅音频"} {
		if _, ok := view.Find(label); !ok {
			t.Fatal(label, view.Texts())
		}
	}
	a.toggleAudio()
	a.loadLiveStream(b, 400)
	for b.stream.Peek() == nil {
		awaitDispatch(t, dispatch)()
	}
	if b.qn != 400 || !a.ctrl.AudioOnly.Peek() {
		t.Fatal(b.qn)
	}
	a.ctrl.Status.Set(player.Error)
	view.Advance(time.Millisecond)
	if src := a.ctrl.Source.Peek(); src.PathOrURL != "https://backup.example/stream.flv" || src.StartAt != 0 {
		t.Fatal(src)
	}
	a.auth.Set(AuthSnapshot{Status: AuthSignedIn})
	if b.isVOD() {
		t.Fatal("live has VOD state")
	}
	a.ctrl.Position.Set(5 * time.Second)
	a.heartbeat(b, true)
	if a.lastHeartbeat != nil {
		t.Fatal("live heartbeat")
	}
	a.ctrl.Status.Set(player.Ended)
	view.Advance(time.Second)
	if _, ok := view.Find("立即播放"); ok {
		t.Fatal("live countdown")
	}
	if len(view.Untracked())+len(view.OwnedWrites())+len(view.StaticEffects()) != 0 {
		t.Fatal(view.Untracked(), view.OwnedWrites(), view.StaticEffects())
	}
}

func TestBatchLiveOfflineRetry(t *testing.T) {
	a, dispatch, _ := liveTestApp(t)
	a.openLiveRoom(bili.LiveRoom{RoomID: 77}, true)
	b := a.live.Peek()
	for range 2 {
		awaitDispatch(t, dispatch)()
	}
	if b.live.cancelChat != nil || b.stream.Peek() == nil || b.stream.Peek().err == nil {
		t.Fatal("offline room should not play")
	}
	view := ui.NewTester(a.View, 920, 580)
	defer view.Close()
	view.Advance(time.Second)
	if _, ok := view.Find("主播暂未开播"); !ok {
		t.Fatal(view.Texts())
	}
	if err := view.Click("刷新直播流"); err != nil {
		t.Fatal(err)
	}
	if a.live.Peek() == b || b.ctx.Err() == nil {
		t.Fatal("retry retained old playback")
	}
	for range 2 {
		awaitDispatch(t, dispatch)()
	}
}

func TestBatchLiveChat(t *testing.T) {
	a, dispatch, sent := liveTestApp(t)
	a.handleSecondInstance([]string{"https://live.bilibili.com/12345"}, "")
	b := a.live.Peek()
	for b.stream.Peek() == nil || !b.live.chatError.Peek() {
		awaitDispatch(t, dispatch)()
	}
	ctx, cancel := context.WithCancel(b.ctx)
	b.live.cancelChat = cancel
	a.dispatchLiveBatch(ctx, b, []bili.LiveMessage{{Kind: "popularity", Popularity: 900}})
	if b.live.online.Peek() != 27 {
		t.Fatal("updated before UI dispatch")
	}
	awaitDispatch(t, dispatch)()
	for i := range 205 {
		a.dispatchLiveBatch(ctx, b, []bili.LiveMessage{{Kind: "danmaku", Author: "观众", Text: fmt.Sprint(i), Color: 0xffffff}})
		awaitDispatch(t, dispatch)()
	}
	if chat := b.live.chat.Peek(); len(chat) != 200 || chat[0].Text != "5" || b.live.online.Peek() != 900 || len(b.dm.Peek().items) != 200 || b.dm.Peek().items[199].TimeSec <= 0 {
		t.Fatal("live message window")
	}
	a.tabs.UpdateVideo(b.id, func(v *tabs.VideoSnapshot) { v.DrawerOpen = true })
	view := ui.NewTester(a.View, 1320, 820)
	defer view.Close()
	view.Advance(time.Second)
	for _, label := range []string{"直播聊天", "直播间简介", "观众  204", "登录后发送弹幕"} {
		if _, ok := view.Find(label); !ok {
			t.Fatal(label)
		}
	}
	if err := view.Click("直播间简介"); err != nil {
		t.Fatal(err)
	}
	view.Advance(time.Second)
	if _, ok := view.Find("房间号 12345  ·  音乐"); !ok {
		t.Fatal(view.Texts())
	}
	if err := view.Click("直播聊天"); err != nil {
		t.Fatal(err)
	}
	view.Advance(time.Second)
	b.bullet.Set("  你好  ")
	a.sendLiveDanmaku(b)
	if !a.loginOpen.Peek() || b.sending.Peek() {
		t.Fatal("missing guest gate")
	}
	a.loginOpen.Set(false)
	a.auth.Set(AuthSnapshot{Status: AuthSignedIn})
	b.colorSignal().Set(123)
	view.Advance(time.Second)
	if err := view.Click("发送"); err != nil {
		t.Fatal(err)
	}
	if len(view.Untracked())+len(view.OwnedWrites())+len(view.StaticEffects()) != 0 {
		t.Fatal(view.Untracked(), view.OwnedWrites(), view.StaticEffects())
	}
	if !b.sending.Peek() {
		t.Fatal("send button did not submit")
	}
	for b.sending.Peek() {
		awaitDispatch(t, dispatch)()
	}
	select {
	case form := <-sent:
		if form.Get("msg") != "你好" || form.Get("roomid") != "12345" || form.Get("color") != "123" || b.bullet.Peek() != "" {
			t.Fatal(form)
		}
	default:
		t.Fatal("no send")
	}
	a.dispatchLiveBatch(ctx, b, []bili.LiveMessage{{Kind: "popularity", Popularity: 1}})
	a.jump(tabs.SectionLive)
	awaitDispatch(t, dispatch)()
	if ctx.Err() == nil || b.live.online.Peek() != 900 {
		t.Fatal("late socket update after switching tabs")
	}
	a.closeTab(b.id)
	if b.ctx.Err() == nil {
		t.Fatal("playback retained on close")
	}
}
