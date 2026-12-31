package app

import (
	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Keep frequent actions at the root. Groups contain commands or a final
// choice list, and collapse when the current mode leaves just one command.
func (a *App) stageMenu(id tabs.TabID, toggleDrawer func(), picture func(*w.Menu)) func(*w.Menu) {
	return func(m *w.Menu) {
		v := a.video(id)
		if !a.playbackEnded(id) {
			m.Item(a.playControl(id).label, a.menuShortcut("play_pause")).OnClick(func() { a.toggleVideo(id) })
		}
		drawer := "打开右侧抽屉"
		if a.tabs.Drawer(id).Open {
			drawer = "收起右侧抽屉"
		}
		if a.readingTab(id) {
			// Another tab owns the player and its clock.
			m.Item(drawer, a.menuShortcut("drawer")).OnClick(toggleDrawer)
			m.Separator()
			a.videoMediaItems(m, v)
		} else {
			audio := a.audioMode.Get()
			a.stageViewActions(m, audio)
			m.Separator()
			a.stagePlaybackOptions(m, v.IsLive)
			if audio {
				m.Submenu("抽屉显示方式", a.drawerModeMenu)
			} else {
				m.Submenu("画面与显示", func(m *w.Menu) {
					a.stageDisplayOptions(m, v, picture)
				})
			}
			m.Item(drawer, a.menuShortcut("drawer")).OnClick(toggleDrawer)
			m.Separator()
			if !v.IsLive && !a.cfg.Get().Player.Incognito {
				m.Item("添加时间书签", a.menuShortcut("bookmark")).OnClick(func() { a.addBookmark(id, "") })
			}
			a.stageShare(m, v, audio)
			a.stageDiagnostics(m, id, v)
		}
		m.Separator()
		m.Danger("关闭当前标签页", ui.ShortcutText(ui.Ctrl, ui.KeyW)).OnClick(func() {
			if a.tabs.ActiveID.Peek() == id {
				a.closeTab(id)
			}
		})
	}
}

func (a *App) stageViewActions(m *w.Menu, audio bool) {
	full := "进入全屏"
	if a.full.Get() {
		full = "退出全屏"
	}
	m.Item(full, a.menuShortcut("fullscreen")).OnClick(a.fullscreen)
	if audio {
		m.Item("切回视频", a.menuShortcut("audio_mode")).OnClick(a.toggleAudio)
		return
	}
	pip := "画中画"
	if a.pipOpen.Get() {
		pip = "回到主窗口"
	}
	m.Item(pip, a.menuShortcut("pip")).OnClick(a.togglePip)
	m.Item("仅音频", a.menuShortcut("audio_mode")).OnClick(a.toggleAudio)
}

func (a *App) stagePlaybackOptions(m *w.Menu, live bool) {
	timer := func(m *w.Menu) {
		m.Submenu("睡眠定时器", a.sleepMenu, func() string {
			if a.sleepTimer.Get() == 0 {
				return ""
			}
			return a.timerLabel()
		})
	}
	if live {
		timer(m)
		return
	}
	m.Submenu("播放倍速", a.speedMenu, func() string { return rateLabel(a.ctrl.Rate.Get()) })
	m.Submenu("播放选项", func(m *w.Menu) {
		m.Submenu("播放模式", a.loopMenu, func() string { return loopLabel(a.cfg.Get().Player.LoopMode) })
		m.Submenu("A-B 区间循环", a.rangeMenu, func() string {
			r := a.loopRange.Get()
			if !r.set {
				return ""
			}
			if r.to <= r.from {
				return "待选终点"
			}
			return "循环中"
		})
		timer(m)
	})
}

func (a *App) stageDisplayOptions(m *w.Menu, v media.Video, picture func(*w.Menu)) {
	m.Submenu("画面比例", func(m *w.Menu) {
		a.playerChoices(m, aspectModes, aspectNames, func(p *store.PlayerConfig) *string { return &p.AspectMode })
	})
	m.Submenu("画面变换", picture)
	if v.IsLive || v.IsOnlineVideo() {
		m.Submenu("弹幕文字效果", func(m *w.Menu) {
			a.playerChoices(m, danmakuEffects, danmakuEffectNames, func(p *store.PlayerConfig) *string { return &p.DanmakuEffect })
		})
	}
	m.Submenu("抽屉显示方式", a.drawerModeMenu)
}

func (a *App) drawerModeMenu(m *w.Menu) {
	a.playerChoices(m, modes, modeNames, func(p *store.PlayerConfig) *string { return &p.DrawerMode })
}

func (a *App) playerChoices(m *w.Menu, values, labels []string, field func(*store.PlayerConfig) *string) {
	p := a.cfg.Get().Player
	current := *field(&p)
	for i, value := range values {
		m.Radio(labels[i], value == current).OnClick(func() {
			a.change(func(c *store.Config) { *field(&c.Player) = value })
		})
	}
}

func (a *App) stageShare(m *w.Menu, v media.Video, audio bool) {
	timed := !v.IsLive && videoLink(v, -1) != ""
	label := "截图与分享"
	if audio {
		if v.LocalPath != "" && fullImageURL(v.CoverURL) == "" {
			a.videoMediaItems(m, v)
			return
		}
		label = "分享"
	}
	m.Submenu(label, func(m *w.Menu) {
		if !audio {
			m.Item("截图", a.menuShortcut("screenshot")).OnClick(a.screenshot)
			m.Separator()
		}
		a.videoMediaItems(m, v)
		if timed {
			m.Item("复制当前时间链接").OnClick(func() {
				mygo.Clipboard.WriteText(videoLink(v, int(a.ctrl.Position.Peek().Seconds())))
				a.toast("已复制当前时间链接")
			})
		}
	})
}

func (a *App) stageDiagnostics(m *w.Menu, id tabs.TabID, v media.Video) {
	info := func(m *w.Menu) {
		label := "显示播放信息"
		if a.diag.Get() {
			label = "隐藏播放信息"
		}
		m.Item(label).OnClick(func() { a.diag.Set(!a.diag.Peek()) })
		m.Item("导出播放诊断…").OnClick(a.exportPlaybackLog)
	}
	if !v.IsLive && !v.IsOnlineVideo() {
		info(m)
		return
	}
	m.Submenu("播放线路与诊断", func(m *w.Menu) {
		reload := "重新加载视频"
		if v.IsLive {
			reload = "重新连接直播"
		}
		m.Item(reload, ui.ShortcutText(ui.Ctrl, ui.KeyR)).OnClick(a.reloadActive)
		a.routeMenu(m, id)
		m.Separator()
		info(m)
	})
}
