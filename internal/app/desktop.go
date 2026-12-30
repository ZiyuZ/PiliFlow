package app

import (
	"context"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/resources"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type desktopController struct {
	tray     *mygo.Tray
	pip      *mygo.Window
	syncSeek func()
	pipOpen  *ui.Signal[bool]
	artwork  map[string][]byte
}

func newDesktopController() desktopController {
	return desktopController{
		pipOpen: ui.NewSignal(false),
	}
}

func (a *App) showWindow() {
	if a.win == nil {
		return
	}
	a.win.Show()
	a.win.Restore()
	a.win.Focus()
	if id := a.tabs.PlayingID.Peek(); id != "" && id == a.tabs.ActiveID.Peek() {
		a.ctrl.SetAudioOnly(a.audioMode.Peek())
		if b := a.live.Peek(); b != nil && b.isLive() {
			a.connectLiveChat(b)
		}
	}
}

func (a *App) attachDesktop() func() {
	closed := false
	run := func(f func()) {
		mygo.RunOnMain(func() {
			if !closed {
				f()
			}
		})
	}
	item := func(label string, f func()) *mygo.MenuItem {
		return &mygo.MenuItem{Label: label, Click: func(*mygo.MenuItem, *mygo.Window) { run(f) }}
	}
	menu := mygo.NewMenu([]*mygo.MenuItem{
		item("显示主窗口", a.showWindow), item("播放 / 暂停", a.togglePlaying),
		mygo.Separator(), item("退出 PiliFlow", mygo.App.Quit),
	})
	tray, err := mygo.NewTray(mygo.TrayOptions{ID: "piliflow", ToolTip: "PiliFlow", Icon: resources.IconPNG, Menu: menu})
	if err != nil {
		log.Printf("tray: %v", err)
	} else {
		a.tray = tray
		tray.OnClick(func() { run(a.showWindow) })
	}
	a.win.OnClose(func(e *mygo.CloseEvent) {
		if !e.Quitting && a.cfg.Peek().Navigation.CloseBehavior == "tray" && a.tray != nil {
			e.PreventDefault()
			a.remember()
			a.win.Hide()
			if a.tabs.PlayingID.Peek() != "" {
				a.background()
			}
		}
	})
	offInstance := mygo.App.OnSecondInstance(func(args []string, wd string) { run(func() { a.handleSecondInstance(args, wd) }) })
	offCommand := mygo.NowPlaying.OnCommand(func(cmd mygo.MediaCommand, pos time.Duration) { run(func() { a.mediaCommand(cmd, pos) }) })
	stopMedia := a.attachNowPlaying()
	return func() {
		closed = true
		offInstance()
		offCommand()
		stopMedia()
		if a.tray != nil {
			a.tray.Destroy()
			a.tray = nil
		}
	}
}

func (a *App) mediaCommand(cmd mygo.MediaCommand, pos time.Duration) {
	id := a.tabs.PlayingID.Peek()
	if id == "" {
		return
	}
	switch cmd {
	case mygo.MediaPlay:
		a.userPlay()
	case mygo.MediaPause, mygo.MediaStop:
		a.userPause()
	case mygo.MediaNext:
		a.next(id)
	case mygo.MediaPrevious:
		if a.stepContinuous(-1) {
			return
		}
		if a.undoAdvance() || a.stepChapter(-1) {
			return
		}
		q := a.queueVideos()
		current := a.video(id)
		if i := queueIndex(q, current.ID); i > 0 && (a.audioMode.Peek() || len(a.queue.Peek()) > 0 || len(a.defaultEpisodes(id)) > 0) {
			a.playQueued(q[i-1], a.tabs.Drawer(id).Open)
			return
		}
		if (!a.audioMode.Peek() || len(a.chapters()) < 2) && a.ctrl.Position.Peek() > 3*time.Second {
			a.seek(0)
			return
		}
		var prev tabs.TabID
		for _, t := range a.tabs.Tabs.Peek() {
			if t.ID == id {
				break
			}
			if t.Kind == tabs.KindVideo {
				prev = t.ID
			}
		}
		if prev != "" {
			a.playTab(prev, false)
		}
	case mygo.MediaSeek:
		a.seek(pos)
	}
}

func playbackState(st player.BackendStatus) mygo.PlaybackState {
	switch st {
	case player.Playing:
		return mygo.PlaybackPlaying
	case player.Paused:
		return mygo.PlaybackPaused
	default:
		return mygo.PlaybackStopped
	}
}

func (a *App) attachNowPlaying() func() {
	c := a.ctrl
	var cover string
	var coverTab tabs.TabID
	var art []byte
	var cancel context.CancelFunc
	closed := false
	publish := func() {
		src := c.Source.Peek()
		commands := mygo.MediaPlay | mygo.MediaPause | mygo.MediaStop
		if src.Kind != player.KindLive {
			commands |= mygo.MediaNext | mygo.MediaPrevious | mygo.MediaSeek
		}
		title, artist, cover := src.Title, src.Author, art
		if a.cfg.Peek().Player.Incognito {
			title, artist, cover = "PiliFlow", "", nil
		}
		mygo.NowPlaying.Set(mygo.NowPlayingInfo{
			Title: title, Artist: artist, Album: "PiliFlow", Artwork: cover,
			Duration: c.Duration.Peek(), Position: c.Position.Peek(), Rate: c.Rate.Peek(), State: playbackState(c.Status.Peek()),
			Commands: commands,
		})
	}
	reset := func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
		art = nil
		cover, coverTab = "", ""
		mygo.NowPlaying.Clear()
	}
	a.syncSeek = func() {
		if a.tabs.PlayingID.Peek() != "" && c.Status.Peek() != player.Idle {
			mygo.NowPlaying.SetPlayback(playbackState(c.Status.Peek()), c.Position.Peek())
		}
	}
	// Tab list mutations (including a background close) must not republish
	// the artwork and transport metadata to Windows.
	type mediaInfo struct {
		id                   tabs.TabID
		status               player.BackendStatus
		title, artist, cover string
		kind                 player.MediaKind
		rate                 float64
		duration             time.Duration
		private              bool
	}
	ui.Watch(func() mediaInfo {
		id, src := a.tabs.PlayingID.Get(), c.Source.Get()
		return mediaInfo{id, c.Status.Get(), src.Title, src.Author, a.video(id).CoverURL, src.Kind, c.Rate.Get(), c.Duration.Get(), a.cfg.Get().Player.Incognito}
	}, func(info, _ mediaInfo) {
		id, status := info.id, info.status
		if closed {
			return
		}
		if id == "" || status == player.Idle {
			reset()
			return
		}
		url := info.cover
		if info.private {
			url = ""
		}
		if url != cover || id != coverTab {
			coverTab = id
			if cancel != nil {
				cancel()
			}
			cover, art = url, a.artwork[url]
			if url != "" && art == nil {
				ctx, stop := context.WithCancel(context.Background())
				cancel = stop
				var headers map[string]string
				if a.bili != nil {
					headers = a.bili.StreamHeaders()
				}
				go func() {
					data := fetchArtwork(ctx, url, headers)
					if len(data) == 0 || ctx.Err() != nil {
						return
					}
					mygo.RunOnMain(func() {
						if closed || ctx.Err() != nil || a.tabs.PlayingID.Peek() != id || a.video(id).CoverURL != url || c.Status.Peek() == player.Idle {
							return
						}
						a.cacheArtwork(url, data)
						art = data
						publish()
					})
				}()
			}
		}
		publish()
	})
	return func() { closed = true; a.syncSeek = nil; reset() }
}

func (a *desktopController) cacheArtwork(url string, data []byte) {
	if a.artwork == nil {
		a.artwork = make(map[string][]byte)
	}
	if len(a.artwork) >= 16 && a.artwork[url] == nil {
		for key := range a.artwork {
			delete(a.artwork, key)
			break
		}
	}
	a.artwork[url] = data
}

func fetchArtwork(ctx context.Context, url string, headers map[string]string) []byte {
	url = bili.AllowedMediaURL(url)
	if url == "" {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	client := http.Client{Transport: mediaClient.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Timeout: 10 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil
	}
	const limit = 8 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) > limit {
		return nil
	}
	return data
}

func (a *App) handleSecondInstance(args []string, wd string) {
	a.showWindow()
	for _, raw := range args {
		arg := strings.Trim(strings.TrimSpace(raw), "\"")
		if arg == "" || strings.HasPrefix(arg, "-") {
			continue
		}
		if t, ok := bili.ParseLink(arg); ok {
			a.openTarget(t)
			continue
		}
		if targetPrefix.MatchString(arg) && a.bili != nil {
			a.resolveInput(arg, false)
			continue
		}
		if !videoFileName(arg) || strings.Contains(arg, "://") {
			continue
		}
		if !filepath.IsAbs(arg) {
			arg = filepath.Join(wd, arg)
		}
		a.openLocalPath(arg, nil)
	}
}
