package app

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type bookmarkRow struct {
	key   string
	mark  store.Bookmark
	video store.SavedVideo
}

// The key also identifies the target when a bookmark has no cached title.
func (a *App) bookmarkVideo(key string) store.SavedVideo {
	if item, ok := a.bookmarkVideos[key]; ok {
		return item
	}
	_, target, _ := strings.Cut(key, "/")
	i := strings.LastIndexByte(target, '/')
	if i <= 0 {
		return store.SavedVideo{}
	}
	part, _ := strconv.Atoi(target[i+1:])
	id := target[:i]
	if filepath.IsAbs(id) {
		return store.NewSavedVideo(localVideo(id))
	}
	if i := queueIndex(a.history, id); i >= 0 && a.history[i].PartIndex == part {
		return store.NewSavedVideo(a.history[i])
	}
	if t, ok := bili.ParseLink(id); ok && (t.EpisodeID > 0 || t.SeasonID > 0) {
		return store.NewSavedVideo(seasonSnapshot(t.SeasonID, t.EpisodeID, id))
	}
	return store.NewSavedVideo(media.Video{Identity: media.Identity{ID: id, BVID: id, PartIndex: part}, Metadata: media.Metadata{Title: id}})
}

func (a *App) bookmarksPage(p theme.Palette, scroll *ui.ScrollState) {
	query := ui.NewSignal("")
	private := func() bool { return a.cfg.Get().Player.Incognito }
	entries := ui.NewMemoFunc(func() []bookmarkRow {
		auth := a.auth.Get()
		if private() || auth.IsBooting() {
			return nil
		}
		var rows []bookmarkRow
		for key, list := range a.bookmarks.Get() {
			if !strings.HasPrefix(key, auth.Account.UID+"/") {
				continue
			}
			v := a.bookmarkVideo(key)
			if v.ID == "" {
				continue
			}
			for _, m := range list {
				rows = append(rows, bookmarkRow{key, m, v})
			}
		}
		slices.SortFunc(rows, func(x, y bookmarkRow) int {
			return cmp.Or(cmp.Compare(y.mark.UpdatedAt, x.mark.UpdatedAt), strings.Compare(x.key, y.key), cmp.Compare(x.mark.Second, y.mark.Second))
		})
		return rows
	}, nil)
	matches := ui.NewMemoFunc(func() []bookmarkRow {
		q := searchKey(query.Get())
		if q == "" {
			return entries.Get()
		}
		var out []bookmarkRow
		for _, e := range entries.Get() {
			v := e.video
			if strings.Contains(searchKey(v.Title+" "+v.Author+" "+v.ID+" "+v.BVID+" "+e.mark.Note), q) {
				out = append(out, e)
			}
		}
		return out
	}, nil)
	ui.Watch(query.Get, func(_, _ string) { scroll.ScrollTo(0, 0) })
	page := ui.Column().Style(s.Size(s.Fill), s.PaddingTop(theme.PagePadY), s.Gap(18))
	size := page.Size()
	page.Children(func() {
		ui.Row().Style(a.feedContent(), s.Align(s.Center), s.Gap(14), s.Wrap(true)).Children(func() {
			ui.Text("历史").Style(theme.PageTitle, s.NoShrink(true), s.TextColor(p.Text), s.AlignSelf(s.Baseline))
			a.historyTabs(p, scroll)
			ui.Spacer()
			a.topButton(p, scroll)
		})
		ui.Show(func() bool { return !private() && len(entries.Get()) > 0 }, func() {
			ui.Row().Style(a.feedContent(), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.TextInput(query).Placeholder("搜索备注、标题、UP 主或视频编号").Label("搜索时间书签").Style(s.Width(320), s.MaxWidth(s.Fill))
				ui.Show(func() bool { return query.Get() != "" }, func() { w.IconButton(w.X, "清除搜索", func() { query.Set("") }) })
				ui.Spacer()
				ui.Text(func() string { return fmt.Sprintf("%d 条书签", len(matches.Get())) }).Style(theme.Caption, s.TextColor(p.TextMuted))
			})
		})
		ui.Column().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.DynamicOn(func() bool { return len(matches.Get()) == 0 }, func(empty bool) {
				if empty {
					ui.Column().Style(s.Size(s.Fill), s.Justify(s.Center), s.Padding(24)).Children(func() {
						ui.Dynamic(func() {
							switch {
							case private():
								w.StateCard(p, w.Bookmark, "已开启无痕模式", "无痕模式下无法查看或添加书签。", "", nil)
							case len(entries.Get()) == 0:
								w.StateCard(p, w.Bookmark, "还没有时间书签", "播放时按 "+a.binding("bookmark")+" 标记当前时间，也可以在右侧抽屉的「书签」中添加备注。", "", nil)
							default:
								w.StateCard(p, w.Search, "没有匹配的书签", "试试其他关键词。", "清除搜索", func() { query.Set("") })
							}
						})
					})
					return
				}
				layout := w.GridLayout{Scroll: scroll, Estimate: 106, Content: a.feedContent()}
				w.VirtualGrid(layout, func() int {
					if a.effectiveContentWidth(size.Get().Width-2*theme.PagePadX) >= 1160 {
						return 2
					}
					return 1
				}, matches.Get, func(e bookmarkRow) string { return fmt.Sprintf("%s/%d", e.key, e.mark.Second) }, func(e bookmarkRow) {
					a.bookmarkItem(p, e)
				})
			})
		})
	})
}

func (a *App) bookmarkItem(p theme.Palette, e bookmarkRow) {
	v, m := e.video.Video(), e.mark
	at := stamp(time.Duration(m.Second) * time.Second)
	c := card(v)
	meta := v.Author
	if v.PartIndex > 0 {
		meta += fmt.Sprintf("  ·  P%d", v.PartIndex+1)
	}
	if m.Note != "" {
		c.Title = m.Note
		if meta == "" {
			meta = v.Title
		} else {
			meta = v.Title + "  ·  " + meta
		}
	}
	open := func() {
		if v.LocalPath != "" {
			id := a.openVideoTab(v)
			if a.playIntent[id] == finished {
				a.playIntent[id] = stayPaused
			}
			a.tabs.UpdateVideo(id, func(x *media.Video) { x.PositionSec = float64(m.Second) })
			a.focusTab(id, true)
			if a.tabs.PlayingID.Peek() == id && a.coldID != id {
				a.seek(time.Duration(m.Second) * time.Second)
			}
			return
		}
		a.openLinkedVideo(v, bili.LinkTarget{Timed: true, Seconds: m.Second, Part: v.PartIndex + 1})
	}
	ui.ButtonBase().Label("跳转到 "+v.Title+" "+at).OnClick(open).Style(
		s.Width(s.Fill), s.Padding(10, 12), s.Background(p.Surface), s.Radius(theme.RadiusMD),
		s.Hover(s.Background(p.TabHoverBg)), s.Cursor(s.CursorPointer), theme.TapMotion(),
	).Children(func() {
		w.CompactVideoRow(p, c, w.CompactRowOptions{Meta: meta, Trailing: func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Text(at).Style(theme.Tabular, theme.Body, s.TextColor(p.AccentText), s.Background(p.AccentSoft), s.Padding(4, 8), s.Radius(theme.RadiusSM))
				if v.BVID != "" || v.IsPGC {
					w.IconButton(w.Share, "复制时间链接", func() { mygo.Clipboard.WriteText(videoLink(v, m.Second)); a.toast("已复制书签链接") })
				}
				w.IconButton(w.Trash2, "删除书签", w.ConfirmDialog(p, "删除书签", v.Title+" · "+at, func() { a.writeBookmark(e.key, v, m.Second, "", true) }))
			})
		}})
	})
}
