package app

import (
	"fmt"
	"slices"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type dynamicReading struct {
	scope    string
	scroll   *ui.ScrollState
	viewport ui.Element
	cards    map[string]ui.Element
	anchor   *ui.Signal[string]
	atTop    *ui.Signal[bool]
	seeking  *ui.Signal[bool]
}

func (a *App) readingScope(filter int) string {
	auth := a.auth.Get()
	if !auth.IsSignedIn() || auth.Account.UID == "" || a.cfg.Get().Player.Incognito {
		return ""
	}
	src := a.social.source.Get()
	return fmt.Sprintf("%s:%t:%d:%d", auth.Account.UID, src.group, src.id, filter)
}
func (a *App) dynamicMark(scope string) store.DynamicMark {
	for _, v := range a.dynamicMarks {
		if v.Scope == scope && scope != "" {
			return v
		}
	}
	return store.DynamicMark{Scope: scope}
}
func (a *App) lastDynamic(scope string) string {
	return a.dynamicMark(scope).ID
}
func (a *App) saveDynamic(scope, id string) {
	mark := a.dynamicMark(scope)
	if scope == "" || id == "" || mark.ID == id {
		return
	}
	mark.ID = id
	a.storeDynamicMark(mark)
}
func (a *App) storeDynamicMark(mark store.DynamicMark) {
	marks := slices.DeleteFunc(a.dynamicMarks, func(m store.DynamicMark) bool { return m.Scope == mark.Scope })
	a.dynamicMarks = append([]store.DynamicMark{mark}, marks[:min(len(marks), 47)]...)
	if a.scheduleSessionSave != nil {
		a.scheduleSessionSave()
	}
}

// Freeze only a rendered boundary. Reading on can update the next checkpoint,
// but revisits do not extend the lifetime of the current divider.
const dynamicDividerHold = 30 * time.Minute

func (a *App) holdDynamicDivider(scope, id string, now time.Time) {
	mark := a.dynamicMark(scope)
	// The reader may have reached another checkpoint while paging down
	// to a boundary that was not part of the first response.
	if scope == "" || id == "" || mark.ID == "" || mark.DividerUntil > now.Unix() {
		return
	}
	mark.DividerID, mark.DividerUntil = id, now.Add(dynamicDividerHold).Unix()
	a.storeDynamicMark(mark)
}

func (r *dynamicReading) pastTop() bool {
	h := r.viewport.Bounds().H
	return h > 0 && r.scroll.Y() >= h/2
}

// Navigation can unmount the cards before the idle timer has fired.
func (a *App) rememberDynamic() {
	r := a.activeReading
	if r == nil || r.scope == "" || r.seeking.Peek() || !r.pastTop() || a.cfg.Peek().Player.Incognito {
		return
	}
	a.saveDynamic(r.scope, r.visibleCard())
}

// Only an explicit request may move the viewport to the divider.
func (a *App) trackDynamicReading(scroll *ui.ScrollState, filter *ui.Signal[int]) *dynamicReading {
	scroll.ScrollTo(0, 0)
	r := &dynamicReading{scroll: scroll, cards: map[string]ui.Element{}, anchor: ui.NewSignal(""), atTop: ui.NewSignal(false), seeking: ui.NewSignal(false)}
	a.activeReading = r
	ui.OnCleanup(func() {
		if a.activeReading == r {
			a.activeReading = nil
		}
	})
	f, ctx := a.feeds[tabs.SectionDynamic], ui.Current()
	scope := ui.NewMemo(func() string { return a.readingScope(filter.Get()) })
	var pages int
	type visit struct {
		scope   string
		loading bool
	}
	ui.Watch(func() visit {
		d := f.state.Get()
		return visit{scope.Get(), d == nil || d.loading}
	}, func(v, _ visit) {
		r.scope = v.scope
		pages = 0
		r.seeking.Set(false)
		mark := a.dynamicMark(v.scope)
		id := mark.ID
		if mark.DividerUntil > ctx.Now().Unix() {
			id = mark.DividerID
		}
		r.anchor.Set(id)
	})
	ui.Effect(func() {
		key, y, d := scope.Get(), scroll.Y(), f.state.Get()
		if key == "" || scroll.Scrolling() || r.seeking.Get() || d == nil || d.loading || len(d.posts) == 0 {
			return
		}
		ui.OnCleanup(ctx.After(450*time.Millisecond, func() {
			// Remember the first post as a baseline for future new posts, but
			// never replace an established checkpoint with a small scroll.
			if key == scope.Peek() && scroll.Y() == y && (r.pastTop() || y == 0 && a.lastDynamic(key) == "") {
				a.saveDynamic(key, r.visibleCard())
			}
		}))
	})
	ui.Effect(func() {
		if !r.seeking.Get() {
			pages = 0
			return
		}
		d, id := f.state.Get(), r.anchor.Get()
		if d == nil || d.loading || d.loadingMore {
			return
		}
		ui.OnCleanup(ctx.After(16*time.Millisecond, func() {
			if d != f.state.Peek() || id == "" || !r.seeking.Peek() {
				return
			}
			// The divider completes the jump once its first layout is ready.
			if _, ok := r.cards[id]; ok {
				return
			}
			if canAppend(d) && d.errText == "" && pages < 8 {
				pages++
				a.loadFeed(tabs.SectionDynamic, 0, true)
				return
			}
			r.seeking.Set(false)
			a.toast("暂未找到上次阅读的动态，可继续向下加载")
		}))
	})
	return r
}

func (r *dynamicReading) visibleCard() string {
	view := r.viewport.Bounds()
	var best ui.Rect
	id := ""
	for key, el := range r.cards {
		b := el.Bounds()
		if b.H <= 0 || b.Y >= view.Y+view.H || b.Y+b.H <= view.Y+min(b.H/2, 60) {
			continue
		}
		// Prefer the leftmost card crossing the top reading line.
		y := max(view.Y, b.Y)
		if id == "" || y < best.Y || y == best.Y && b.X < best.X {
			id = key
			best = b
			best.Y = y
		}
	}
	return id
}

func (r *dynamicReading) button(p theme.Palette) {
	ui.Show(func() bool { return r.anchor.Get() != "" && !r.atTop.Get() }, func() {
		ui.DynamicOn(r.seeking.Get, func(on bool) {
			label, icon := "回到上次阅读", w.Bookmark
			if on {
				label, icon = "取消定位", w.X
			}
			w.IconButton(icon, label, func() { r.seeking.Set(!on) }, s.Size(30), s.TextColor(p.AccentText), s.Background(p.AccentSoft))
		})
	})
}
func (r *dynamicReading) divider(p theme.Palette) {
	el := ui.Row().Label("上次阅读分割线").Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.Padding(4, 0))
	el.Children(func() {
		line := func() { ui.Box().Style(s.Grow(1), s.Height(1), s.Background(p.Accent.Alpha(.48))) }
		line()
		ui.Icon(w.Bookmark).Style(s.Size(14), s.TextColor(p.AccentText))
		ui.Text("上次看到这里").Style(theme.Caption, s.FontWeight(600), s.TextColor(p.AccentText))
		line()
	})
	// A manual jump is one-shot: later height changes must not pull the
	// reader back to the divider.
	ui.Watch(func() bool {
		return r.seeking.Get() && el.Size().Get().Height > 0
	}, func(ready, _ bool) {
		if ready {
			r.scroll.ScrollTo(0, max(0, r.scroll.Y()+el.Bounds().Y-r.viewport.Bounds().Y-10))
			r.seeking.Set(false)
		}
	})
}

func (r *dynamicReading) trackCard(id string, el ui.Element) {
	r.cards[id] = el
	ui.OnCleanup(func() {
		if r.cards[id] == el {
			delete(r.cards, id)
		}
	})
}
