package app

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func sortedLater(list []media.Video, order string) []media.Video {
	if order == "默认顺序" {
		return list
	}
	out := slices.Clone(list)
	slices.SortStableFunc(out, func(a, b media.Video) int {
		if order == "时长降序" {
			return cmp.Compare(b.DurationSec, a.DurationSec)
		}
		return cmp.Compare(a.DurationSec, b.DurationSec)
	})
	return out
}

// Serialize account writes so a failed operation can restore its own snapshot.
func (a *App) libraryWrite(work func(context.Context) error, done func(bool)) bool {
	if a.bili == nil || !a.auth.Peek().IsSignedIn() {
		return false
	}
	if a.libraryBusy.Peek() {
		a.toast("正在更新，请稍候")
		return false
	}
	a.libraryGen++
	gen := a.libraryGen
	a.libraryBusy.Set(true)
	ctx := a.session
	go func() {
		err := work(ctx)
		a.post(func() {
			if gen != a.libraryGen {
				return
			}
			defer a.libraryBusy.Set(false)
			if ctx.Err() != nil {
				return
			}

			if !a.auth.Peek().IsSignedIn() {
				return
			}
			done(err == nil)
			if err != nil && !a.expireAuth(err) {
				a.toast(friendlyError(err))
			}
		})
	}()
	return true
}

func (a *App) removeLibraryItem(sec tabs.BrowseSection, v media.Video) {
	later := a.watchLater.Peek()
	without := func(list []media.Video) []media.Video {
		return slices.DeleteFunc(slices.Clone(list), func(x media.Video) bool { return x.ID == v.ID })
	}
	f := a.feeds[sec]
	old := f.state.Peek()
	if old == nil || old.loading || v.AID <= 0 {
		return
	}
	i := slices.IndexFunc(old.items, func(x bili.VideoItem) bool { return x.AID == v.AID })
	if i < 0 {
		return
	}
	next := *old
	next.items = slices.Delete(slices.Clone(old.items), i, i+1)
	if sec == tabs.SectionHistory || sec == tabs.SectionWatchLater {
		next.indexVideos()
	}
	next.loadingMore = false
	if sec == tabs.SectionFavorites {
		next.folders = slices.Clone(old.folders)
		for j, folder := range next.folders {
			if folder.ID == old.folderID {
				next.folders[j].MediaCount = max(0, folder.MediaCount-1)
			}
		}
	}
	if !a.libraryWrite(func(ctx context.Context) error {
		switch sec {
		case tabs.SectionHistory:
			return a.bili.DeleteHistoryItem(ctx, v.AID)
		case tabs.SectionFavorites:
			return a.bili.RemoveFavVideo(ctx, old.folderID, v.AID)
		default:
			return a.bili.RemoveWatchLater(ctx, v.AID)
		}
	}, func(ok bool) {
		if ok && sec == tabs.SectionHistory {
			for cid, part := range a.parts {
				if part.BVID == v.BVID {
					delete(a.parts, cid)
				}
			}
			a.replaceHistory(without(a.history))
		}
		if current := f.state.Peek(); current != &next {
			if sec == tabs.SectionFavorites && current != nil {
				a.reloadFolder(current.folderID)
			} else {
				a.reload(sec)
			}
			return
		}
		if !ok {
			restore := *old
			restore.loadingMore = false
			f.state.Set(&restore)
			if sec == tabs.SectionFavorites {
				a.countFavorites(restore.folders)
			}
			if sec == tabs.SectionWatchLater {
				a.setWatchLater(later)
			}
		}
	}) {
		return
	}
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
		f.gen++
	}
	f.state.Set(&next)
	if sec == tabs.SectionFavorites {
		a.countFavorites(next.folders)
	}
	if sec == tabs.SectionWatchLater {
		a.setWatchLater(without(later))
	}
}

func (a *App) clearLibrary(sec tabs.BrowseSection, success string, work func(context.Context) error) {
	a.libraryWrite(work, func(ok bool) {
		if !ok {
			return
		}
		if sec == tabs.SectionHistory {
			a.parts = nil
			a.replaceHistory(nil)
		}
		if sec == tabs.SectionWatchLater {
			a.setWatchLater(nil)
		}
		a.reload(sec)
		a.toast(success)
	})
}
func (a *App) laterActions(p theme.Palette) {
	ui.Button("移出已看").OnClick(w.ConfirmDialog(p, "移出已看", "将从 B 站「稍后再看」中移出所有已看过的视频。", func() {
		a.clearLibrary(tabs.SectionWatchLater, "已移出看过的视频", a.bili.ClearWatchedWatchLater)
	}))
	ui.Button("清空").OnClick(w.ConfirmDialog(p, "清空稍后再看", "将从 B 站「稍后再看」中移出全部视频。此操作无法撤销。", func() { a.clearLibrary(tabs.SectionWatchLater, "已清空稍后再看", a.bili.ClearAllWatchLater) }))
}
func (a *App) fetchPause() {
	if a.bili == nil || !a.auth.Peek().IsSignedIn() {
		return
	}
	a.pauseGen++
	gen, ctx := a.pauseGen, a.session
	go func() {
		paused, err := a.bili.FetchHistoryPaused(ctx)
		a.post(func() {
			if ctx.Err() != nil || gen != a.pauseGen || !a.auth.Peek().IsSignedIn() {
				return
			}
			if err != nil {
				a.toast(friendlyError(err))
				return
			}
			a.paused.Set(paused)
		})
	}()
}
func (a *App) togglePause() {
	paused := !a.paused.Peek()
	if a.libraryWrite(func(ctx context.Context) error { return a.bili.SetHistoryPaused(ctx, paused) }, func(ok bool) {
		if ok {
			a.pauseGen++
			a.paused.Set(paused)
		}
	}) {
		a.pauseGen++
	}
}
func (a *App) historySearch(scroll *ui.ScrollState) {
	query := ""
	if d := a.feeds[tabs.SectionHistory].state.Peek(); d != nil {
		query = d.query
	}
	input := ui.NewSignal(query)
	submit := func() {
		scroll.ScrollTo(0, 0)
		a.tabs.BrowseScroll[tabs.SectionHistory] = 0
		a.loadPage(tabs.SectionHistory, 0, false, &folderFilter{keyword: strings.TrimSpace(input.Peek())})
	}
	ui.TextInput(input).Placeholder("搜索观看历史").OnSubmit(submit).Label("搜索观看历史").Style(s.Width(0), s.Grow(1), s.MaxWidth(300))
	w.IconButton(w.Search, "搜索观看历史", submit)
	ui.Show(func() bool {
		d := a.feeds[tabs.SectionHistory].state.Get()
		return input.Get() != "" || d != nil && d.query != ""
	}, func() { w.IconButton(w.X, "清除搜索内容", func() { input.Set(""); submit() }) })
	ui.Checkbox(a.unfinished, "仅显示未看完").OnChange(func() { scroll.ScrollTo(0, 0) })
}

func (a *App) historyActions(p theme.Palette, scroll *ui.ScrollState) {
	ui.OnCleanup(ui.Current().After(0, a.fetchPause))
	ui.Spacer()
	a.topButton(p, scroll)
	ui.DynamicOn(a.paused.Get, func(paused bool) {
		label := "暂停记录"
		if paused {
			ui.Text("已暂停记录观看历史").Style(theme.Caption, s.Padding(5, 10), s.Radius(theme.RadiusPill), s.Background(p.AccentSoft), s.TextColor(p.AccentText))
			label = "恢复记录"
		}
		ui.Button(label).OnClick(a.togglePause)
	})
	ui.Button("清空历史").OnClick(w.ConfirmDialog(p, "清空历史", "将清空此 B 站账号的全部观看历史，其他设备也会同步清空。此操作无法撤销。", func() { a.clearLibrary(tabs.SectionHistory, "已清空观看历史", a.bili.ClearHistory) }))
}

type folderFilter struct {
	order, keyword string
	refresh        bool
}

func (a *App) saveFolder(folder bili.FavFolder, title, intro string, private bool) {
	title = strings.TrimSpace(title)
	if title == "" {
		a.toast("请输入收藏夹名称")
		return
	}
	var created bili.FavFolder
	a.libraryWrite(func(ctx context.Context) error {
		if folder.ID != 0 {
			return a.bili.EditFavFolder(ctx, folder.ID, title, intro, private)
		}
		var err error
		created, err = a.bili.CreateFavFolder(ctx, title, intro, private)
		return err
	}, func(ok bool) {
		if !ok {
			return
		}
		f := a.feeds[tabs.SectionFavorites]
		old := f.state.Peek()
		if old == nil || old.loading || old.loadingMore {
			a.reload(tabs.SectionFavorites)
			return
		}
		next := *old
		next.folders = slices.Clone(old.folders)
		if folder.ID == 0 {
			next.folders = append(next.folders, created)
			f.state.Set(&next)
			a.loadFeed(tabs.SectionFavorites, created.ID, false)
			return
		}
		for i, v := range next.folders {
			if v.ID == folder.ID {
				v.Title, v.Intro = title, intro
				v.Attr &^= 1
				if private {
					v.Attr |= 1
				}
				next.folders[i] = v
			}
		}
		f.state.Set(&next)
	})
}
func (a *App) deleteFolder(id int64) {
	f := a.feeds[tabs.SectionFavorites]
	old := f.state.Peek()
	if old == nil || len(old.folders) == 0 || old.folders[0].ID == id {
		return
	}
	a.libraryWrite(func(ctx context.Context) error { return a.bili.DeleteFavFolder(ctx, id) }, func(ok bool) {
		if !ok {
			return
		}
		a.clearFolderRule(id)
		d := f.state.Peek()
		if d == nil || d.loading || d.loadingMore {
			a.reload(tabs.SectionFavorites)
			return
		}
		next := *d
		next.folders = slices.DeleteFunc(slices.Clone(d.folders), func(v bili.FavFolder) bool { return v.ID == id })
		f.state.Set(&next)
		a.countFavorites(next.folders)
		if d.folderID == id {
			a.loadFeed(tabs.SectionFavorites, next.folders[0].ID, false)
		}
	})
}
func (a *App) folderActions(p theme.Palette, scroll *ui.ScrollState) {
	open, title, intro, private := ui.NewSignal(false), ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal(false)
	var editing, removing bili.FavFolder
	edit := func(folder bili.FavFolder) {
		editing = folder
		title.Set(folder.Title)
		intro.Set(folder.Intro)
		private.Set(folder.Attr&1 != 0)
		open.Set(true)
	}
	w.DialogFrame(p, open, "", 400, 16, func(panel ui.Element, p theme.Palette) {
		heading, action := "新建收藏夹", "创建"
		if editing.ID != 0 {
			heading, action = "编辑收藏夹", "保存"
		}
		panel.Label(heading)
		ui.Text(heading).Style(theme.SectionTitle, s.TextColor(p.Text))
		ui.TextInput(title).Label("收藏夹名称").Placeholder("收藏夹名称").AutoFocus().Style(s.Width(s.Fill))
		ui.TextInput(intro).Label("简介").Placeholder("简介（选填）").Style(s.Width(s.Fill))
		ui.Switch(private, "私密收藏夹")
		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Spacer()
			ui.Button("取消").OnClick(func() { open.Set(false) })
			ui.PrimaryButton(action).OnClick(func() {
				if strings.TrimSpace(title.Peek()) != "" && !a.libraryBusy.Peek() {
					open.Set(false)
				}
				a.saveFolder(editing, title.Peek(), intro.Peek(), private.Peek())
			})
		})
	})
	confirm := w.ConfirmDialog(p, "删除收藏夹", "将删除此收藏夹及其中的全部收藏记录。此操作无法撤销。", func() { a.deleteFolder(removing.ID) })
	configureRule, organize := a.folderRuleDialog(p), a.organizeFolderDialog(p)
	menu := func(folder bili.FavFolder, first bool) func(*w.Menu) {
		return func(m *w.Menu) {
			m.Item("编辑收藏夹").OnClick(func() { edit(folder) })
			m.Item("自动整理规则").OnClick(func() { configureRule(folder) })
			if d := a.feeds[tabs.SectionFavorites].state.Peek(); d != nil && d.folderID == folder.ID {
				m.Item("整理已加载的视频…").Disabled(len(d.items) == 0).OnClick(func() { organize(d) })
			}
			m.Separator()
			m.Item("清理失效视频").OnClick(func() {
				a.libraryWrite(func(ctx context.Context) error { return a.bili.CleanInvalidFavs(ctx, folder.ID) }, func(ok bool) {
					if ok {
						a.toast("已清理失效视频")
						a.reloadFolder(folder.ID)
					}
				})
			})
			m.Danger("删除收藏夹").Disabled(first).OnClick(func() { removing = folder; confirm() })
		}
	}
	var query *ui.Signal[string]
	var folderID int64
	ui.DynamicOn(a.feeds[tabs.SectionFavorites].state.Get, func(d *feedData) {
		if d == nil {
			return
		}
		if query == nil || folderID != d.folderID {
			query = ui.NewSignal(d.query)
			folderID = d.folderID
		}
		row := s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))
		ui.Row().Style(row).Children(func() {
			w.FilterStrip(p, a.filterScroll(tabs.SectionFavorites), "收藏夹", func(add w.FilterButton) {
				for i, f := range d.folders {
					label := fmt.Sprintf("%s (%d)", f.Title, f.MediaCount)
					w.ContextMenu(add(label, func() bool { return f.ID == d.folderID }, func() {
						scroll.ScrollTo(0, 0)
						query.Set("")
						a.loadPage(tabs.SectionFavorites, f.ID, false, &folderFilter{order: "mtime"})
					}), menu(f, i == 0))
				}
			}).Style(s.Width(0), s.Grow(1))
			w.ActionButton(ui.Button(""), w.Plus, "新建收藏夹").OnClick(func() { edit(bili.FavFolder{}) })
			for i, f := range d.folders {
				if f.ID == d.folderID {
					w.MenuButton(ui.Button("管理"), menu(f, i == 0))
				}
			}
		})
		if d.folderID == 0 {
			return
		}
		ui.Row().Style(row, s.Wrap(true)).Children(func() {
			orders := []string{"mtime", "view", "pubtime"}
			apply := func(order, keyword string) {
				scroll.ScrollTo(0, 0)
				a.loadPage(tabs.SectionFavorites, d.folderID, false, &folderFilter{order: order, keyword: strings.TrimSpace(keyword)})
			}
			w.SegmentedControl(p, []string{"最近收藏", "最多播放", "最新发布"}, func() int { return max(0, slices.Index(orders, d.order)) }, func(i int) { apply(orders[i], d.query) }, 270)
			ui.Spacer()
			ui.Row().Style(s.Gap(4), s.Align(s.Center), s.Width(246), s.MaxWidth(s.Fill)).Children(func() {
				submit := func() { apply(d.order, query.Peek()) }
				ui.TextInput(query).Placeholder("搜索当前收藏夹…").OnSubmit(submit).Label("搜索当前收藏夹").Style(s.Width(0), s.Grow(1))
				ui.DynamicOn(func() bool { return d.query != "" && query.Get() == d.query }, func(applied bool) {
					if applied {
						w.IconButton(w.X, "清除搜索内容", func() { query.Set(""); apply(d.order, "") }, s.Size(28))
						return
					}
					w.IconButton(w.Search, "搜索当前收藏夹", submit, s.Size(28)).Disabled(func() bool { return d.loading || strings.TrimSpace(query.Get()) == d.query })
				})
			})
		})
	})
}
func (a *App) reloadFolder(id int64) {
	filter := &folderFilter{refresh: true, order: "mtime"}
	if d := a.feeds[tabs.SectionFavorites].state.Peek(); d != nil && d.folderID == id {
		filter.order, filter.keyword = d.order, d.query
	}
	a.loadPage(tabs.SectionFavorites, id, false, filter)
}

func (a *App) laterVideos() []media.Video {
	list := a.watchLater.Get()
	if q := searchKey(a.watchQuery.Get()); q != "" {
		list = slices.DeleteFunc(slices.Clone(list), func(v media.Video) bool { return !strings.Contains(searchKey(v.Title+" "+v.Author+" "+v.BVID), q) })
	}
	return sortedLater(list, a.watchOrder.Get())
}
