package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo/ui"
)

func modeApp(t *testing.T) *App {
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	t.Cleanup(func() { a.ctrl.Close() })
	return a
}

func TestBatch3Music(t *testing.T) {
	a := modeApp(t)
	a.open(catalog[0].snapshot(), true)
	id := a.tabs.PlayingID.Peek()
	v := ui.NewTester(a.View, 1100, 720)
	defer v.Close()
	v.Key(0, ui.KeyA)
	v.Advance(time.Second)
	if !a.ctrl.AudioOnly.Peek() {
		t.Fatal("audio shortcut")
	}
	if _, ok := v.Find("返回视频画面"); !ok {
		t.Fatal("missing music stage")
	}
	a.jump(tabs.SectionHome)
	a.activate(id)
	if !a.ctrl.AudioOnly.Peek() {
		t.Fatal("activation disabled audio mode")
	}
	a.bind("audio_mode", "K")
	v.Advance(time.Second)
	v.Key(0, ui.KeyK)
	if a.ctrl.AudioOnly.Peek() || a.key("audio_mode") != ui.KeyK {
		t.Fatal("custom key")
	}
	a.bind("mute", "K")
	if a.key("audio_mode") != ui.KeyM || a.key("mute") != ui.KeyK {
		t.Fatal("conflict")
	}
	if len(v.Untracked()) != 0 {
		t.Fatal(v.Untracked())
	}
}

func TestBatch3Chapter(t *testing.T) {
	a, b, _ := batchPlayback(t)
	b.vod.chapters.Set([]bili.VideoChapter{{From: 1, To: 12}, {From: 12, To: 20}})
	a.setAudio(true)
	a.tabs.SetPlaying(b.id)
	a.jump(tabs.SectionHome)
	a.activate(b.id)
	if a.live.Peek() != b || !a.ctrl.AudioOnly.Peek() {
		t.Fatal("online tab reopened the stream")
	}
	a.ctrl.Pause()
	a.seek(seconds(2))
	v := ui.NewTester(a.watchModes, 100, 100)
	defer v.Close()
	if !a.stepChapter(1) || a.ctrl.Position.Peek() != seconds(12) {
		t.Fatal("next chapter")
	}
	a.chapterLoop.Set(1)
	a.ctrl.Position.Set(seconds(19.9))
	v.Advance(time.Second)
	if a.ctrl.Position.Peek() != seconds(12) {
		t.Fatal("wrap", a.ctrl.Position.Peek())
	}
}

func TestBatch3QueueSleepCapture(t *testing.T) {
	a := modeApp(t)
	q := []tabs.VideoSnapshot{catalog[0].snapshot(), catalog[1].snapshot(), catalog[2].snapshot()}
	a.setQueue("test", q)
	a.playQueued(q[2], false)
	id := a.tabs.PlayingID.Peek()
	a.cycleLoop()
	if !a.ctrl.Loop.Peek() {
		t.Fatal("single")
	}
	a.cycleLoop()
	if a.ctrl.Loop.Peek() || a.nextAt(id, 0).video.ID != q[0].ID {
		t.Fatal("list")
	}
	a.cycleLoop()
	n := a.nextAt(id, 0)
	if n.video.ID == q[2].ID || n == a.nextAt(id, 1) || n != a.nextAt(id, 0) {
		t.Fatal("shuffle")
	}
	dir := t.TempDir()
	t.Setenv("USERPROFILE", dir)
	t.Setenv("HOME", dir)
	v := ui.NewTester(a.View, 1100, 720)
	defer v.Close()
	dispatch := make(chan func(), 1)
	a.post = func(fn func()) { dispatch <- fn }
	v.Key(0, ui.KeyS)
	select {
	case fn := <-dispatch:
		fn()
	case <-time.After(3 * time.Second):
		t.Fatal("screenshot timeout")
	}
	paths, _ := filepath.Glob(filepath.Join(dir, "Pictures", "PiliFlow", "piliflow-*.png"))
	if len(paths) != 1 {
		t.Fatal("missing screenshot")
	}
	f, err := os.Open(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := png.Decode(f); err != nil {
		t.Fatal(err)
	}
	a.sleepTimer.Set(3)
	v.Advance(time.Millisecond)
	v.Advance(4 * time.Second)
	if a.sleepTimer.Peek() != 0 || a.ctrl.Status.Peek() != player.Paused {
		t.Fatal("timer", a.sleepTimer.Peek(), a.ctrl.Status.Peek())
	}
}

func TestBatch3SleepAtEnd(t *testing.T) {
	a := modeApp(t)
	a.open(catalog[0].snapshot(), true)
	a.open(catalog[1].snapshot(), false)
	a.ctrl.Pause()
	v := ui.NewTester(a.View, 920, 580)
	defer v.Close()
	a.sleepTimer.Set(-1)
	a.ctrl.Status.Set(player.Ended)
	v.Advance(time.Second)
	if a.sleepTimer.Peek() != 0 || !a.sleepStop {
		t.Fatal("sleep at end")
	}
	if _, ok := v.Find("即将播放"); ok {
		t.Fatal("countdown after sleep")
	}
	a.pipOpen.Set(true)
	v.Advance(time.Second)
	if _, ok := v.Find("回到主窗口"); !ok {
		t.Fatal("pip placeholder")
	}
}

func TestBatch3Subtitle(t *testing.T) {
	a, b, dispatch := batchPlayback(t)
	tracks := []bili.SubtitleTrack{{ID: 1, IsAI: true}, {ID: 2}}
	if preferredSubtitle(tracks, "prefer_human").ID != 2 || preferredSubtitle(tracks[:1], "auto").ID != 1 || preferredSubtitle(tracks, "off").ID != 0 || preferredSubtitle(tracks[:1], "prefer_human").ID != 0 {
		t.Fatal("subtitle preference")
	}
	path := filepath.Join(t.TempDir(), "sub.srt")
	if err := os.WriteFile(path, []byte("1\n00:00:01,000 --> 00:00:03,000\nHello"), 0600); err != nil {
		t.Fatal(err)
	}
	apply := func() func() {
		a.loadSubtitle(b, path)
		select {
		case f := <-dispatch:
			return f
		case <-time.After(3 * time.Second):
			t.Fatal("subtitle timeout")
			return nil
		}
	}
	late := apply()
	a.selectSubtitle(b, bili.SubtitleTrack{})
	late()
	if b.vod.activeSub.Peek() != 0 {
		t.Fatal("late local subtitle replaced selection")
	}
	apply()()
	if b.vod.activeSub.Peek() != -1 || cueLookup(b.vod.subCues.Peek())(2) != "Hello" {
		t.Fatal("local subtitles")
	}
}

func TestBatch3Privacy(t *testing.T) {
	a := modeApp(t)
	a.change(func(c *store.Config) {
		c.Player.Incognito = true
		c.Filter.BlockedKeywords = []string{"HELLO"}
		c.Filter.BlockedAuthorMIDs = []int64{42}
	})
	a.dismissVideo(tabs.VideoSnapshot{BVID: "BV2"})
	for _, v := range []tabs.VideoSnapshot{{Title: "hello"}, {Author: "Hello"}, {AuthorMID: 42}, {BVID: "BV2"}} {
		if !a.blocked(v) {
			t.Fatal(v)
		}
	}
	if a.blocked(tabs.VideoSnapshot{BVID: "BV1"}) {
		t.Fatal("unrelated")
	}
	a.recordQuery("abc")
	a.open(catalog[0].snapshot(), true)
	if len(a.history)+len(a.searchHistory.Peek()) != 0 {
		t.Fatal("private history")
	}
	online, b, _ := batchPlayback(t)
	online.change(func(c *store.Config) { c.Player.Incognito = true; c.Player.ReportHistory = true })
	online.auth.Set(AuthSnapshot{Status: AuthSignedIn})
	b.vod.dmCID = 1
	b.stream.Set(&streamInfo{})
	online.seek(seconds(5))
	online.heartbeat(b, true)
	if online.lastHeartbeat != nil || b.vod.lastSec != 0 {
		t.Fatal("private heartbeat")
	}
}

func TestBatch3Capture(t *testing.T) {
	a := modeApp(t)
	v := ui.NewTester(a.shortcutSettings, 780, 1050)
	defer v.Close()
	if err := v.Click("播放 / 暂停快捷键"); err != nil {
		t.Fatal(err)
	}
	v.Key(0, ui.KeyBracketLeft)
	if a.key("play_pause") != ui.KeyBracketLeft {
		t.Fatal("capture", a.binding("play_pause"))
	}
	if err := v.Click("播放 / 暂停快捷键"); err != nil {
		t.Fatal(err)
	}
	v.Key(0, ui.KeyEscape)
	v.Key(0, ui.KeyC)
	if a.key("play_pause") != ui.KeyBracketLeft {
		t.Fatal("escape")
	}
}

func TestBatch3ChapterUI(t *testing.T) {
	a, b, _ := batchPlayback(t)
	a.setAudio(true)
	b.vod.chapters.Set([]bili.VideoChapter{{From: 0, To: 10, Content: "序曲"}, {From: 10, To: 20, Content: "尾声"}})
	v := ui.NewTester(func() { a.musicStage(b.id, theme.ResolveCinema()) }, 920, 580)
	defer v.Close()
	if err := v.Click("尾声"); err != nil {
		t.Fatal(err)
	}
	if a.ctrl.Position.Peek() < seconds(10) {
		t.Fatal("track seek")
	}
	if err := v.Click("单段循环"); err != nil {
		t.Fatal(err)
	}
	if a.chapterLoop.Peek() < 0 {
		t.Fatal("loop click")
	}
}

func TestBatch3Cookie(t *testing.T) {
	a := modeApp(t)
	a.SetBili(bili.NewClient(), nil)
	// Never touch the system credential store or make a network request.
	a.stopSession()
	if a.cookieLogin("bili_jct=abc") {
		t.Fatal("accepted invalid cookie")
	}
	cookies, err := bili.ParseCookieString("Cookie: SESSDATA=abc; DedeUserID=12")
	if err != nil {
		t.Fatal(err)
	}
	a.bili.SetCookies(cookies)
	a.loadAccount(true)
	if !a.auth.Peek().IsBooting() || a.bili.Cookies().SESSDATA != "abc" {
		t.Fatal("verification transition")
	}
	if !a.expireAuth(&bili.APIError{Code: -101}) || a.auth.Peek().Status != AuthExpired {
		t.Fatal("expired")
	}
}
