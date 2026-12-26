package app

import (
	"context"
	"fmt"
	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"strings"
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
		a.open(seasonSnapshot(t.SeasonID, t.EpisodeID, ""), true)
	case t.MID > 0:
		id := a.tabs.OpenUser(tabs.UserSnapshot{MID: t.MID, Name: fmt.Sprintf("UID %d", t.MID), Sort: "pubdate"}, false)
		a.activate(id)
	case t.RoomID > 0:
		a.openLiveRoom(bili.LiveRoom{RoomID: t.RoomID, Title: fmt.Sprintf("直播间 %d", t.RoomID)}, true)
	default:
		return false
	}
	return true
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
		a.open(tabs.VideoSnapshot{ID: id, BVID: id, AID: t.AID, Title: id, Author: "哔哩哔哩"}, true)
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
	w.DialogFrame(p, a.quick, "快捷搜索与跳转", 660, func(panel ui.Element) {
		input, selected := ui.NewSignal(""), ui.NewSignal(-1)
		stop, list, suggest := a.autocomplete()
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
		submit := func() {
			if i := selected.Peek(); i >= 0 && i < len(list.Peek()) {
				choose(list.Peek()[i])
				return
			}
			choose(input.Peek())
		}
		w.DialogTitle("快捷搜索与跳转", "关闭快捷搜索", func() { a.quick.Set(false) }, nil)
		w.SearchBar(p, input, ui.NewSignal(true), list, selected, submit, dismiss, nil, keyword)
		ui.Dynamic(func() {
			items := list.Get()
			if len(items) > 0 {
				w.SearchSuggestions(p, items, selected, choose)
			}
		})
		ui.Show(func() bool { return strings.TrimSpace(input.Get()) == "" }, func() {
			ui.Box().Style(s.Width(s.Fill), s.Gap(8), s.Columns(s.Repeat(3, s.Fr(1)))).Children(func() {
				for _, sec := range []tabs.BrowseSection{tabs.SectionHome, tabs.SectionHot, tabs.SectionLive, tabs.SectionDynamic, tabs.SectionMessages, tabs.SectionWatchLater, tabs.SectionFavorites, tabs.SectionHistory, tabs.SectionSettings} {
					item := sections[sec]
					w.ActionButton(ui.Button(""), item.icon, item.title).OnClick(func() { a.quick.Set(false); a.jump(sec) })
				}
			})
			ui.Dynamic(func() {
				h := a.searchHistory.Get()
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
