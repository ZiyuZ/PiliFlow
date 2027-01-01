package app

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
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

func (a *App) bookmarkKey(id tabs.TabID) string {
	v := a.video(id)
	if v.IsLive || v.ID == "" || strings.Contains(v.LocalPath, "://") || a.cfg.Get().Player.Incognito || a.auth.Get().IsBooting() {
		return ""
	}
	media := v.ID
	if v.LocalPath != "" {
		media = v.LocalPath
	}
	return fmt.Sprintf("%s/%s/%d", a.auth.Get().Account.UID, media, v.PartIndex)
}

func (a *App) changeBookmark(id tabs.TabID, key string, sec int, note string, remove bool) {
	if key == "" || key != a.bookmarkKey(id) {
		return
	}
	a.writeBookmark(key, a.video(id), sec, note, remove)
}

func (a *App) writeBookmark(key string, v media.Video, sec int, note string, remove bool) {
	auth := a.auth.Peek()
	if a.cfg.Peek().Player.Incognito || auth.IsBooting() || !strings.HasPrefix(key, auth.Account.UID+"/") {
		return
	}
	all := maps.Clone(a.bookmarks.Peek())
	rows := slices.Clone(all[key])
	i, ok := slices.BinarySearchFunc(rows, sec, func(m store.Bookmark, t int) int { return cmp.Compare(m.Second, t) })
	if remove {
		if !ok {
			return
		}
		rows = slices.Delete(rows, i, i+1)
	} else if ok {
		rows[i].Note = note
		rows[i].UpdatedAt = time.Now().UnixMilli()
	} else {
		rows = slices.Insert(rows, i, store.Bookmark{Second: sec, Note: note, UpdatedAt: time.Now().UnixMilli()})
	}
	videos := maps.Clone(a.bookmarkVideos)
	if videos == nil {
		videos = make(map[string]store.SavedVideo)
	}
	if len(rows) == 0 {
		delete(videos, key)
		delete(all, key)
	} else {
		all[key] = rows
		videos[key] = store.NewSavedVideo(v)
	}
	a.bookmarkVideos = videos
	a.bookmarks.Set(all)
}
func (a *App) addBookmark(id tabs.TabID, note string) bool {
	key := a.bookmarkKey(id)
	st := a.ctrl.Status.Peek()
	if key == "" {
		a.toast(a.bookmarkUnavailable(id))
		return false
	}
	if a.tabs.PlayingID.Peek() != id || st != player.Playing && st != player.Paused {
		a.toast("请先播放视频，再添加时间书签")
		return false
	}
	sec := int(a.ctrl.Position.Peek() / time.Second)
	if strings.TrimSpace(note) == "" && slices.ContainsFunc(a.bookmarks.Peek()[key], func(m store.Bookmark) bool { return m.Second == sec }) {
		a.toast("此处已有书签")
		return false
	}
	a.changeBookmark(id, key, sec, strings.TrimSpace(note), false)
	a.toast("已添加书签 · " + stamp(time.Duration(sec)*time.Second))
	return true
}

func (a *App) bookmarkUnavailable(id tabs.TabID) string {
	switch {
	case a.cfg.Get().Player.Incognito:
		return "无痕模式下无法查看或添加书签"
	case a.video(id).IsLive:
		return "直播不支持时间书签"
	case a.auth.Get().IsBooting():
		return "正在读取账号，请稍后再试"
	default:
		return "当前视频不支持时间书签"
	}
}

func (a *App) notesPanel(id tabs.TabID, p theme.Palette) {
	mode := func() int {
		if a.tabs.Drawer(id).Page == tabs.DrawerTabTranscript {
			return 1
		}
		return 0
	}
	if a.video(id).LocalPath == "" {
		drawerSelector(p, "书签与字幕", []string{"时间书签", "字幕全文"}, mode, func(i int) {
			a.tabs.SetDrawer(id, a.tabs.Drawer(id).Open, []tabs.DrawerTab{tabs.DrawerTabMarks, tabs.DrawerTabTranscript}[i])
		}, nil)
	}
	ui.DynamicOn(mode, func(i int) {
		if i == 1 {
			if ui.Untrack(func() bool { return a.readingTab(id) }) {
				w.EmptyState(p, w.Captions, "播放后可查看字幕")
				return
			}
			ui.DynamicOn(a.live.Get, func(b *playback) {
				if b.isVOD() && b.id == id {
					a.transcript(b, p)
				}
			})
			return
		}
		ui.DynamicOn(func() string { return a.bookmarkKey(id) }, func(key string) {
			if key == "" {
				ui.Dynamic(func() { w.EmptyState(p, w.Bookmark, a.bookmarkUnavailable(id)) })
				return
			}
			input := ui.NewSignal("")
			add := func() {
				if a.addBookmark(id, input.Peek()) {
					input.Set("")
				}
			}
			editing := ui.NewSignal((*store.Bookmark)(nil))
			note := ui.NewSignal("")
			cancel := func() { editing.Set(nil) }
			save := func() {
				if m := editing.Peek(); m != nil {
					if text := strings.TrimSpace(note.Peek()); text != m.Note {
						a.changeBookmark(id, key, m.Second, text, false)
					}
					cancel()
				}
			}
			edit := func(m store.Bookmark) {
				if prev := editing.Peek(); prev != nil && prev.Second == m.Second {
					return
				}
				save()
				note.Set(m.Note)
				editing.Set(&m)
			}
			ui.DynamicOn(editing.Get, func(m *store.Bookmark) {
				ui.Row().Style(s.Gap(6), s.Width(s.Fill), s.Align(s.Center), theme.FadeMotion()).Children(func() {
					if m == nil {
						ui.TextInput(input).Placeholder("当前位置的备注（可选）").OnSubmit(add).Label("时间书签备注").Style(s.Width(0), s.Grow(1))
						ui.Button("添加书签").OnClick(add)
						return
					}
					ui.Text(stamp(time.Duration(m.Second)*time.Second)).Style(theme.Tabular, theme.Caption)
					ui.TextInput(note).Placeholder("添加备注").OnSubmit(save).OnTextKey(w.DismissOnEscape(cancel)).AutoFocus().Label("编辑书签备注").Style(s.Width(0), s.Grow(1))
					ui.Button("保存").OnClick(save)
					w.IconButton(w.X, "取消编辑", cancel, s.Size(28))
				})
			})
			ui.Dynamic(func() {
				rows := a.bookmarks.Get()[key]
				if len(rows) == 0 {
					w.EmptyState(p, w.Bookmark, "播放时按 "+a.binding("bookmark")+" 即可标记当前时间")
					return
				}
				drawerScroll(ui.ScrollView(), nil, p).Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Gap(6)).Children(func() {
					for _, m := range rows {
						at := time.Duration(m.Second) * time.Second
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4)).Children(func() {
							ui.Button(stamp(at)).OnClick(func() { a.seekTab(id, at) }).Style(theme.Tabular)
							ui.ButtonBase().Label("编辑书签备注").OnClick(func() { edit(m) }).Style(theme.HoverMotion(), s.Width(0), s.Grow(1), s.Align(s.Center), s.Gap(4), s.Padding(6), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.SurfaceHover)), s.Focused(s.Background(p.SurfaceHover)), s.When(func() bool { v := editing.Get(); return v != nil && v.Second == m.Second }, s.Background(p.AccentSoft))).Children(func() {
								label := m.Note
								if label == "" {
									label = "添加备注"
								}
								ui.Text(label).TooltipTruncated().Style(theme.Body, s.Width(0), s.Grow(1), s.MaxLines(1), s.TextColor(p.Text), s.When(m.Note == "", s.TextColor(p.TextMuted)))
								ui.Icon(w.Pencil).Style(s.Size(14), s.TextColor(p.TextMuted))
							})
							if v := a.video(id); v.IsPGC || v.BVID != "" {
								w.IconButton(w.Share, "复制时间链接", func() { mygo.Clipboard.WriteText(videoLink(v, m.Second)); a.toast("已复制书签链接") })
							}
							w.IconButton(w.Trash2, "删除书签", w.ConfirmDialog(p, "删除书签", "将删除 "+stamp(at)+" 处的书签和备注。", func() {
								if v := editing.Peek(); v != nil && v.Second == m.Second {
									cancel()
								}
								a.changeBookmark(id, key, m.Second, "", true)
							}))
						})
					}
				})
			})
		})
	})
}

func (a *App) transcript(b *playback, p theme.Palette) {
	query, slot := ui.NewSignal(""), ui.NewSignal("主字幕")
	type line struct {
		bili.SubtitleCue
		Index int
	}
	scroll := ui.NewScrollState()
	track := func() *subtitleState {
		if slot.Get() == "第二字幕" && b.vod.secondary.activeSub.Get() != 0 {
			return &b.vod.secondary
		}
		return &b.vod.subtitleState
	}
	rows := ui.NewMemoFunc(func() []line {
		q := strings.ToLower(strings.TrimSpace(query.Get()))
		var result []line
		for i, c := range track().subCues.Get() {
			if q == "" || strings.Contains(strings.ToLower(c.Content), q) {
				result = append(result, line{c, i})
			}
		}
		return result
	}, slices.Equal[[]line])
	ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
		w.SearchField(query, "搜索字幕内容", w.SearchOptions{Enter: func() {
			if hits := rows.Peek(); len(hits) > 0 && strings.TrimSpace(query.Peek()) != "" {
				a.seek(seconds(hits[0].From))
			}
		}})
		ui.Show(func() bool { return b.vod.secondary.activeSub.Get() != 0 }, func() {
			w.Select(slot, []string{"主字幕", "第二字幕"}).Style(s.Width(102))
		})
		a.subtitleButton(b, p)
	})
	ui.Watch(query.Get, func(_, _ string) { scroll.ScrollTo(0, 0) })
	ui.Watch(func() int64 { return track().activeSub.Get() }, func(_, _ int64) { scroll.ScrollTo(0, 0) })
	ui.DynamicOn(func() bool { return len(rows.Get()) == 0 }, func(empty bool) {
		if empty {
			ui.Dynamic(func() {
				switch {
				case b.vod.activeSub.Get() == 0:
					w.EmptyState(p, w.Captions, "点「字幕」选择在线字幕或加载本地文件")
				case track().subCues.Get() == nil:
					ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() { ui.Spinner().Label("正在加载字幕") })
				case len(track().subCues.Get()) == 0:
					w.EmptyState(p, w.Captions, "当前字幕为空")
				default:
					w.EmptyState(p, w.Search, "没有匹配的字幕")
				}
			})
			return
		}
		ui.Text(func() string {
			count := len(rows.Get())
			if strings.TrimSpace(query.Get()) != "" {
				return fmt.Sprintf("找到 %d 条 · 按回车跳到第一条", count)
			}
			return fmt.Sprintf("%d 条字幕 · 点击跳转", count)
		}).Style(theme.Caption, s.TextColor(p.TextMuted))
		drawerScroll(ui.List(rows, func(l line) line { return l }, func(l line, _ ui.ListRow) {
			ui.ButtonBase().Label("跳转到 "+l.Content).OnClick(func() { a.seek(seconds(l.From)) }).Style(theme.HoverMotion(), s.Width(s.Fill), s.Padding(8, 6), s.Gap(8), s.Radius(theme.RadiusSM), s.Hover(s.Background(p.OverlayHover)), s.Cursor(s.CursorPointer), s.When(func() bool { pos := a.ctrl.Progress.Get().Seconds(); return pos >= l.From && pos < l.To }, s.Background(p.AccentSoft))).Children(func() {
				ui.Text(stamp(seconds(l.From))).Style(theme.Caption, theme.Tabular, s.TextColor(p.AccentText))
				ui.Text(l.Content).Style(theme.Body, s.Width(0), s.Grow(1), s.TextColor(p.Text))
			})
		}).EstimatedRowHeight(44).Element, scroll, p).Style(s.Width(s.Fill), s.Height(0), s.Grow(1))
	})
}
