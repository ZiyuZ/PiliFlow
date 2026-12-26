package app

import (
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func styleMenu(m *ui.Menu) {
	m.MaxWidth(288)
	if theme.ReduceMotion.Peek() {
		m.Style(s.Radius(12),
			ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 100 * time.Millisecond, Ease: ui.EaseOut}, Opacity: true}),
			s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)))
	} else {
		m.Style(s.Radius(12),
			ui.Animate(&ui.Transition{
				Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 170 * time.Millisecond, Bounce: 0.06}},
				Opacity:   true,
				Pose:      true,
			}),
			s.Enter(s.Opacity(0), s.Scale(0.96), s.Y(-4)),
			s.Exit(s.Opacity(0), s.Scale(0.98)))
	}
	m.ItemStyle(s.Padding(4, 10), s.Radius(6))
	m.SeparatorStyle(s.Margin(4, 8))
}

func (a *App) tabMenu(id tabs.TabID) func(*ui.Menu) {
	return func(m *ui.Menu) {
		styleMenu(m)
		list := a.tabs.Tabs.Get()
		i := slices.IndexFunc(list, func(t tabs.Tab) bool { return t.ID == id })
		if i <= 0 {
			return
		}
		if id == a.tabs.PlayingID.Get() {
			label := "静音此标签"
			if a.ctrl.Muted.Get() {
				label = "取消静音"
			}
			m.Item(label).OnClick(a.ctrl.ToggleMute)
		}
		if v := list[i].Video; v != nil && !v.IsLive {
			a.nextMenuItem(m, *v)
			m.Separator()
		}
		m.Item("关闭标签页").Danger().Shortcut(ui.Ctrl, ui.KeyW).OnClick(func() { a.closeTab(id) })
		m.Item("关闭右侧标签页").Danger().Disabled(i == len(list)-1).OnClick(func() { a.closeRightTabs(id) })
		other := slices.ContainsFunc(list, func(t tabs.Tab) bool { return t.ID != id && t.ID != tabs.BrowseTabID })
		m.Item("关闭其他标签页").Danger().Disabled(!other).OnClick(func() { a.closeOtherTabs(id) })
		m.Item("重新打开关闭的标签页").Shortcut(ui.Ctrl|ui.Shift, ui.KeyT).Disabled(a.tabs.ClosedCount.Get() == 0).OnClick(a.reopenClosed)
	}
}

func (a *App) closeRightTabs(id tabs.TabID) { a.closeTabs(id, a.tabs.CloseRight) }
func (a *App) closeOtherTabs(id tabs.TabID) { a.closeTabs(id, a.tabs.CloseOthers) }

func (a *App) closeTabs(id tabs.TabID, closeGroup func(tabs.TabID) int) {
	active, playing := a.tabs.ActiveID.Peek(), a.tabs.PlayingID.Peek()
	a.remember()
	if closeGroup(id) == 0 {
		return
	}
	for key := range a.playIntent {
		if _, ok := a.tabs.TabByID(key); !ok {
			a.forgetTab(key)
		}
	}
	for key := range a.tabOrigin {
		if _, ok := a.tabs.TabByID(key); !ok {
			delete(a.tabOrigin, key)
		}
	}
	for key := range a.users {
		if _, ok := a.tabs.TabByID(key); !ok {
			a.dropUser(key)
		}
	}
	for key, f := range a.searches {
		if _, ok := a.tabs.TabByID(key); !ok {
			f.reset()
			delete(a.searches, key)
		}
	}
	if playing != "" && a.tabs.PlayingID.Peek() == "" {
		a.endPlayback()
		a.closePip()
		a.ctrl.Stop()
	}
	if next := a.tabs.ActiveID.Peek(); next != active {
		a.activate(next)
	}
}

func (c *cardAction) menu(sec tabs.BrowseSection) func(*ui.Menu) {
	a, v := c.app, c.video
	return func(m *ui.Menu) {
		styleMenu(m)
		label := map[tabs.BrowseSection]string{tabs.SectionWatchLater: "移出稍后再看", tabs.SectionHistory: "删除此条历史", tabs.SectionFavorites: "移出此收藏夹"}[sec]
		if label != "" && (sec == tabs.SectionWatchLater || a.bili != nil) {
			m.Item(label).Danger().OnClick(func() { a.removeLibraryItem(sec, v) })
			m.Separator()
		}
		if v.AuthorMID > 0 {
			m.Item("屏蔽该 UP 主").OnClick(func() { a.blockAuthor(v.AuthorMID, v.Author) })
			m.Item("查看 UP 主空间").OnClick(func() { a.openUser(v.AuthorMID, v.Author, "") })
		}
		if v.BVID != "" {
			m.Item("屏蔽该视频（BV）").OnClick(func() { a.blockVideo(v.BVID) })
		}
		m.Item("不感兴趣").OnClick(func() { a.dismissVideo(v) })
		m.Item("立即观看").OnClick(func() { c.open(true) })
		m.Item("后台新开标签页").OnClick(func() { c.open(false) })
		a.nextMenuItem(m, v)
		if sec != tabs.SectionWatchLater && a.auth.Peek().CanWatchLater() {
			saved := queueIndex(a.watchLater.Get(), v.ID) >= 0
			m.Item("加入稍后再看").Checked(saved).Disabled(saved || a.bili != nil && v.BVID == "").OnClick(func() {
				if a.bili != nil {
					a.addWatchLater(v)
					return
				}
				list := a.watchLater.Peek()
				if queueIndex(list, v.ID) < 0 {
					a.setWatchLater(append(slices.Clip(list), v))
				}
			})
		}
		m.Separator()
		copyVideoItem(m, v)
	}
}

func (a *App) nextMenuItem(m *ui.Menu, v tabs.VideoSnapshot) {
	current := a.video(a.tabs.PlayingID.Get())
	m.Item("加入下一播").Disabled(current.ID == v.ID).OnClick(func() { a.enqueueNext(v) })
}

func (a *App) enqueueNext(v tabs.VideoSnapshot) {
	current := a.video(a.tabs.PlayingID.Peek())
	if current.ID == v.ID {
		return
	}
	q, _ := a.editableQueue()
	if i := queueIndex(q, v.ID); i >= 0 {
		q = slices.Delete(q, i, i+1)
	}
	// A manually opened video may not belong to the current playlist.
	at := queueIndex(q, current.ID)
	if current.ID != "" && at < 0 {
		q = slices.Insert(q, 0, current)
		at = 0
	}
	q = slices.Insert(q, at+1, v)
	for _, item := range []tabs.VideoSnapshot{current, v} {
		if item.ID != "" && queueIndex(a.queueOriginal, item.ID) < 0 {
			a.queueOriginal = append(a.queueOriginal, item)
		}
	}
	a.queueSort.Set("default")
	a.queue.Set(q)
}

func copyVideoItem(m *ui.Menu, v tabs.VideoSnapshot) {
	label, text := "复制视频链接", v.ID
	if v.IsLive {
		label, text = "复制直播间链接", "https://live.bilibili.com/"+strconv.FormatInt(v.RoomID, 10)
	} else if v.IsPGC {
		text = "https://www.bilibili.com/bangumi/play/" + v.ID
	} else if v.LocalPath != "" {
		label, text = "复制本地路径", v.LocalPath
	} else if v.BVID != "" {
		text = "https://www.bilibili.com/video/" + v.BVID
	}
	m.Item(label).Disabled(text == "").OnClick(func() { mygo.Clipboard.WriteText(text) })
}

func (a *App) stageMenu(id tabs.TabID, toggle func()) func(*ui.Menu) {
	return func(m *ui.Menu) {
		styleMenu(m)
		play, drawer, info, full := "播放", "打开右侧抽屉", "显示播放信息", "进入全屏"
		v := a.video(id)
		if a.ctrl.Status.Get() == player.Playing {
			play = "暂停"
		}
		if v.DrawerOpen {
			drawer = "收起右侧抽屉"
		}
		if a.diag.Get() {
			info = "隐藏播放信息"
		}
		if a.full.Get() {
			full = "退出全屏"
		}
		m.Item(play).Shortcut(0, a.key("play_pause")).OnClick(func() { a.toggleVideo(id) })
		if v.IsLive {
			m.Item("重新连接直播").Shortcut(ui.Ctrl, ui.KeyR).OnClick(a.reloadActive)
		} else if onlineID(v) != "" {
			m.Item("重新加载视频").Shortcut(ui.Ctrl, ui.KeyR).OnClick(a.reloadActive)
		}
		if !v.IsLive {
			m.Submenu("播放倍速", func(m *ui.Menu) {
				cur := a.ctrl.Rate.Get()
				for _, r := range a.cfg.Get().Player.PlaybackRates {
					m.Item(rateLabel(r)).Radio(math.Abs(cur-r) < 0.01).OnClick(func() { a.chooseRate(r) })
				}
			})
			m.Submenu("播放模式", func(m *ui.Menu) {
				styleMenu(m)
				for i, v := range loopModes {
					m.Item(loopNames[i]).Radio(a.cfg.Get().Player.LoopMode == v).OnClick(func() { a.change(func(c *store.Config) { c.Player.LoopMode = v }) })
				}
			})
		}
		m.Submenu("定时关闭", a.sleepMenu)
		m.Separator()
		m.Item("仅音频").Shortcut(0, a.key("audio_mode")).OnClick(a.toggleAudio)
		m.Item("画中画").Shortcut(0, a.key("pip")).OnClick(a.togglePip)
		m.Submenu("画面比例", func(m *ui.Menu) {
			styleMenu(m)
			for i, v := range aspectModes {
				m.Item(aspectNames[i]).Radio(a.cfg.Get().Player.AspectMode == v).OnClick(func() { a.change(func(c *store.Config) { c.Player.AspectMode = v }) })
			}
		})
		if v.IsLive || isOnlineVideo(v) {
			m.Submenu("弹幕文字效果", func(m *ui.Menu) {
				styleMenu(m)
				for i, effect := range danmakuEffects {
					m.Item(danmakuEffectNames[i]).Radio(a.cfg.Get().Player.DanmakuEffect == effect).OnClick(func() {
						a.change(func(c *store.Config) { c.Player.DanmakuEffect = effect })
					})
				}
			})
		}
		m.Item(full).Shortcut(0, a.key("fullscreen")).OnClick(a.fullscreen)
		m.Separator()
		m.Item(drawer).Shortcut(0, a.key("drawer")).OnClick(toggle)
		m.Submenu("抽屉显示方式", func(m *ui.Menu) {
			cur := a.cfg.Get().Player.DrawerMode
			for i, mode := range modes {
				m.Item(modeNames[i]).Radio(cur == mode).OnClick(func() {
					a.change(func(c *store.Config) { c.Player.DrawerMode = mode })
				})
			}
		})
		m.Item(info).OnClick(func() { a.diag.Set(!a.diag.Peek()) })
		m.Separator()
		m.Item("截图").Shortcut(0, a.key("screenshot")).OnClick(a.screenshot)
		copyVideoItem(m, v)
		m.Separator()
		m.Item("关闭当前标签页").Danger().Shortcut(ui.Ctrl, ui.KeyW).OnClick(func() {
			if a.tabs.ActiveID.Peek() == id {
				a.closeTab(id)
			}
		})
	}
}
