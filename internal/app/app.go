package app

import (
	"context"
	"log"
	"net/http"
	"reflect"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/filter"
	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type App struct {
	lastRate        float64
	viewing         *ui.Signal[map[string]map[string]store.ViewingDay]
	bookmarkVideos  map[string]store.SavedVideo
	savedHistory    store.SessionHistory
	otherHistories  map[string]store.SessionHistory
	bookmarks       *ui.Signal[map[string][]store.Bookmark]
	inbox           *inboxState
	bgm             *bangumiState
	libraryKind     *ui.Signal[int]
	libraryFeed     *feed
	quick           *ui.Signal[bool]
	linkGen         uint64
	pendingComment  map[tabs.TabID]commentTarget
	linkJump        map[tabs.TabID]bili.LinkTarget
	coldID          tabs.TabID
	reading         *ui.Signal[*playback]
	coldGeneration  uint64
	startupNotices  []string
	lifetime        context.Context
	endLifetime     context.CancelFunc
	finish          func(func())
	galleryID       uint64
	mpvSetup        *mpvSetup
	nav             navHistory
	dynamicComments *ui.Signal[*dynamicDiscussion]
	savingImage     *ui.Signal[bool]
	copyingImage    bool
	imageClient     *http.Client
	update          updateController
	authController
	feedController
	queueController
	desktopController
	audioMode                    *ui.Memo[bool]
	chapterLoop                  *ui.Signal[int]
	sleepTimer                   *ui.Signal[int]
	sleepStop                    bool
	loopRange                    *ui.Signal[loopRange]
	appliedHWDec, appliedQuality string

	pooled        bool
	warmPlaybacks map[tabs.TabID]*playback

	media         mediaMemory
	tabData       map[tabs.TabID]*videoTabData
	resources     *videoResources
	slowHosts     slowHosts
	workingRoutes routePreference
	warmTimers    map[tabs.TabID]*time.Timer
	warmOrder     []tabs.TabID // inactive sessions, oldest first
	playIntent    map[tabs.TabID]playIntent
	lastHeartbeat <-chan struct{}
	live          *ui.Signal[*playback]
	onlineState
	scheduleSessionSave   func()
	prepareSessionWrite   func() func() error
	win                   *mygo.Window
	cfg                   *ui.Signal[store.Config]
	path                  string
	cfgSaver              *store.Saver[store.Config]
	tabs                  *tabs.Manager
	picture               *ui.Signal[pictureView]
	ctrl                  *player.Controller
	playLog               playbackLog
	full, diag, top, edge *ui.Signal[bool]
	compiledFilter        *ui.Signal[*filter.Engine]
	article               *ui.Signal[bili.LinkTarget]
	imageLightbox         *ui.Signal[lightboxState]
	imageCache            w.ImageViewerCache
	settingsPage          *ui.Signal[int]
	settingTarget         *ui.Signal[settingHit]
	danmakuFonts          *ui.Signal[[]string]
	scroll                map[tabs.BrowseSection]*ui.ScrollState
	strip, verticalStrip  *ui.ScrollState
	filterStrips          map[tabs.BrowseSection]*ui.ScrollState
	tabCue                *ui.Signal[*tabCue]
	hoveredCard           *ui.Signal[*cardAction]
	pointer               ui.Point
	tabOrigin             map[tabs.TabID]tabs.TabID
	onClose               func()
}

func New(cfg store.Config, path string, m *tabs.Manager, factory func() player.Backend) *App {
	if factory == nil {
		factory = func() player.Backend { return player.NewMockBackend() }
	}
	backend := factory()
	_, pooled := backend.(*player.PoolBackend)
	a := &App{
		pooled:        pooled,
		reading:       ui.NewSignal((*playback)(nil)),
		linkJump:      make(map[tabs.TabID]bili.LinkTarget),
		warmPlaybacks: make(map[tabs.TabID]*playback),

		warmTimers:        make(map[tabs.TabID]*time.Timer),
		playIntent:        make(map[tabs.TabID]playIntent),
		compiledFilter:    ui.NewSignal(filter.New(cfg.Filter)),
		update:            newUpdateController(),
		authController:    newAuthController(),
		feedController:    newFeedController(),
		queueController:   newQueueController(),
		desktopController: newDesktopController(),
		cfg:               ui.NewSignalFunc(cfg, nil), path: path, tabs: m,
		ctrl: player.NewController(backend), picture: ui.NewSignal(pictureView{}),
		full: ui.NewSignal(false), diag: ui.NewSignal(false), top: ui.NewSignal(false), edge: ui.NewSignal(false),
		article:       ui.NewSignal(bili.LinkTarget{}),
		imageLightbox: ui.NewSignalFunc(lightboxState{}, nil),
		settingsPage:  ui.NewSignal(0), settingTarget: ui.NewSignal(settingHit{}),
		scroll:        make(map[tabs.BrowseSection]*ui.ScrollState),
		strip:         ui.NewScrollState(),
		verticalStrip: ui.NewScrollState(),
		filterStrips:  make(map[tabs.BrowseSection]*ui.ScrollState),
		tabCue:        ui.NewSignal((*tabCue)(nil)),
		hoveredCard:   ui.NewSignal((*cardAction)(nil)),
		tabOrigin:     make(map[tabs.TabID]tabs.TabID),
	}

	a.lifetime, a.endLifetime = context.WithCancel(context.Background())
	a.media.reset()
	a.tabData = make(map[tabs.TabID]*videoTabData)
	a.resources = newVideoResources()
	a.finish = func(fn func()) { go fn() }
	a.viewing = ui.NewSignalFunc(make(map[string]map[string]store.ViewingDay), nil)
	a.bookmarks = ui.NewSignalFunc(make(map[string][]store.Bookmark), nil)
	a.pendingComment = make(map[tabs.TabID]commentTarget)
	a.inbox = newInbox()
	a.bgm = newBangumiState()
	a.libraryKind = ui.NewSignal(0)
	a.libraryFeed = newFeed()
	a.quick = ui.NewSignal(false)
	a.initHistory()
	a.dynamicComments = ui.NewSignal((*dynamicDiscussion)(nil))
	a.savingImage = ui.NewSignal(false)
	a.imageClient = mediaClient
	a.post = mygo.RunOnMain
	a.toast = func(string) {}
	a.cfgSaver = store.NewConfigSaver(path, 0, func(err error) { a.post(func() { a.toast("保存配置失败 · " + err.Error()) }) })
	a.audioMode = ui.NewMemo(func() bool {
		t, _ := m.TabByID(a.modeTab())
		return t.AudioOnly
	})
	a.chapterLoop = ui.NewSignal(-1)
	a.sleepTimer = ui.NewSignal(0)
	a.loopRange = ui.NewSignal(loopRange{})
	a.live = ui.NewSignal((*playback)(nil))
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
	a.lastRate = 0
	if r := a.videoRate(a.video(a.tabs.PlayingID.Peek())); r > 0 {
		a.ctrl.SetRate(r)
		return
	}
	if p.RememberRate {
		a.ctrl.SetRate(p.PlaybackRate)
	} else {
		a.ctrl.SetRate(1)
	}
}

// Temporary gesture overrides go directly to the controller.
func (a *App) chooseRate(rate float64) {
	a.ctrl.SetRate(rate)
	if a.cfg.Peek().Player.RememberRate && a.videoRate(a.video(a.tabs.PlayingID.Peek())) == 0 {
		a.change(func(c *store.Config) { c.Player.PlaybackRate = rate })
	}
}

func (a *App) appearance(cfg store.Config) {
	a.resizePool(effectiveKeepAlive(cfg))
	a.syncLoop()
	theme.Appearance.Set(map[string]theme.Mode{"light": theme.ModeLight, "dark": theme.ModeDark}[cfg.Appearance.Theme])
	theme.AccentChoice.Set(cfg.Appearance.AccentColor)
	theme.LiteMode.Set(cfg.Appearance.LiteMode)
	theme.SetMaterial(cfg.Player.OverlayMaterial, cfg.Player.GlassStrength)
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
	c := a.cfg.Peek().Clone()
	fn(&c)
	if !reflect.DeepEqual(a.cfg.Peek().Filter, c.Filter) {
		a.compiledFilter.Set(filter.New(c.Filter))
	}
	nav := a.cfg.Peek().Navigation
	privateChanged := a.cfg.Peek().Player.Incognito != c.Player.Incognito
	if privateChanged && c.Player.Incognito {
		a.rememberPosition()
		a.rememberDynamic()
		a.saveHistory()
	}
	cloudChanged := a.cfg.Peek().Player.DanmakuCloud != c.Player.DanmakuCloud
	if a.cfg.Peek().Player.PreferredRoute != c.Player.PreferredRoute {
		a.slowHosts = nil
	}
	oldFilter := a.cfg.Peek().Filter
	needHomeMetadata := c.Filter.Scopes.Home && (c.Filter.HomeExemptFollowing && (!oldFilter.Scopes.Home || !oldFilter.HomeExemptFollowing) || len(c.Filter.HomeRegions) > 0 && (!oldFilter.Scopes.Home || len(oldFilter.HomeRegions) == 0))
	a.cfg.Set(c)
	if nav.HomeProtocol != c.Navigation.HomeProtocol || needHomeMetadata {
		a.recommendations = homeBatches{}
		if f := a.feeds[tabs.SectionHome]; f != nil {
			f.reset()
			a.tabs.BrowseScroll[tabs.SectionHome] = 0
			if scroll := a.scroll[tabs.SectionHome]; scroll != nil {
				scroll.ScrollTo(0, 0)
			}
			if a.tabs.BrowseSec.Peek() == tabs.SectionHome {
				a.reload(tabs.SectionHome)
			}
		}
	}
	if privateChanged {
		a.restoreHistory(a.savedHistory)
	}
	if cloudChanged {
		a.refreshCloudRules(false)
	}
	if !nav.ShowMessageBadge && c.Navigation.ShowMessageBadge {
		a.pollMessages(a.session)
	}
	if (!nav.ShowWatchLaterBadge && c.Navigation.ShowWatchLaterBadge) || (!nav.ShowFavoritesBadge && c.Navigation.ShowFavoritesBadge) {
		a.loadBadgeCounts()
	}
	if b := a.live.Peek(); c.Player.Incognito && b.isVOD() {
		b.vod.resumePromptSec.Set(0)
	}
	a.appearance(c)
	if a.tabs.ActiveID.Peek() == tabs.BrowseTabID && a.tabs.PlayingID.Peek() != "" {
		a.background()
	}
	a.cfgSaver.Schedule(c)
}

func (a *App) SetOnClose(fn func())               { a.onClose = fn }
func (a *App) SetShutdownRunner(run func(func())) { a.finish = run }

func (a *App) Run() {
	if a.bili != nil {
		a.restoreSession()
	}
	a.win = mygo.NewWindow(mygo.WindowOptions{Title: "PiliFlow", Width: 1320, Height: 820, MinWidth: 640, MinHeight: 400, StateKey: "main", TitleBarStyle: mygo.TitleBarHidden, HideWindowButtons: true, Content: ui.View(a.View)})
	a.win.OnResize(func() { a.full.Set(a.win.IsFullScreen()) })
	shutdown := a.attachDesktop()
	a.scheduleUpdateCheck()
	a.win.OnClosed(func() {
		a.update.stop()
		a.endLifetime()
		cfg, saver := a.cfg.Peek().Clone(), a.cfgSaver
		a.finish(func() {
			if err := saver.Close(cfg); err != nil {
				log.Print(err)
			}
		})
		if b := a.live.Peek(); b.isLive() {
			b.cancel()
		}
		a.closePip()
		shutdown()
		a.remember()
		a.clearWarm()
		if b := a.live.Peek(); b != nil {
			b.cancel()
		}
		heartbeat, write, stop := a.lastHeartbeat, a.lastWrite, a.stopSession
		a.finish(func() {
			if stop != nil {
				defer stop()
			}
			timeout := time.NewTimer(1500 * time.Millisecond)
			defer timeout.Stop()
			for heartbeat != nil || write != nil {
				select {
				case <-heartbeat:
					heartbeat = nil
				case <-write:
					write = nil
				case <-timeout.C:
					return
				}
			}
		})
		if a.onClose != nil {
			a.rememberDynamic()
			a.onClose()
		}
		a.ctrl.CloseAsync(a.finish)
	})
}

func (a *App) fullscreen() {
	v := !a.full.Peek()
	a.full.Set(v)
	if a.win != nil {
		a.win.SetFullScreen(v)
	}
}

func (a *App) backgroundAudio() bool {
	id := a.tabs.PlayingID.Peek()
	return a.audioMode.Peek() || id != "" && a.tabs.ActiveID.Peek() != id && !a.pipOpen.Peek() && a.cfg.Peek().Player.BackgroundAudioOnly
}

func (a *App) background() {
	if b := a.live.Peek(); b.isLive() && b.live.cancelChat != nil {
		b.live.cancelChat()
		b.live.cancelChat = nil
	}
	a.ctrl.SetAudioOnly(a.backgroundAudio())
	if !a.allowBackgroundPlayback() {
		a.ctrl.Pause()
	}
}

func (a *App) allowBackgroundPlayback() bool {
	return a.pipOpen.Peek() || a.audioMode.Peek() || a.cfg.Peek().Player.BackgroundAudioOnly
}

func (a *App) remember() {
	a.heartbeat(a.live.Peek(), true)
	a.rememberPosition()
}

// Capture the outgoing tab locally before changing identities or privacy mode.
func (a *App) rememberPosition() {
	if b := a.live.Peek(); b != nil && (b.isLive() || b.isPreview() || b.stream.Peek() == nil || b.stream.Peek().err != nil) {
		return
	}
	if id := a.tabs.PlayingID.Peek(); id != "" && id != a.coldID {
		a.rememberEnd(id)
		a.tabs.UpdateVideo(id, func(v *media.Video) {
			*v = a.checkpoint(*v)
			a.updateHistory(*v)
		})
	}
}

func (a *App) saveBrowseScroll(toVideo bool) {
	if a.tabs.ActiveID.Peek() != tabs.BrowseTabID {
		return
	}
	sec := a.tabs.BrowseSec.Peek()
	if sec == tabs.SectionDynamic && a.bili != nil {
		if toVideo {
			a.saveDynamicPosition()
		} else {
			a.rememberDynamic()
		}
		delete(a.tabs.BrowseScroll, sec)
		return
	}
	if scroll := a.scroll[sec]; sec != "" && scroll != nil {
		a.tabs.BrowseScroll[sec] = scroll.Y()
	}
}

func (a *App) jump(sec tabs.BrowseSection) {
	a.saveBrowseScroll(false)
	if a.full.Peek() {
		a.fullscreen()
	}
	a.remember()
	a.tabs.JumpToBrowse(sec)
	a.closeReading()
	a.recordNav(navEntry{tabs.BrowseTabID, sec})
	if sec == tabs.SectionDynamic && a.auth.Peek().IsSignedIn() && a.dynamicUnread.Peek() > 0 && a.feeds[sec] != nil && a.social.source.Peek() == (dynamicSource{}) {
		if d := a.feeds[sec].state.Peek(); d == nil || !d.loading {
			a.refreshDynamic()
		}
	}
	if a.tabs.PlayingID.Peek() != "" {
		a.background()
	}
}

func (a *App) open(v media.Video, front bool) {
	a.openFrom(v, front, "")
}

func (a *App) openFrom(v media.Video, front bool, cover string) {
	before := len(a.tabs.Tabs.Peek())
	id := a.openVideoTab(v)
	if front {
		a.activate(id)
	} else {
		a.noteBackground(id, before, cover)
	}
}

func (a *App) activate(id tabs.TabID) {
	a.focusTab(id, false)
}

// Navigation can leave audio with the previous tab. Explicit playback
// commands (including queue advances and timed links) always take over.
func (a *App) focusTab(id tabs.TabID, play bool) {
	a.cancelTabClose(id)
	if id == tabs.BrowseTabID {
		a.jump(a.tabs.BrowseSec.Peek())
		return
	}
	t, ok := a.tabs.TabByID(id)
	if !ok {
		return
	}
	a.saveBrowseScroll(t.Kind == tabs.KindVideo)
	a.recordNav(navEntry{tabID: id})
	// A finished tab without a resident player needs only its cover and drawer.
	// Explicit playback and timestamp links still acquire a slot immediately.
	ended := !play && id != a.tabs.PlayingID.Peek() && a.tabFinished(t)
	if ended {
		a.playIntent[id] = finished
	}
	read := t.Video != nil && !play && (a.keepPlayingWhileReading(id) || ended && !a.ctrl.HasWarmSlot(string(id)))
	if read || t.Kind == tabs.KindNewTab || t.Kind == tabs.KindUser {
		if !ended && a.full.Peek() {
			a.fullscreen()
		}
		if a.tabs.ActiveID.Peek() == a.tabs.PlayingID.Peek() {
			a.remember()
		}
		a.tabs.Activate(id)
		if read {
			a.readVideo(id, *t.Video)
		} else {
			a.closeReading()
		}
		if a.tabs.PlayingID.Peek() != "" {
			a.background()
		}
		return
	}
	if t.Video == nil {
		return
	}
	a.tabs.Activate(id)
	// Let playback take ownership of the drawer data before cleanup.
	defer a.closeReading()
	if t.AudioOnly && a.pipOpen.Peek() {
		a.closePip()
	}
	// Wait for the DLL before dispatching a real source.
	if m := a.mpvSetup; m != nil && m.missing.Peek() {
		a.openMPVManager()
		return
	}
	v := *t.Video
	if a.coldID == id && a.tabs.PlayingID.Peek() == id {
		return
	}
	if a.tabs.PlayingID.Peek() == id {
		a.ctrl.SetAudioOnly(a.audioMode.Peek())
		b := a.live.Peek()
		if (b == nil && (a.bili == nil || (!v.IsLive && !v.IsOnlineVideo()))) || (b != nil && b.id == id && b.ctx.Err() == nil && (b.stream.Peek() == nil || b.stream.Peek().err == nil)) {
			if b.isLive() {
				a.connectLiveChat(b)
			}
			a.restorePlay(id)
			return
		}
		a.endPlayback()
		a.ctrl.DropSlot(string(id))
	} else {
		a.remember()
		a.parkPlayback()
	}
	a.chapterLoop.Set(-1)
	a.startedTab = ""
	if _, ok := a.playIntent[id]; !ok {
		a.playIntent[id] = resumeOnReturn
	}
	a.tabs.SetPlaying(id)
	a.resetRate()
	a.syncLoop()
	if a.activatePlayback(id, v) {
		return
	}
	if a.useNextLoad(id, v) {
		return
	}
	if v.LocalPath != "" || a.bili != nil && (v.IsLive || v.IsOnlineVideo()) {
		if a.prepareColdSlot(id) {
			return
		}
	}
	a.startMedia(id, v)
}

func (a *App) startMedia(id tabs.TabID, v media.Video) {
	if v.IsLive && v.RoomID > 0 && a.bili != nil {
		a.startLivePlayback(id, v)
		return
	}
	if a.bili != nil && v.IsOnlineVideo() {
		a.startPlayback(id, v)
		return
	}
	src := localSource(a.sourceID(id, v.ID), v)
	if err := a.loadMedia(id, src); err != nil {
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
	a.forgetTab(id)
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

func (a *App) SetStartupNotices(notices ...string) {
	for _, msg := range notices {
		if msg != "" {
			a.startupNotices = append(a.startupNotices, msg)
		}
	}
}

func (a *App) View() {
	ctx := ui.Current()
	a.ctrl.BindFrameUpdates(ctx)
	a.toast = ctx.Toast
	a.readEngineVersion()
	for i, msg := range a.startupNotices {
		ui.OnCleanup(ctx.After(time.Duration(i)*4*time.Second, func() { a.toast(msg) }))
	}
	a.startupNotices = nil
	a.watchModes()
	ui.Watch(func() bool {
		p := a.cfg.Get().Player
		return p.PreviousTabOnAdvance == "delay" && p.AutoPlayNext != "off"
	}, func(enabled, _ bool) {
		if !enabled {
			for id := range a.pendingTabClose.Peek() {
				a.cancelTabClose(id)
			}
		}
	})
	a.watchImageCache()
	a.watchViewingTime()
	tuning := ui.NewMemo(func() player.Tuning {
		cfg := a.cfg.Get().Player
		return player.Tuning{Bands: cfg.Tuning, NormalizeAudio: cfg.NormalizeAudio}
	})
	ui.Effect(func() {
		values := tuning.Get()
		ui.OnCleanup(ctx.After(100*time.Millisecond, func() { a.ctrl.SetTuning(values) }))
	})
	ui.Watch(func() bool {
		return a.ctrl.Status.Get() == player.Playing && !a.auth.Get().IsBooting() && !a.paused.Get() && !a.cfg.Get().Player.Incognito
	}, func(playing, _ bool) {
		if playing {
			a.playbackStarted()
		}
	})
	a.watchDevTools()
	if a.bili != nil {
		a.watchSlowRoutes()
		a.watchMediaPreload()
		a.watchCommunitySkips()
		a.watchBangumi()
		ui.Watch(a.ctrl.Status.Get, func(status, _ player.BackendStatus) {
			if status == player.Playing {
				a.rememberRoutes(a.live.Peek())
			}
			if status == player.Error {
				a.recoverStream(a.live.Peek(), a.loadPart)
			}
			if status == player.Paused {
				a.heartbeat(a.live.Peek(), true)
			}
		})
		ui.Watch(a.ctrl.Progress.Get, func(pos, _ time.Duration) {
			b := a.live.Peek()
			if b != nil && b.refreshed && a.ctrl.Status.Peek() == player.Playing && !b.loadedAt.IsZero() && time.Since(b.loadedAt) >= 15*time.Second {
				b.refreshed = false
			}
			if b.isVOD() && b.stream.Peek() != nil {
				a.heartbeat(b, false)
				a.fetchSegments(b, pos.Seconds())
			}
		})
	}
	ui.Shortcut(ui.Ctrl, ui.KeyR, a.reloadActive)
	ui.Shortcut(0, ui.KeyF5, a.reloadActive)
	ui.Shortcut(ui.Alt, ui.KeyLeft, a.goBack)
	ui.Shortcut(ui.Alt, ui.KeyRight, a.goForward)
	a.globalKeys(ctx)
	ui.Shortcut(ui.Ctrl, ui.KeyT, a.newTab)
	ui.Shortcut(ui.Ctrl, ui.KeyW, func() { a.closeTab(a.tabs.ActiveID.Peek()) })
	ui.Shortcut(ui.Ctrl, ui.Key1, func() { a.jump(a.tabs.BrowseSec.Peek()) })
	ui.Shortcut(ui.Ctrl|ui.Shift, ui.KeyT, a.reopenClosed)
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
		ui.Themed(ui.Untrack(p.Theme)).OnPointerMove(func(x, y float32) {
			a.pointer = ui.Point{X: x, Y: y}
		}).Style(s.Size(s.Fill), s.Overflow(s.Clip)).Children(func() {
			video := func() bool {
				t, ok := a.tabs.ActiveTab()
				return ok && t.Kind == tabs.KindVideo && !a.readingTab(t.ID)
			}
			windowHidden := ctx.WindowHidden()
			ui.Watch(func() bool {
				id := a.tabs.PlayingID.Get()
				return a.audioMode.Get() || id != "" && a.tabs.ActiveID.Get() != id && !a.pipOpen.Get() && a.cfg.Get().Player.BackgroundAudioOnly
			}, func(on, _ bool) { a.ctrl.SetAudioOnly(on) })
			ui.Effect(func() {
				if a.pipOpen.Get() {
					return
				}
				hidden := windowHidden.Get() || a.audioMode.Get() || !video()
				a.ctrl.SetVideoHidden(hidden)
			})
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
			chromePalette := func(floating func() bool) func() theme.Palette {
				return func() theme.Palette {
					if !p.Dark && floating() {
						return theme.SurfacePalette(p)
					}
					return p
				}
			}
			rail := a.newTabRail()
			narrow := rail.narrow
			floating := func() bool { return hideRail() || narrow() && a.verticalTabs() }
			ui.DynamicOn(a.verticalTabs, func(vertical bool) {
				ui.OnCleanup(func() { a.edge.Set(false); rail.open.Set(false) })
				ui.Show(func() bool { return vertical || !narrow() }, func() {
					ui.DynamicOn(chromePalette(floating), func(ink theme.Palette) {
						if vertical {
							a.tabRail(ink, rail, floating, hideTop)
						} else {
							a.rail(ink, hideRail, hideTop)
						}
					})
				})
			})
			ui.Row().Style(s.Size(s.Fill),
				s.When(func() bool { return !hideTop() }, s.PaddingTop(theme.TitleBarHeight)),
				s.PaddingLeft(func() float32 {
					if narrow() || hideRail() {
						return 0
					}
					if a.verticalTabs() && !rail.folded() {
						return rail.width()
					}
					return theme.RailWidth
				})).Children(func() {
				ui.DynamicOn(a.tabs.ActiveID.Get, func(id tabs.TabID) {
					if id == tabs.BrowseTabID {
						ui.DynamicOn(a.tabs.BrowseSec.Get, func(sec tabs.BrowseSection) {
							ui.Column().Style(s.Size(s.Fill), theme.PaneMotion()).Children(func() { a.browse(p, sec) })
						})
					} else if ui.Untrack(func() bool { t, _ := a.tabs.TabByID(id); return t.Kind == tabs.KindNewTab }) {
						a.newTabView(p, id)
					} else if ui.Untrack(func() bool { t, _ := a.tabs.TabByID(id); return t.Kind == tabs.KindUser }) {
						a.userSpace(id, p)
					} else {
						ui.DynamicOn(func() bool { return a.readingTab(id) }, func(reading bool) {
							a.playerView(id, p.Dark, reading)
						})
					}
				})
			})
			ui.DynamicOn(chromePalette(hideTop), func(ink theme.Palette) { a.titlebar(ink, hideTop, rail) })
			a.backgroundCue(p, func() bool {
				if !narrow() && a.verticalTabs() {
					return hideRail() && !a.edge.Get()
				}
				return hideTop() && !a.top.Get()
			})
			a.accountDialog(p)
			a.dynamicCommentsDialog(p)
			a.quickDialog(p)
			a.articleDialog(p)
			a.lightboxDialog(p)
			a.mpvSetupDialog(p)
		})
	})
}
