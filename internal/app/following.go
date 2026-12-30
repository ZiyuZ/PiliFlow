package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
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
	authors       map[int64]*authorState
	seasons       map[int64]*ui.Signal[bool]
}

func newSocial() *socialState {
	return &socialState{source: ui.NewSignal(dynamicSource{}), groups: ui.NewSignal((*result[bili.FollowGroup])(nil)), likes: make(map[string]*ui.Signal[likeState]), authors: make(map[int64]*authorState), seasons: make(map[int64]*ui.Signal[bool])}
}
func (s *socialState) reset() {
	s.loadingGroups = false
	s.source.Set(dynamicSource{})
	s.groups.Set(nil)
	clear(s.likes)
	clear(s.authors)
	clear(s.seasons)
}

type authorProfile struct{ name, face string }
type authorState struct {
	profile  *ui.Signal[authorProfile]
	followed *ui.Signal[bool]
	pending  bool
	version  uint64
}

func (s *socialState) author(mid int64) *authorState {
	if u := s.authors[mid]; u != nil {
		return u
	}
	u := &authorState{profile: ui.NewSignal(authorProfile{}), followed: ui.NewSignal(false)}
	if mid > 0 {
		s.authors[mid] = u
	}
	return u
}

// A space card is authoritative. A cached submission can fill missing fields.
func (u *authorState) remember(name, face string, space bool) {
	p := u.profile.Peek()
	if name != "" && (space || p.name == "") {
		p.name = name
	}
	if face != "" && (space || p.face == "") {
		p.face = face
	}
	u.profile.Set(p)
}
func (u *authorState) acceptFollow(version uint64, on bool) {
	if !u.pending && u.version == version {
		u.followed.Set(on)
	}
}

func (a *App) dynamicLikeButton(d bili.DynamicPost, p theme.Palette) {
	sig := a.social.likes[d.ID]
	if sig == nil {
		sig = ui.NewSignal(likeState{on: d.Liked, count: d.Likes})
		a.social.likes[d.ID] = sig
	}
	ui.DynamicOn(func() likeState {
		v := sig.Get()
		v.busy = false // Network completion only re-enables the existing button.
		return v
	}, func(v likeState) {
		label := "点赞"
		if v.on {
			label = "取消点赞"
		}
		dynamicMetric(p, w.ThumbsUp, label, countLabel(v.count), func() {
			a.toggleDynamicLike(d.ID, sig)
		}).Disabled(func() bool { return sig.Get().busy }).Style(s.When(v.on, s.TextColor(p.AccentText)))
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
func (a *App) groupStrip(p theme.Palette, strip *ui.ScrollState, current *ui.Signal[dynamicSource], choose func(dynamicSource)) {
	ui.DynamicOn(a.social.groups.Get, func(r *result[bili.FollowGroup]) {
		w.FilterStrip(p, strip, "关注分组", func(add w.FilterButton) {
			option := func(v dynamicSource, label string) {
				add(label, func() bool { return current.Get() == v }, func() { choose(v) })
			}
			option(dynamicSource{}, "全部关注")
			if r == nil {
				return
			}
			if r.err != nil {
				ui.Button("重新加载分组").OnClick(a.loadFollowGroups)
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
		}).Style(s.Width(0), s.Grow(1))
	})
}
func (a *App) followFilters(p theme.Palette, centered s.Attr) {
	open := ui.NewSignal(false)
	ui.OnCleanup(ui.Current().After(0, func() {
		if a.social.groups.Peek() == nil {
			a.loadFollowGroups()
		}
	}))
	ui.Row().Style(centered, s.Gap(8), s.Align(s.Center)).Children(func() {
		a.groupStrip(p, a.filterScroll(tabs.SectionDynamic), a.social.source, a.selectSource)
		ui.DynamicOn(a.social.source.Get, func(src dynamicSource) {
			if src.id > 0 && !src.group {
				w.RemovableChip(p, src.name, "取消 UP 主筛选", nil, func() { a.selectSource(dynamicSource{}) })
			}
		})
		w.ActionButton(ui.Button(""), w.User, "关注管理").OnClick(func() { open.Set(true) })
	})
	w.DialogFrame(p, open, "关注管理", 610, 16, func(panel ui.Element, p theme.Palette) {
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
	state := ui.NewSignal(&followPage{loading: true})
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
				next.rows = mergePage(d.rows, rows, func(r bili.Following) (int64, bool) { return r.MID, r.MID > 0 })
				next.more = next.more && len(next.rows) > len(d.rows)
				next.page++
			}
			return next, err
		}, func(next followPage, err error) {
			if err == nil {
				for _, row := range next.rows[len(d.rows):] {
					u := a.social.author(row.MID)
					u.remember(row.Name, row.Face, false)
					u.acceptFollow(0, true)
				}
			}
			next.loading = false
			next.err = err
			state.Set(&next)
		})
	}
	search := func() { filter.Set(dynamicSource{}); query = strings.TrimSpace(input.Peek()); load(false) }
	ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.TextInput(input).Placeholder("搜索已关注的 UP 主").OnSubmit(search).Label("搜索已关注的 UP 主").Style(s.Width(0), s.Grow(1))
		ui.Button("搜索").OnClick(search)
	})
	ui.Row().Style(s.Width(s.Fill)).Children(func() {
		a.groupStrip(p, ui.NewScrollState(), filter, func(src dynamicSource) { filter.Set(src); query = ""; input.Set(""); load(false) })
	})
	ui.OnCleanup(ui.Current().After(0, func() { load(false) }))
	rows := ui.NewMemoFunc(func() []bili.Following { return state.Get().rows }, nil)
	ui.Show(func() bool { return len(rows.Get()) > 0 }, func() {
		ui.List(rows, func(u bili.Following) int64 { return u.MID }, func(u bili.Following, _ ui.ListRow) {
			author := a.social.author(u.MID)
			ui.DynamicOn(author.profile.Get, func(profile authorProfile) {
				u := u
				if profile.name != "" {
					u.Name = profile.name
				}
				if profile.face != "" {
					u.Face = profile.face
				}
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.Padding(6)).Children(func() {
					w.Avatar(p, u.Face, u.Name, 38)
					ui.ButtonBase().Label(u.Name).Style(s.Grow(1), s.Width(0), s.Cursor(s.CursorPointer)).OnClick(func() { closePanel(); a.openUser(u.MID, u.Name, u.Face) }).Children(func() { ui.Text(u.Name).Style(theme.Body, s.MaxLines(1)) })
					ui.Button("查看动态").Label("查看 " + u.Name + " 的动态").OnClick(func() { closePanel(); a.selectSource(dynamicSource{id: u.MID, name: u.Name}) })
					a.followButton(u.MID)
				})
			})
		}).EstimatedRowHeight(60).Style(s.Width(s.Fill), s.Height(0), s.Grow(1)).TrackScroll(scroll)
	})
	ui.DynamicOn(state.Get, func(d *followPage) {
		switch {
		case d.err != nil:
			w.StateCard(p, w.User, "关注列表加载失败", friendlyError(d.err), "重试", func() { load(d.page > 0) })
		case d.more || d.loading:
			w.PageFooter(p, d.loading, false, func() { load(true) })
		case len(d.rows) == 0:
			w.EmptyState(p, w.User, "没有找到关注的 UP 主")
		}
	})
}
func (a *App) blockSpace(p theme.Palette, u *userSpaceState) {
	mid := u.mid
	author := a.social.author(mid)
	if a.bili == nil || fmt.Sprint(mid) == a.auth.Peek().Account.UID {
		return
	}
	confirm := w.ConfirmDialog(p, "加入黑名单", "该 UP 主将被加入你的哔哩哔哩黑名单。", func() {
		if !a.requireLogin() || author.pending {
			return
		}
		client := a.bili
		author.pending = true
		fetchPlayback(a, a.session, func(ctx context.Context) (bool, error) { return true, client.BlockUser(ctx, mid, true) }, func(_ bool, err error) {
			author.pending = false
			if err != nil {
				a.writeError(err)
				return
			}
			author.version++
			author.followed.Set(false)
			a.toast("已加入黑名单")
		})
	})
	w.MenuButton(ui.Button("更多").Label("更多空间操作"), func(m *w.Menu) { m.Item("加入黑名单").OnClick(confirm) })
}
