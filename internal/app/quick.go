package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/media"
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
		a.quick.Set(true)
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
func (a *App) openLinkedVideo(v media.Video, t bili.LinkTarget) {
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
	a.focusTab(id, true)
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
		a.openLinkedVideo(media.Video{Identity: media.Submission(id, t.AID, 0), Metadata: media.Metadata{Title: id, Author: "哔哩哔哩"}}, t)
		if t.CommentID > 0 {
			tab := a.tabs.ActiveID.Peek()
			a.pendingComment[tab] = commentTarget{t.CommentRoot, t.CommentID}
			a.tabs.SetDrawer(tab, true, tabs.DrawerTabComments)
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
		type option struct {
			group, title string
			icon         *ui.SVG
			run          func()
		}
		options := ui.NewMemoFunc(func() []option {
			q := strings.TrimSpace(input.Get())
			var rows []option
			for _, t := range matches() {
				rows = append(rows, option{"已打开", t.Title, nil, func() { a.quick.Set(false); a.activate(t.ID) }})
			}
			for _, sec := range append(defaultRail, tabs.SectionSettings) {
				title := sections[sec].title
				if strings.Contains(strings.ToLower(title), strings.ToLower(q)) {
					rows = append(rows, option{"页面", title, sections[sec].icon, func() { a.quick.Set(false); a.jump(sec) }})
				}
			}
			if !a.cfg.Get().Player.Incognito && strings.Contains("时间书签", q) {
				rows = append(rows, option{"快捷操作", "时间书签", w.Bookmark, func() {
					a.quick.Set(false)
					a.historyKind.Set(3)
					a.tabs.BrowseScroll[tabs.SectionHistory] = 0
					if sc := a.scroll[tabs.SectionHistory]; sc != nil {
						sc.ScrollTo(0, 0)
					}
					a.jump(tabs.SectionHistory)
				}})
			}
			if queue := a.queue.Get(); len(queue) > 0 && strings.Contains("打开播放队列", q) {
				rows = append(rows, option{"快捷操作", fmt.Sprintf("打开播放队列 · %d", len(queue)), w.Play, func() {
					a.quick.Set(false)
					a.openQueue(queue)
				}})
			}
			if q == "" {
				h := a.visibleQueries()
				for _, term := range h[:min(6, len(h))] {
					rows = append(rows, option{"最近搜索", term, nil, func() { choose(term) }})
				}
			} else {
				for _, term := range list.Get() {
					rows = append(rows, option{"搜索建议", term, nil, func() { choose(term) }})
				}
			}
			return rows
		}, nil)
		submit := func() {
			if i, rows := selected.Peek(), options.Peek(); i >= 0 && i < len(rows) {
				rows[i].run()
				return
			}
			choose(input.Peek())
		}
		panel.Style(s.MaxHeight(s.Percent(90)))
		w.DialogTitle("快捷搜索与跳转", "关闭快捷搜索", func() { a.quick.Set(false) }, nil)
		w.SearchBar(p, input, ui.NewSignal(true), func() int { return len(options.Peek()) }, selected, submit, func() { a.quick.Set(false) }, nil, keyword, nil, nil)
		window := ui.Current().Size()
		scroll := ui.NewScrollState()
		ui.Watch(input.Get, func(_, _ string) { scroll.ScrollTo(0, 0) })
		ui.ScrollView().TrackScroll(scroll).Style(s.Width(s.Fill), s.MinHeight(0), s.MaxHeight(func() float32 { return max(90, window.Get().Height*.9-164) }), s.Gap(8)).Children(func() {
			ui.Dynamic(func() {
				rows := options.Get()
				item := func(i int, o option, el ui.Element) {
					active := func() bool { return selected.Get() == i }
					el.Label(o.title).OnClick(o.run).Style(s.Cursor(s.CursorPointer), s.Radius(theme.RadiusSM), s.Hover(s.Background(p.TabHoverBg)), s.When(active, s.Background(p.AccentSoft), s.TextColor(p.AccentText)), s.Focused(s.Background(p.AccentSoft)))
					ui.Watch(active, func(on, _ bool) {
						if on {
							el.ScrollIntoView(ui.ScrollIntoViewOptions{})
						}
					})
				}
				if strings.TrimSpace(input.Get()) == "" {
					ui.Box().Style(s.Width(s.Fill), s.Gap(8), s.Columns(s.Repeat(3, s.Fr(1)))).Children(func() {
						for i, o := range rows {
							if o.icon != nil {
								item(i, o, w.ActionButton(ui.Button(""), o.icon, o.title))
							}
						}
					})
					if len(rows) > 0 && rows[len(rows)-1].group == "最近搜索" {
						ui.Text("最近搜索").Style(theme.Caption, s.TextColor(p.TextMuted))
						ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
							for i, o := range rows {
								if o.group == "最近搜索" {
									item(i, o, ui.Button(o.title).Style(s.MaxWidth(180), s.Radius(theme.RadiusPill)))
								}
							}
						})
					}
					return
				}
				group := ""
				for i, o := range rows {
					if o.group != group {
						group = o.group
						ui.Text(group).Style(theme.Caption, s.TextColor(p.TextMuted))
					}
					row := ui.ButtonBase().Style(theme.HoverMotion(), s.Width(s.Fill), s.Height(34), s.NoShrink(true), s.Padding(0, 10))
					item(i, o, row)
					row.Children(func() { ui.Text(o.title).TooltipTruncated().Style(s.Width(s.Fill), s.MaxLines(1)) })
				}
			})
		})
	})
}
