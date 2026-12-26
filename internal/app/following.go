package app

import (
	"context"
	"fmt"
	"github.com/ZiyuZ/PiliFlow/internal/bili"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"strconv"
	"strings"
)

type dynamicSource struct {
	id    int64
	name  string
	group bool
}
type likeState struct {
	on, busy bool
	count    int64
}
type socialState struct {
	loadingGroups bool
	source        *ui.Signal[dynamicSource]
	groups        *ui.Signal[*result[bili.FollowGroup]]
	likes         map[string]*ui.Signal[likeState]
	followed      map[int64]*ui.Signal[bool]
}

func newSocial() *socialState {
	return &socialState{source: ui.NewSignal(dynamicSource{}), groups: ui.NewSignal((*result[bili.FollowGroup])(nil)), likes: make(map[string]*ui.Signal[likeState]), followed: make(map[int64]*ui.Signal[bool])}
}
func (s *socialState) reset() {
	s.loadingGroups = false
	s.source.Set(dynamicSource{})
	s.groups.Set(nil)
	clear(s.likes)
	clear(s.followed)
}
func (a *App) dynamicLikeButton(d bili.DynamicPost, p theme.Palette) {
	sig := a.social.likes[d.ID]
	if sig == nil {
		sig = ui.NewSignal(likeState{on: d.Liked, count: d.Likes})
		a.social.likes[d.ID] = sig
	}
	ui.DynamicOn(sig.Get, func(v likeState) {
		label := "点赞"
		if v.on {
			label = "取消点赞"
		}
		w.ActionButton(ui.ButtonBase(), w.ThumbsUp, countLabel(v.count)).Label(label+"  "+countLabel(v.count)).Tooltip(label).Disabled(v.busy).Style(s.Width(s.Fill), s.Height(28), s.Justify(s.Center), s.TextColor(p.TextMuted), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.When(v.on, s.TextColor(p.AccentText), s.Background(p.AccentSoft)), s.Hover(s.TextColor(p.Accent))).OnClick(func() { a.toggleDynamicLike(d.ID, sig) })
	})
}
func (a *App) toggleDynamicLike(id string, sig *ui.Signal[likeState]) {
	prev := sig.Peek()
	if prev.busy || !a.requireLogin() || a.bili == nil {
		return
	}
	next := likeState{on: !prev.on, busy: true, count: prev.count + 1}
	if prev.on {
		next.count = max(0, prev.count-1)
	}
	sig.Set(next)
	client := a.bili
	fetchPlayback(a, a.session, func(ctx context.Context) (bool, error) { return next.on, client.LikeDynamic(ctx, id, next.on) }, func(_ bool, err error) {
		if a.social.likes[id] != sig {
			return
		}
		if err != nil {
			sig.Set(prev)
			a.writeError(err)
			return
		}
		next.busy = false
		sig.Set(next)
	})
}
func (a *App) selectSource(source dynamicSource) {
	a.social.source.Set(source)
	a.refreshDynamic()
}
func (a *App) loadFollowGroups() {
	if a.bili == nil || a.social.loadingGroups || !a.auth.Peek().IsSignedIn() || a.auth.Peek().Account.UID == "" {
		return
	}
	client := a.bili
	a.social.loadingGroups = true
	fetchPlayback(a, a.session, client.FollowGroups, func(groups []bili.FollowGroup, err error) {
		a.social.loadingGroups = false
		if !a.auth.Peek().IsSignedIn() {
			return
		}
		a.social.groups.Set(&result[bili.FollowGroup]{groups, err})
	})
}
func (a *App) groupStrip(p theme.Palette, current *ui.Signal[dynamicSource], choose func(dynamicSource)) {
	w.HorizontalStrip(ui.NewScrollState()).Style(s.Grow(1), s.Gap(6)).Children(func() {
		option := func(v dynamicSource, label string) {
			ui.Button(label).Style(s.NoShrink(true), s.Radius(theme.RadiusPill), s.When(func() bool { return current.Get() == v }, s.Background(p.AccentSoft), s.TextColor(p.AccentText))).OnClick(func() { choose(v) })
		}
		option(dynamicSource{}, "全部关注")
		ui.DynamicOn(a.social.groups.Get, func(r *result[bili.FollowGroup]) {
			if r == nil {
				return
			}
			if r.err != nil {
				ui.Button("重试分组").OnClick(a.loadFollowGroups)
				return
			}
			special := false
			for _, g := range r.items {
				if g.ID == -10 {
					special = true
				}
				if g.Name != "" {
					option(dynamicSource{g.ID, g.Name, true}, g.Name)
				}
			}
			if !special {
				option(dynamicSource{-10, "特别关注", true}, "特别关注")
			}
		})
	})
}
func (a *App) followFilters(p theme.Palette) {
	open := ui.NewSignal(false)
	ui.OnCleanup(ui.Current().After(0, func() {
		if a.social.groups.Peek() == nil {
			a.loadFollowGroups()
		}
	}))
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Padding(0, theme.PagePadX), s.Align(s.Center)).Children(func() {
		a.groupStrip(p, a.social.source, a.selectSource)
		ui.DynamicOn(a.social.source.Get, func(src dynamicSource) {
			if src.id > 0 && !src.group {
				w.RemovableChip(p, src.name, "取消 UP 主筛选", nil, func() { a.selectSource(dynamicSource{}) })
			}
		})
		w.ActionButton(ui.Button(""), w.User, "关注管理").OnClick(func() { open.Set(true) })
	})
	w.DialogFrame(p, open, "关注管理", 610, func(panel ui.Element) {
		panel.Style(s.Height(s.Percent(78)), s.MaxHeight(680))
		closePanel := func() { open.Set(false) }
		w.DialogTitle("关注管理", "关闭关注管理", closePanel, nil)
		a.followList(p, closePanel)
	})
}

type followPage struct {
	rows          []bili.Following
	more, loading bool
	page          int
	err           error
}

func (a *App) followList(p theme.Palette, closePanel func()) {
	state := ui.NewSignal(&followPage{})
	filter := ui.NewSignal(dynamicSource{})
	input := ui.NewSignal("")
	uid, _ := strconv.ParseInt(a.auth.Peek().Account.UID, 10, 64)
	scroll := ui.NewScrollState()
	var cancel context.CancelFunc
	var query string
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	load := func(more bool) {
		if cancel != nil {
			cancel()
		}
		ctx, stop := context.WithCancel(a.session)
		cancel = stop
		src, q, client := filter.Peek(), query, a.bili
		d := followPage{}
		if more {
			d = *state.Peek()
		} else {
			scroll.ScrollTo(0, 0)
		}
		d.loading = true
		d.err = nil
		state.Set(&d)
		fetchPlayback(a, ctx, func(ctx context.Context) (followPage, error) {
			next := d
			var rows []bili.Following
			var err error
			if src.group {
				rows, next.more, err = client.GroupMembers(ctx, uid, src.id, d.page+1)
			} else {
				rows, next.more, err = client.Followings(ctx, uid, d.page+1, q)
			}
			if err == nil {
				seen := make(map[int64]bool, len(d.rows))
				for _, r := range d.rows {
					seen[r.MID] = true
				}
				next.rows = d.rows[:len(d.rows):len(d.rows)]
				for _, r := range rows {
					if r.MID > 0 && !seen[r.MID] {
						next.rows = append(next.rows, r)
						seen[r.MID] = true
					}
				}
				next.more = next.more && len(next.rows) > len(d.rows)
				next.page++
			}
			return next, err
		}, func(next followPage, err error) { next.loading = false; next.err = err; state.Set(&next) })
	}
	search := func() { filter.Set(dynamicSource{}); query = strings.TrimSpace(input.Peek()); load(false) }
	ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.TextInput(input).Placeholder("搜索全部关注").OnSubmit(search).Label("搜索已关注 UP 主").Style(s.Width(0), s.Grow(1))
		ui.Button("搜索").OnClick(search)
	})
	ui.Row().Style(s.Width(s.Fill)).Children(func() {
		a.groupStrip(p, filter, func(src dynamicSource) { filter.Set(src); query = ""; input.Set(""); load(false) })
	})
	ui.OnCleanup(ui.Current().After(0, func() { load(false) }))
	rows := ui.NewMemoFunc(func() []bili.Following { return state.Get().rows }, nil)
	ui.List(rows, func(u bili.Following) int64 { return u.MID }, func(u bili.Following, _ ui.ListRow) {
		sig := a.social.followed[u.MID]
		if sig == nil {
			sig = ui.NewSignal(true)
			a.social.followed[u.MID] = sig
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.Padding(6)).Children(func() {
			w.Avatar(p, u.Face, u.Name, 38)
			ui.ButtonBase().Label(u.Name).Style(s.Grow(1), s.Width(0), s.Cursor(s.CursorPointer)).OnClick(func() { closePanel(); a.openUser(u.MID, u.Name, u.Face) }).Children(func() { ui.Text(u.Name).Style(theme.Body, s.MaxLines(1)) })
			ui.Button("看动态").Label("查看 " + u.Name + " 的动态").OnClick(func() { closePanel(); a.selectSource(dynamicSource{id: u.MID, name: u.Name}) })
			a.followButton(u.MID, sig)
		})
	}).EstimatedRowHeight(60).Style(s.Width(s.Fill), s.Height(0), s.Grow(1)).TrackScroll(scroll)
	ui.DynamicOn(state.Get, func(d *followPage) {
		switch {
		case d.err != nil:
			w.StateCard(p, w.User, "加载关注失败", friendlyError(d.err), "重试", func() { load(d.page > 0) })
		case d.more || d.loading:
			w.PageFooter(p, d.loading, false, func() { load(true) })
		case len(d.rows) == 0:
			ui.Text("没有找到关注的 UP 主").Style(theme.Caption, s.TextColor(p.TextMuted))
		}
	})
}
func (a *App) blockSpace(p theme.Palette, u *userSpaceState) {
	mid := u.mid
	if a.bili == nil || fmt.Sprint(mid) == a.auth.Peek().Account.UID {
		return
	}
	confirm := w.ConfirmDialog(p, "加入黑名单", "该 UP 主将被加入你的哔哩哔哩黑名单。", func() {
		if !a.requireLogin() || a.followPending[mid] {
			return
		}
		client := a.bili
		a.followPending[mid] = true
		fetchPlayback(a, a.session, func(ctx context.Context) (bool, error) { return true, client.BlockUser(ctx, mid, true) }, func(_ bool, err error) {
			delete(a.followPending, mid)
			if err != nil {
				a.writeError(err)
				return
			}
			a.bumpFollowVersion(mid)
			if sig := a.social.followed[mid]; sig != nil {
				sig.Set(false)
			}
			if a.users[u.id] == u {
				u.followed.Set(false)
			}
			a.toast("已加入黑名单")
		})
	})
	ui.Button("更多").Label("空间更多操作").PopoverMenuButton(func(m *ui.Menu) { styleMenu(m); m.Item("加入黑名单").OnClick(confirm) })
}
