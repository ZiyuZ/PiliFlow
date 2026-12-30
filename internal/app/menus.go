package app

import (
	"slices"
	"strconv"

	"github.com/ZiyuZ/PiliFlow/internal/media"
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
	var url string
	switch {
	case v.LocalPath != "":
		return ""
	case v.IsLive && v.RoomID > 0:
		return "https://live.bilibili.com/" + strconv.FormatInt(v.RoomID, 10)
	case v.IsPGC && v.ID != "":
		url = "https://www.bilibili.com/bangumi/play/" + v.ID
	case v.OnlineID() != "":
		url = "https://www.bilibili.com/video/" + v.OnlineID()
	case !v.IsLive && v.AID > 0:
		url = "https://www.bilibili.com/video/av" + strconv.FormatInt(v.AID, 10)
	default:
		return ""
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

func (a *App) openInBrowser(url string) {
	if url == "" || mygo.Shell.OpenExternal(url) != nil {
		a.toast("无法打开浏览器")
	}
}

func (a *App) videoMediaItems(m *w.Menu, v media.Video) {
	if v.CoverURL != "" && fullImageURL(v.CoverURL) != "" {
		m.Item("查看封面").OnClick(func() { a.openLightbox([]string{v.CoverURL}, 0) })
	}
	if v.LocalPath != "" {
		m.Item("复制本地路径").OnClick(func() { mygo.Clipboard.WriteText(v.LocalPath) })
		return
	}
	if link := videoLink(v, -1); link != "" {
		label := "复制视频链接"
		if v.IsLive {
			label = "复制直播间链接"
		}
		m.Item(label).OnClick(func() { mygo.Clipboard.WriteText(link) })
		m.Item("在浏览器中打开").OnClick(func() { a.openInBrowser(link) })
	} else if v.ID != "" {
		m.Item("复制视频编号").OnClick(func() { mygo.Clipboard.WriteText(v.ID) })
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
