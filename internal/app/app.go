package app

import (
	"context"
	"log"
	"slices"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/danmaku"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type App struct {
	danmakuScorer                danmaku.Scorer
	scorerVersion                *ui.Signal[int]
	audioMode, pipOpen           *ui.Signal[bool]
	chapterLoop                  *ui.Signal[int]
	pip                          *mygo.Window
	sleepTimer                   *ui.Signal[int]
	sleepStop                    bool
	dismissedBVIDs               map[string]bool
	filterVersion                *ui.Signal[int]
	shuffleOrder                 []int
	shuffleCurrent               string
	tray                         *mygo.Tray
	syncSeek                     func()
	appliedHWDec, appliedQuality string

	followVersion map[int64]uint64
	followPending map[int64]bool
	lastHeartbeat <-chan struct{}
	users         map[tabs.TabID]*userSpaceState
	live          *ui.Signal[*playback]
	onlineState
	dynamicUnread          *ui.Signal[int]
	dynamicBaseline        string
	scheduleSessionSave    func()
	searchHistory          *ui.Signal[[]string]
	hot                    *ui.Signal[[]string]
	hotSession             context.Context
	watchOrder             *ui.Signal[string]
	paused, libraryBusy    *ui.Signal[bool]
	pauseGen               uint64
	watchLater             *ui.Signal[[]tabs.VideoSnapshot]
	queue                  *ui.Signal[[]tabs.VideoSnapshot]
	queueSource, queueSort *ui.Signal[string]
	queueOriginal          []tabs.VideoSnapshot
	win                    *mygo.Window
	cfg                    *ui.Signal[store.Config]
	path                   string
	tabs                   *tabs.Manager
	ctrl                   *player.Controller
	full, diag, top, edge  *ui.Signal[bool]
	queries                map[tabs.TabID]string
	auth                   *ui.Signal[AuthSnapshot]
	loginOpen              *ui.Signal[bool]
	settingsPage           *ui.Signal[int]
	category               *ui.Signal[int]
	history                []tabs.VideoSnapshot
	scroll                 map[tabs.BrowseSection]*ui.ScrollState
	strip, catStrip        *ui.ScrollState
	tabOrigin              map[tabs.TabID]tabs.TabID
	onClose                func()
}

func New(cfg store.Config, path string, m *tabs.Manager, factory func() player.Backend) *App {
	if factory == nil {
		factory = func() player.Backend { return player.NewMockBackend() }
	}
	a := &App{auth: ui.NewSignal(AuthSnapshot{Status: AuthGuest}), loginOpen: ui.NewSignal(false), cfg: ui.NewSignalFunc(cfg, nil), path: path, tabs: m, ctrl: player.NewController(factory()), full: ui.NewSignal(false), diag: ui.NewSignal(false), top: ui.NewSignal(false), edge: ui.NewSignal(false), queries: make(map[tabs.TabID]string), settingsPage: ui.NewSignal(0), category: ui.NewSignal(0), scroll: make(map[tabs.BrowseSection]*ui.ScrollState), strip: ui.NewScrollState()}
	a.scorerVersion = ui.NewSignal(0)
	a.audioMode = ui.NewSignal(false)
	a.pipOpen = ui.NewSignal(false)
	a.chapterLoop = ui.NewSignal(-1)
	a.sleepTimer = ui.NewSignal(0)
	a.dismissedBVIDs = make(map[string]bool)
	a.filterVersion = ui.NewSignal(0)
	a.catStrip = ui.NewScrollState()
	a.tabOrigin = make(map[tabs.TabID]tabs.TabID)
	a.dynamicUnread = ui.NewSignal(0)
	a.followVersion = make(map[int64]uint64)
	a.followPending = make(map[int64]bool)
	a.users = make(map[tabs.TabID]*userSpaceState)
	a.live = ui.NewSignal((*playback)(nil))
	a.searchHistory = ui.NewSignalFunc([]string(nil), nil)
	a.hot = ui.NewSignalFunc([]string(nil), nil)
	a.watchOrder = ui.NewSignal("默认顺序")
	a.paused = ui.NewSignal(false)
	a.libraryBusy = ui.NewSignal(false)
	a.watchLater = ui.NewSignalFunc(savedVideos(), nil)
	a.queue = ui.NewSignalFunc([]tabs.VideoSnapshot(nil), nil)
	a.queueSource = ui.NewSignal("")
	a.queueSort = ui.NewSignal("default")
	a.appearance(cfg)
	a.ctrl.SetVolume(cfg.Player.Volume)
	if cfg.Player.Muted != a.ctrl.Muted.Peek() {
		a.ctrl.ToggleMute()
	}
	a.resetRate()
	return a
}

func (a *App) resetRate() {
	p := a.cfg.Peek().Player
	if p.RememberRate {
		a.ctrl.SetRate(p.PlaybackRate)
	} else {
		a.ctrl.SetRate(1)
	}
}

// Temporary gesture overrides go directly to the controller.
func (a *App) chooseRate(rate float64) {
	a.ctrl.SetRate(rate)
	if a.cfg.Peek().Player.RememberRate {
		a.change(func(c *store.Config) { c.Player.PlaybackRate = rate })
	}
}

func (a *App) appearance(cfg store.Config) {
	a.syncLoop()
	theme.Appearance.Set(map[string]theme.Mode{"light": theme.ModeLight, "dark": theme.ModeDark}[cfg.Appearance.Theme])
	theme.AccentChoice.Set(cfg.Appearance.AccentColor)
	theme.LiteMode.Set(cfg.Appearance.LiteMode)
	theme.ReduceMotion.Set(cfg.Appearance.ReduceMotion || cfg.Appearance.LiteMode)
	a.tabs.SetPolicies(cfg.Navigation.NewTabPosition, cfg.Navigation.CloseFocus)
	// Avoid reconfiguring the active decoder for unrelated settings changes.
	if mode := cfg.Player.HardwareDecode; mode != a.appliedHWDec {
		a.ctrl.SetHWDec(mode)
		a.appliedHWDec = mode
	}
	if quality := effectiveRenderQuality(cfg); quality != a.appliedQuality {
		a.ctrl.SetRenderQuality(quality)
		a.appliedQuality = quality
	}
}

func effectiveRenderQuality(cfg store.Config) string {
	if cfg.Appearance.LiteMode {
		return "lite"
	}
	return cfg.Player.RenderQuality
}

func (a *App) change(fn func(*store.Config)) {
	c := a.cfg.Peek()
	fn(&c)
	a.cfg.Set(c)
	a.appearance(c)
	if a.tabs.ActiveID.Peek() == tabs.BrowseTabID && a.tabs.PlayingID.Peek() != "" {
		a.background()
	}
	if a.path != "" {
		if err := store.Save(a.path, c); err != nil {
			log.Print(err)
		}
	}
}

func (a *App) SetOnClose(fn func()) { a.onClose = fn }

func (a *App) Run() {
	if a.bili != nil {
		a.restoreSession()
	}
	a.win = mygo.NewWindow(mygo.WindowOptions{Title: "PiliFlow", Width: 1320, Height: 820, MinWidth: 920, MinHeight: 580, StateKey: "main", TitleBarStyle: mygo.TitleBarHidden, HideWindowButtons: true, Content: ui.View(a.View)})
	a.win.OnResize(func() { a.full.Set(a.win.IsFullScreen()) })
	shutdown := a.attachDesktop()
	a.win.OnClosed(func() {
		if b := a.live.Peek(); b != nil && b.room != nil {
			b.cancel()
		}
		a.closePip()
		shutdown()
		a.remember()
		if a.lastHeartbeat != nil {
			select {
			case <-a.lastHeartbeat:
			case <-time.After(1500 * time.Millisecond):
			}
		}
		if a.bili != nil {
			a.stopSession()
			if a.lastWrite != nil {
				<-a.lastWrite
			}
		}
		if a.onClose != nil {
			a.onClose()
		}
		_ = a.ctrl.Close()
	})
}

func (a *App) fullscreen() {
	v := !a.full.Peek()
	a.full.Set(v)
	if a.win != nil {
		a.win.SetFullScreen(v)
	}
}

func (a *App) background() {
	if b := a.live.Peek(); b != nil && b.room != nil && b.cancelChat != nil {
		b.cancelChat()
		b.cancelChat = nil
	}
	if a.pipOpen.Peek() {
		return
	}
	if !a.audioMode.Peek() && !a.cfg.Peek().Player.BackgroundAudioOnly {
		a.ctrl.Pause()
	}
	a.ctrl.SetAudioOnly(true)
}

func (a *App) remember() {
	if b := a.live.Peek(); b != nil && b.room != nil {
		return
	}
	a.heartbeat(a.live.Peek(), true)
	if b := a.live.Peek(); b != nil && (b.stream.Peek() == nil || b.stream.Peek().err != nil) {
		return
	}
	if id := a.tabs.PlayingID.Peek(); id != "" {
		a.tabs.UpdateVideo(id, func(v *tabs.VideoSnapshot) {
			v.PositionSec = a.ctrl.Position.Peek().Seconds()
			if d := a.ctrl.Duration.Peek(); d > 0 {
				v.DurationSec = d.Seconds()
			}
			if a.cfg.Peek().Player.Incognito {
				return
			}
			for i := range a.history {
				if a.history[i].ID == v.ID {
					a.history[i] = *v
					break
				}
			}
		})
	}
}

func (a *App) jump(sec tabs.BrowseSection) {
	if a.full.Peek() {
		a.fullscreen()
	}
	a.remember()
	a.tabs.JumpToBrowse(sec)
	if sec == tabs.SectionDynamic && a.auth.Peek().IsSignedIn() && a.dynamicUnread.Peek() > 0 {
		a.refreshDynamic()
	}
	if a.tabs.PlayingID.Peek() != "" {
		a.background()
	}
}

func (a *App) open(v tabs.VideoSnapshot, front bool) {
	id := a.tabs.OpenVideo(v, false)
	if front {
		a.activate(id)
	}
}

func (a *App) activate(id tabs.TabID) {
	if id == tabs.BrowseTabID {
		a.jump(a.tabs.BrowseSec.Peek())
		return
	}
	t, ok := a.tabs.TabByID(id)
	if ok && (t.Kind == tabs.KindNewTab || t.Kind == tabs.KindUser) {
		if a.full.Peek() {
			a.fullscreen()
		}
		a.remember()
		a.tabs.Activate(id)
		if a.tabs.PlayingID.Peek() != "" {
			a.background()
		}
		return
	}
	if !ok || t.Video == nil {
		return
	}
	a.tabs.Activate(id)
	a.ctrl.SetAudioOnly(a.audioMode.Peek())
	if a.tabs.PlayingID.Peek() == id {
		if t.Video.IsLive && a.bili != nil {
			if b := a.live.Peek(); b != nil && b.id == id && b.room != nil {
				a.connectLiveChat(b)
				a.ctrl.Play()
			} else {
				a.startLivePlayback(id, *t.Video)
			}
			return
		}
		if b := a.live.Peek(); b != nil && b.id == id && (a.audioMode.Peek() || a.pipOpen.Peek()) {
			return
		}
		if a.bili != nil && onlineID(*t.Video) != "" {
			if a.live.Peek() != nil {
				a.remember()
			}
			a.startPlayback(id, a.video(id))
		}
		return
	}
	a.remember()
	v := *t.Video
	a.chapterLoop.Set(-1)
	if !v.IsLive && !a.paused.Peek() && !a.cfg.Peek().Player.Incognito {
		a.history = append([]tabs.VideoSnapshot{v}, slices.DeleteFunc(a.history, func(old tabs.VideoSnapshot) bool { return old.ID == v.ID })...)
	}
	a.tabs.SetPlaying(id)
	a.resetRate()
	a.syncLoop()
	if v.IsLive && v.RoomID > 0 && a.bili != nil {
		a.startLivePlayback(id, v)
		return
	}
	if a.bili != nil && onlineID(v) != "" {
		a.startPlayback(id, v)
		return
	}
	a.endPlayback()
	src := player.MediaSource{ID: v.ID, Title: v.Title, Author: v.Author, PathOrURL: v.LocalPath, AspectRatio: aspect(v.ID), Duration: time.Duration(v.DurationSec * float64(time.Second)), StartAt: time.Duration(v.PositionSec * float64(time.Second))}
	if err := a.ctrl.Load(src); err != nil {
		log.Print(err)
	}
}

func (a *App) closeTab(id tabs.TabID) {
	t, _ := a.tabs.TabByID(id)
	origin := a.tabOrigin[id]
	playingID := a.tabs.PlayingID.Peek()
	playing := id == playingID
	active := id == a.tabs.ActiveID.Peek()
	if playing {
		a.remember()
	}
	if !a.tabs.Close(id) {
		return
	}
	delete(a.tabOrigin, id)
	a.dropUser(id)
	delete(a.queries, id)
	if f := a.searches[id]; f != nil {
		f.reset()
	}
	delete(a.searches, id)
	if playing {
		a.endPlayback()
		a.closePip()
		a.ctrl.Stop()
	}
	if active {
		next := a.tabs.ActiveID.Peek()
		if t.Kind == tabs.KindNewTab || t.Kind == tabs.KindUser {
			next = tabs.BrowseTabID
			if from, ok := a.tabs.TabByID(origin); ok && (from.Kind != tabs.KindVideo || origin == playingID) {
				next = origin
			}
		}
		a.activate(next)
	}
}

func (a *App) View() {
	ctx := ui.Current()
	a.toast = ctx.Toast
	a.watchModes()
	if a.bili != nil {
		ui.Watch(a.ctrl.Status.Get, func(status, _ player.BackendStatus) {
			if status == player.Error {
				a.recoverStream(a.live.Peek(), a.loadPart)
			}
			if status == player.Paused {
				a.heartbeat(a.live.Peek(), true)
			}
		})
		ui.Watch(a.ctrl.Position.Get, func(pos, _ time.Duration) {
			if b := a.live.Peek(); b != nil && b.room == nil && b.stream.Peek() != nil {
				a.heartbeat(b, false)
				a.fetchSegments(b, pos.Seconds())
			}
		})
	}
	ui.Shortcut(ui.Ctrl, ui.KeyT, a.newTab)
	ui.Shortcut(ui.Ctrl, ui.KeyW, func() { a.closeTab(a.tabs.ActiveID.Peek()) })
	ui.Shortcut(ui.Ctrl, ui.Key1, func() { a.jump(a.tabs.BrowseSec.Peek()) })
	ui.Shortcut(ui.Ctrl|ui.Shift, ui.KeyT, func() {
		if id, ok := a.tabs.ReopenClosed(); ok {
			a.activate(id)
		}
	})
	type appearance struct {
		p       theme.Palette
		reduced bool
		tokens  theme.Tokens
		accent  string
		lite    bool
	}
	ui.Effect(func() {
		accent := ctx.Theme().Accent
		if accent.IsSet() && accent != theme.SystemAccent.Peek() {
			ctx.Post(func() { theme.SystemAccent.Set(accent) })
		}
	})
	ui.DynamicOn(func() appearance {
		desktop := ctx.Theme()
		return appearance{theme.Resolve(desktop.Dark), theme.ReduceMotion.Get(), theme.Current.Get(), theme.AccentChoice.Get(), theme.LiteMode.Get()}
	}, func(k appearance) {
		p := k.p
		ui.Themed(ui.Untrack(p.Theme)).Style(s.Size(s.Fill), s.Overflow(s.Clip)).Children(func() {
			video := func() bool { t, ok := a.tabs.ActiveTab(); return ok && t.Kind == tabs.KindVideo }
			hideTop := func() bool {
				return video() && (a.full.Get() || a.cfg.Get().Navigation.AutoHideTitleBarInVideo && a.ctrl.Status.Get() == player.Playing)
			}
			hideRail := func() bool {
				return video() && (a.full.Get() || a.cfg.Get().Navigation.AutoHideRailInVideo && a.ctrl.Status.Get() == player.Playing)
			}
			// MyGo only ticks the engine while a Video element is attached.
			ui.Show(func() bool {
				return !a.pipOpen.Get() && a.tabs.PlayingID.Get() != "" && (a.audioMode.Get() || !video())
			}, func() {
				ui.Video(a.ctrl.VideoPlayer()).Style(s.Position(s.Absolute), s.Size(1), s.Opacity(0))
			})
			a.rail(p, hideRail, hideTop)
			ui.Row().Style(s.Size(s.Fill),
				s.When(func() bool { return !hideTop() }, s.PaddingTop(theme.TitleBarHeight)),
				s.When(func() bool { return !hideRail() }, s.PaddingLeft(theme.RailWidth))).Children(func() {
				ui.DynamicOn(a.tabs.ActiveID.Get, func(id tabs.TabID) {
					if id == tabs.BrowseTabID {
						ui.DynamicOn(a.tabs.BrowseSec.Get, func(sec tabs.BrowseSection) { a.browse(p, sec) })
					} else if ui.Untrack(func() bool { t, _ := a.tabs.TabByID(id); return t.Kind == tabs.KindNewTab }) {
						a.newTabView(p, id)
					} else if ui.Untrack(func() bool { t, _ := a.tabs.TabByID(id); return t.Kind == tabs.KindUser }) {
						a.userSpace(id, p)
					} else {
						a.playerView(id)
					}
				})
			})
			a.titlebar(p, hideTop)
			a.accountDialog(p)
		})
	})
}
