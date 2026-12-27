package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var scales = []float64{.85, .9, 1, 1.1, 1.25, 1.5}

func scaleIndex(scale float64) int {
	for i := 1; i < len(scales); i++ {
		if scale < (scales[i-1]+scales[i])/2 {
			return i - 1
		}
	}
	return len(scales) - 1
}
func (a *App) setScale(scale float64) {
	a.change(func(c *store.Config) { c.Appearance.UIScale = scale })
}
func (a *App) bindZoom(ctx *ui.Context) {
	ui.Watch(func() float64 { return a.cfg.Get().Appearance.UIScale }, func(v, _ float64) {
		if v > 0 {
			ctx.SetZoom(float32(v))
		}
	})
}
func (a *App) globalKeys(ctx *ui.Context) {
	a.bindZoom(ctx)
	ui.Shortcut(ui.Ctrl, ui.KeyK, func() {
		if !ctx.FocusTakesText() {
			a.quick.Set(true)
		}
	})
	ui.Shortcut(ui.Ctrl, ui.KeyV, func() {
		if !ctx.FocusTakesText() {
			q := strings.TrimSpace(mygo.Clipboard.ReadText())
			if targetPrefix.MatchString(q) {
				a.resolveInput(q, true)
			}
		}
	})
	for key, delta := range map[ui.Key]int{ui.KeyEqual: 1, ui.KeyMinus: -1, ui.Key0: 0} {
		ui.Shortcut(ui.Ctrl, key, func() {
			if len(a.imageLightbox.Peek().pics) > 0 {
				return
			}
			if delta == 0 {
				a.setScale(1)
				return
			}
			i := scaleIndex(a.cfg.Peek().Appearance.UIScale)
			a.setScale(scales[max(0, min(len(scales)-1, i+delta))])
		})
	}
	for i, key := range []ui.Key{ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9} {
		ui.Shortcut(ui.Ctrl, key, func() {
			list := a.tabs.Tabs.Peek()
			index := i + 1
			if key == ui.Key9 {
				index = len(list) - 1
			}
			if index >= 0 && index < len(list) {
				a.activate(list[index].ID)
			}
		})
	}
	cycle := func(delta int) {
		list := a.tabs.Tabs.Peek()
		for i, t := range list {
			if t.ID == a.tabs.ActiveID.Peek() {
				a.activate(list[(i+delta+len(list))%len(list)].ID)
				return
			}
		}
	}
	ui.Shortcut(ui.Ctrl, ui.KeyTab, func() { cycle(1) })
	ui.Shortcut(ui.Ctrl|ui.Shift, ui.KeyTab, func() { cycle(-1) })
}
func (a *App) openSpecial(t bili.LinkTarget) bool {
	switch {
	case t.ReadingURL() != "":
		a.article.Set(t)
	case t.EpisodeID > 0 || t.SeasonID > 0:
		a.openLinkedVideo(seasonSnapshot(t.SeasonID, t.EpisodeID, ""), t)
	case t.MID > 0:
		id := a.tabs.OpenUser(tabs.UserSnapshot{MID: t.MID, Name: fmt.Sprintf("UID %d", t.MID), Sort: "pubdate"})
		a.activate(id)
	case t.RoomID > 0:
		a.openLiveRoom(bili.LiveRoom{RoomID: t.RoomID, Title: fmt.Sprintf("直播间 %d", t.RoomID)}, true)
	default:
		return false
	}
	return true
}
func (a *App) openLinkedVideo(v tabs.VideoSnapshot, t bili.LinkTarget) {
	if !t.Timed && t.Part == 0 {
		a.open(v, true)
		return
	}
	a.activateLinkedVideo(a.openVideoTab(v), t)
}

func (a *App) activateLinkedVideo(id tabs.TabID, t bili.LinkTarget) {
	if a.playIntent[id] == finished {
		a.playIntent[id] = stayPaused
	}
	a.linkJump[id] = t
	a.activate(id)
	// A warm session already has its metadata. Cold sessions consume the link when the detail arrives.
	if b := a.live.Peek(); b.isVOD() && b.id == id && b.vod.detail.Peek() != nil {
		if _, ok := a.linkJump[id]; !ok {
			return
		}
		part := max(0, t.Part-1)
		if a.video(id).PartIndex != part || b.stream.Peek() == nil {
			a.loadPart(b, part, float64(t.Seconds), b.qn)
			return
		}
		delete(a.linkJump, id)
		b.vod.skipCloudResume = true
		b.vod.resumePromptSec.Set(0)
		a.seek(seconds(float64(t.Seconds)))
	}
}
func (a *App) openTarget(t bili.LinkTarget) {
	if a.openSpecial(t) {
		return
	}
	id := t.BVID
	if id == "" {
		id = bili.BVIDForAID(t.AID)
	}
	if id != "" {
		a.openLinkedVideo(tabs.VideoSnapshot{ID: id, BVID: id, AID: t.AID, Title: id, Author: "哔哩哔哩"}, t)
		if t.CommentID > 0 {
			tab := a.tabs.ActiveID.Peek()
			a.pendingComment[tab] = commentTarget{t.CommentRoot, t.CommentID}
			a.tabs.UpdateVideo(tab, func(v *tabs.VideoSnapshot) { v.DrawerOpen = true; v.DrawerTab = tabs.DrawerTabComments })
			if b := a.live.Peek(); b.isVOD() && b.id == tab && b.vod.oid > 0 {
				a.openVideoComments(b)
			}
		}
	} else {
		a.toast(errResolveLink.Error())
	}
}
func (a *App) resolveInput(q string, interactive bool) {
	if interactive {
		a.linkGen++
	}
	if t, ok := bili.ParseLink(q); ok {
		a.openTarget(t)
		return
	}
	client, ctx := a.bili, a.session
	if client == nil {
		a.toast(errResolveLink.Error())
		return
	}
	gen, id := a.linkGen, a.tabs.ActiveID.Peek()
	fetchPlayback(a, ctx, func(ctx context.Context) (bili.LinkTarget, error) {
		t, ok := client.ResolveLink(ctx, q)
		if !ok {
			return t, errResolveLink
		}
		return t, nil
	}, func(t bili.LinkTarget, err error) {
		if interactive && (gen != a.linkGen || id != a.tabs.ActiveID.Peek()) {
			return
		}
		if err != nil {
			a.toast(err.Error())
			return
		}
		a.openTarget(t)
	})
}
func (a *App) quickDialog(p theme.Palette) {
	w.DialogFrame(p, a.quick, "快捷搜索与跳转", 660, 16, func(panel ui.Element, p theme.Palette) {
		input, selected := ui.NewSignal(""), ui.NewSignal(-1)
		stop, list, suggest := a.autocomplete(nil)
		ui.OnCleanup(stop)
		dismiss := func() { stop(); list.Set(nil); selected.Set(-1) }
		ui.Watch(input.Get, func(q, _ string) { dismiss(); suggest(strings.TrimSpace(q)) })
		choose := func(q string) {
			q = strings.TrimSpace(q)
			if q == "" {
				return
			}
			a.quick.Set(false)
			if !keyword(q) {
				a.resolveInput(q, true)
				return
			}
			a.newTab()
			id := a.tabs.ActiveID.Peek()
			tab := a.searchTab(id)
			tab.input.Set(q)
			a.search(id, tab.feed, q)
		}
		matches := func() []tabs.Tab {
			q := strings.ToLower(strings.TrimSpace(input.Get()))
			if q == "" {
				return nil
			}
			var out []tabs.Tab
			for _, t := range a.tabs.Tabs.Get() {
				if t.ID == tabs.BrowseTabID {
					continue
				}
				if t.Kind == tabs.KindNewTab {
					if d := a.searchTab(t.ID).state.Get(); d != nil && keyword(d.query) {
						t.Title = "搜索 · " + d.query
					}
				}
				title := t.Title
				if v := t.Video; v != nil {
					title += " " + v.Author + " " + v.BVID
				}
				if strings.Contains(strings.ToLower(title), q) {
					out = append(out, t)
				}
			}
			return out
		}
		switchTo := func(t tabs.Tab) { a.quick.Set(false); a.activate(t.ID) }
		submit := func() {
			if i := selected.Peek(); i >= 0 && i < len(list.Peek()) {
				choose(list.Peek()[i])
				return
			}
			choose(input.Peek())
		}
		w.DialogTitle("快捷搜索与跳转", "关闭快捷搜索", func() { a.quick.Set(false) }, nil)
		w.SearchBar(p, input, ui.NewSignal(true), list, selected, submit, dismiss, nil, keyword, nil)
		ui.Dynamic(func() {
			hits := matches()
			if len(hits) == 0 {
				return
			}
			ui.Text(fmt.Sprintf("已打开 · %d", len(hits))).Style(theme.Caption, s.TextColor(p.TextMuted))
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(112)).Children(func() {
				for _, t := range hits {
					ui.ButtonBase().Label("切换到 "+t.Title).OnClick(func() { switchTo(t) }).Style(theme.HoverMotion(), s.Height(36), s.Width(s.Fill), s.Radius(theme.RadiusSM), s.Padding(0, 10), s.Hover(s.Background(p.TabHoverBg)), s.Cursor(s.CursorPointer)).Children(func() {
						ui.Text(t.Title).Style(s.Width(s.Fill), s.MaxLines(1), s.TextColor(p.Text))
					})
				}
			})
		})
		ui.Dynamic(func() {
			items := list.Get()
			if len(items) > 0 {
				w.SearchSuggestions(p, items, selected, choose)
			}
		})
		ui.Show(func() bool { return strings.TrimSpace(input.Get()) == "" }, func() {
			ui.Box().Style(s.Width(s.Fill), s.Gap(8), s.Columns(s.Repeat(3, s.Fr(1)))).Children(func() {
				for _, sec := range append(defaultRail, tabs.SectionSettings) {
					item := sections[sec]
					w.ActionButton(ui.Button(""), item.icon, item.title).OnClick(func() { a.quick.Set(false); a.jump(sec) })
				}
			})
			ui.Dynamic(func() {
				q := a.queue.Get()
				if !a.cfg.Get().Player.Incognito || len(q) > 0 {
					ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						if !a.cfg.Peek().Player.Incognito {
							w.ActionButton(ui.Button(""), w.Bookmark, "时间书签").OnClick(func() {
								a.quick.Set(false)
								a.historyKind.Set(3)
								a.tabs.BrowseScroll[tabs.SectionHistory] = 0
								if scroll := a.scroll[tabs.SectionHistory]; scroll != nil {
									scroll.ScrollTo(0, 0)
								}
								a.jump(tabs.SectionHistory)
							})
						}
						if len(q) > 0 {
							w.ActionButton(ui.Button(""), w.Play, fmt.Sprintf("打开播放队列 · %d", len(q))).OnClick(func() {
								a.quick.Set(false)
								a.openQueue(q)
							})
						}
					})
				}
				h := a.visibleQueries()
				if len(h) == 0 {
					return
				}
				ui.Text("最近搜索").Style(theme.Caption, s.TextColor(p.TextMuted))
				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
					for _, q := range h[:min(6, len(h))] {
						ui.Button(q).OnClick(func() { choose(q) }).Style(s.MaxWidth(180), s.Radius(theme.RadiusPill))
					}
				})
			})
		})
	})
}
