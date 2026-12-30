package app

import (
	"slices"
	"strconv"

	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *App) tabMenu(id tabs.TabID) func(*w.Menu) {
	return func(m *w.Menu) {
		list := a.tabs.Tabs.Get()
		i := slices.IndexFunc(list, func(t tabs.Tab) bool { return t.ID == id })
		if i <= 0 {
			return
		}
		if id == a.tabs.PlayingID.Get() {
			label := "将此标签页静音"
			if a.ctrl.Muted.Get() {
				label = "取消静音"
			}
			m.Item(label).OnClick(a.ctrl.ToggleMute)
		}
		if v := list[i].Video; v != nil && !v.IsLive {
			a.nextMenuItem(m, *v)
			m.Separator()
		}
		m.Danger("关闭标签页", ui.ShortcutText(ui.Ctrl, ui.KeyW)).OnClick(func() { a.closeTab(id) })
		closeFollowing := "关闭右侧标签页"
		if a.verticalTabs() {
			closeFollowing = "关闭下方标签页"
		}
		m.Danger(closeFollowing).Disabled(i == len(list)-1).OnClick(func() { a.closeRightTabs(id) })
		other := slices.ContainsFunc(list, func(t tabs.Tab) bool { return t.ID != id && t.ID != tabs.BrowseTabID })
		m.Danger("关闭其他标签页").Disabled(!other).OnClick(func() { a.closeOtherTabs(id) })
		for _, duplicate := range []bool{false, true} {
			label := "关闭已看完的标签页"
			if duplicate {
				label = "关闭重复标签页"
			}
			group := a.cleanupTabs(duplicate)
			m.Item(label).Disabled(len(group) == 0).OnClick(func() {
				active := a.tabs.ActiveID.Peek()
				a.closeTabs(active, func(id tabs.TabID) []tabs.TabID {
					targets := a.cleanupTabs(duplicate)
					return a.tabs.CloseMatching(id, func(_ int, t tabs.Tab) bool { return targets[t.ID] })
				})
			})
		}
		m.Item("恢复最近关闭的标签页", ui.ShortcutText(ui.Ctrl|ui.Shift, ui.KeyT)).Disabled(a.tabs.ClosedCount.Get() == 0).OnClick(a.reopenClosed)
	}
}

func (a *App) closeRightTabs(id tabs.TabID) { a.closeTabs(id, a.tabs.CloseRight) }
func (a *App) closeOtherTabs(id tabs.TabID) { a.closeTabs(id, a.tabs.CloseOthers) }

func (a *App) closeTabs(id tabs.TabID, closeGroup func(tabs.TabID) []tabs.TabID) {
	active, playing := a.tabs.ActiveID.Peek(), a.tabs.PlayingID.Peek()
	a.remember()
	closed := closeGroup(id)
	if len(closed) == 0 {
		return
	}
	for _, key := range closed {
		a.forgetTab(key)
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

func (c *cardAction) menu(sec tabs.BrowseSection) func(*w.Menu) {
	a, v := c.app, c.video
	return func(m *w.Menu) {
		label := map[tabs.BrowseSection]string{tabs.SectionWatchLater: "移出稍后再看", tabs.SectionHistory: "删除这条观看记录", tabs.SectionFavorites: "移出此收藏夹"}[sec]
		m.Item("立即观看").OnClick(func() { c.open(true) })
		m.Item("在后台打开").OnClick(func() { c.open(false) })
		a.nextMenuItem(m, v)
		if sec != tabs.SectionWatchLater && a.auth.Peek().IsSignedIn() {
			saved := queueIndex(a.watchLater.Get(), v.ID) >= 0
			m.Checked("加入稍后再看", saved).Disabled(saved || v.BVID == "").OnClick(func() { a.addWatchLater(v) })
		}
		m.Separator()
		if v.AuthorMID > 0 {
			m.Item("查看 UP 主空间").OnClick(func() { a.openUser(v.AuthorMID, v.Author, "") })
		}
		a.videoMediaItems(m, v)
		m.Separator()
		m.Item("不感兴趣").OnClick(func() { a.dismissVideo(v) })
		if v.BVID != "" || v.AuthorMID > 0 {
			m.Submenu("内容屏蔽", func(m *w.Menu) {
				if v.BVID != "" {
					m.Danger("屏蔽该视频").OnClick(func() { a.blockVideo(v.BVID) })
				}
				if v.AuthorMID > 0 {
					m.Danger("屏蔽该 UP 主").OnClick(func() { a.blockAuthor(v.AuthorMID, v.Author) })
				}
			})
		}
		if label != "" {
			m.Danger(label).OnClick(func() { a.removeLibraryItem(sec, v) })
		}
	}
}

func (a *App) nextMenuItem(m *w.Menu, v media.Video) {
	current := a.video(a.tabs.PlayingID.Get())
	m.Item("设为下一条播放").Disabled(current.ID == v.ID).OnClick(func() { a.enqueue(v, false) })
	m.Item("添加到队尾").Disabled(current.ID == v.ID).OnClick(func() { a.enqueue(v, true) })
}

func (a *App) enqueue(v media.Video, tail bool) {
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
	if tail {
		q = append(q, v)
		a.toast("已添加到队尾")
	} else {
		q = slices.Insert(q, at+1, v)
		a.toast("已设为下一条播放")
	}
	a.resetShuffle()
	for _, item := range []media.Video{current, v} {
		if item.ID != "" && queueIndex(a.queueOriginal, item.ID) < 0 {
			a.queueOriginal = append(a.queueOriginal, item)
		}
	}
	a.queueSort.Set("default")
	a.setEditedQueue(q)
}

func videoLink(v media.Video, sec int) string {
	url := "https://www.bilibili.com/video/" + v.BVID
	if v.IsPGC {
		url = "https://www.bilibili.com/bangumi/play/" + v.ID
	}
	sep := "?"
	if !v.IsPGC && v.PartIndex > 0 {
		url += "?p=" + strconv.Itoa(v.PartIndex+1)
		sep = "&"
	}
	if sec >= 0 {
		url += sep + "t=" + strconv.Itoa(sec)
	}
	return url
}

func (a *App) videoMediaItems(m *w.Menu, v media.Video) {
	if v.CoverURL != "" && fullImageURL(v.CoverURL) != "" {
		m.Item("查看封面").OnClick(func() { a.openLightbox([]string{v.CoverURL}, 0) })
	}
	label, text := "复制视频链接", v.ID
	if v.IsLive {
		label, text = "复制直播间链接", "https://live.bilibili.com/"+strconv.FormatInt(v.RoomID, 10)
	} else if v.IsPGC {
		text = videoLink(v, -1)
	} else if v.LocalPath != "" {
		label, text = "复制本地路径", v.LocalPath
	} else if v.BVID != "" {
		text = videoLink(v, -1)
	}
	m.Item(label).Disabled(text == "").OnClick(func() { mygo.Clipboard.WriteText(text) })
}

func (a *App) stageMenu(id tabs.TabID, toggle func()) func(*w.Menu) {
	return func(m *w.Menu) {
		play, drawer, info, full := "播放", "打开右侧抽屉", "显示播放信息", "进入全屏"
		v := a.video(id)
		if a.tabs.PlayingID.Get() == id && a.ctrl.Status.Get() == player.Playing {
			play = "暂停"
		}
		if a.tabs.Drawer(id).Open {
			drawer = "收起右侧抽屉"
		}
		if a.diag.Get() {
			info = "隐藏播放信息"
		}
		if a.full.Get() {
			full = "退出全屏"
		}
		if !a.playbackEnded(id) {
			m.Item(play, a.menuShortcut("play_pause")).OnClick(func() { a.toggleVideo(id) })
		}
		if a.readingTab(id) {
			m.Item(drawer, a.menuShortcut("drawer")).OnClick(toggle)
			m.Separator()
			a.videoMediaItems(m, v)
			m.Danger("关闭当前标签页", ui.ShortcutText(ui.Ctrl, ui.KeyW)).OnClick(func() { a.closeTab(id) })
			return
		}
		if v.IsLive {
			m.Item("重新连接直播", ui.ShortcutText(ui.Ctrl, ui.KeyR)).OnClick(a.reloadActive)
		} else if v.OnlineID() != "" {
			m.Item("重新加载视频", ui.ShortcutText(ui.Ctrl, ui.KeyR)).OnClick(a.reloadActive)
		}
		a.routeMenu(m, id)
		if !v.IsLive {
			m.Submenu("播放倍速", a.speedMenu)
			m.Submenu("A-B 区间循环", a.rangeMenu)
			m.Submenu("播放模式", a.loopMenu)
		}
		m.Submenu("睡眠定时器", a.sleepMenu)
		m.Separator()
		m.Item("仅音频", a.menuShortcut("audio_mode")).OnClick(a.toggleAudio)
		m.Item("画中画", a.menuShortcut("pip")).OnClick(a.togglePip)
		m.Submenu("画面比例", func(m *w.Menu) {
			for i, v := range aspectModes {
				m.Radio(aspectNames[i], a.cfg.Get().Player.AspectMode == v).OnClick(func() { a.change(func(c *store.Config) { c.Player.AspectMode = v }) })
			}
		})
		if v.IsLive || v.IsOnlineVideo() {
			m.Submenu("弹幕文字效果", func(m *w.Menu) {
				for i, effect := range danmakuEffects {
					m.Radio(danmakuEffectNames[i], a.cfg.Get().Player.DanmakuEffect == effect).OnClick(func() {
						a.change(func(c *store.Config) { c.Player.DanmakuEffect = effect })
					})
				}
			})
		}
		m.Item(full, a.menuShortcut("fullscreen")).OnClick(a.fullscreen)
		m.Separator()
		m.Item(drawer, a.menuShortcut("drawer")).OnClick(toggle)
		m.Submenu("抽屉显示方式", func(m *w.Menu) {
			cur := a.cfg.Get().Player.DrawerMode
			for i, mode := range modes {
				m.Radio(modeNames[i], cur == mode).OnClick(func() {
					a.change(func(c *store.Config) { c.Player.DrawerMode = mode })
				})
			}
		})
		m.Item(info).OnClick(func() { a.diag.Set(!a.diag.Peek()) })
		m.Separator()
		if !v.IsLive && !a.cfg.Get().Player.Incognito {
			m.Item("添加时间书签", a.menuShortcut("bookmark")).OnClick(func() { a.addBookmark(id, "") })
		}
		m.Item("截图", a.menuShortcut("screenshot")).OnClick(a.screenshot)
		a.videoMediaItems(m, v)
		if !v.IsLive && (v.IsPGC || v.BVID != "") {
			m.Item("复制当前时间链接").OnClick(func() {
				mygo.Clipboard.WriteText(videoLink(v, int(a.ctrl.Position.Peek().Seconds())))
				a.toast("已复制当前时间链接")
			})
		}
		m.Separator()
		m.Danger("关闭当前标签页", ui.ShortcutText(ui.Ctrl, ui.KeyW)).OnClick(func() {
			if a.tabs.ActiveID.Peek() == id {
				a.closeTab(id)
			}
		})
	}
}

func (a *App) cleanupTabs(duplicates bool) map[tabs.TabID]bool {
	active, playing := a.tabs.ActiveID.Get(), a.tabs.PlayingID.Get()
	remove := make(map[tabs.TabID]bool)
	type key struct {
		media string
		part  int
		user  int64
	}
	seen := make(map[key]bool)
	for _, protected := range []bool{true, false} {
		for _, t := range a.tabs.Tabs.Get() {
			if (t.Pinned || t.ID == active || t.ID == playing) != protected {
				continue
			}
			var k key
			if v := t.Video; v != nil {
				if !duplicates {
					if !protected && a.tabFinished(t) {
						remove[t.ID] = true
					}
					continue
				}
				k.media, k.part = v.ID, v.PartIndex
				if v.BVID != "" && !v.IsPGC {
					k.media = v.BVID
				}
			} else if duplicates && t.Kind == tabs.KindNewTab {
				if d := a.searchTab(t.ID).state.Get(); d != nil && keyword(d.query) {
					k.media = "search:" + d.query
				}
			} else if duplicates && t.User != nil {
				k.user = t.User.MID
			}
			if k == (key{}) {
				continue
			}
			if !protected && seen[k] {
				remove[t.ID] = true
			}
			seen[k] = true
		}
	}
	return remove
}
