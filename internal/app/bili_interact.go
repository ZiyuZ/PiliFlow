package app

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type interactionState struct {
	relation               *ui.Signal[bili.VideoRelation]
	busy, favOpen          *ui.Signal[bool]
	folders                *ui.Signal[*result[bili.FavFolderWithState]]
	relationGen, folderGen uint64
	mode                   *ui.Signal[int]
}

func newInteractionState() interactionState {
	return interactionState{
		relation: ui.NewSignal(bili.VideoRelation{}), busy: ui.NewSignal(false), favOpen: ui.NewSignal(false),
		folders: ui.NewSignal((*result[bili.FavFolderWithState])(nil)),
		mode:    ui.NewSignal(0),
	}
}

func (a *App) requireLogin() bool {
	if a.auth.Peek().IsSignedIn() {
		return true
	}
	a.loginOpen.Set(true)
	return false
}

func (a *App) fetchRelations(b *playback) {
	d := b.vod.detail.Peek()
	if d == nil || !a.auth.Peek().IsSignedIn() {
		return
	}
	client, bvid := a.bili, onlineID(a.video(b.id))
	mid := d.AuthorMID
	version := a.followVersion[mid]
	b.vod.relationGen++
	gen := b.vod.relationGen
	fetchPlayback(a, b.ctx, func(ctx context.Context) (bili.VideoRelation, error) {
		return client.FetchVideoRelation(ctx, bvid, d.AID)
	}, func(r bili.VideoRelation, err error) {
		if err != nil {
			return
		}
		if gen == b.vod.relationGen {
			b.vod.relation.Set(r)
		}
		// Following and video actions have independent optimistic updates.
		if mid > 0 && version == a.followVersion[mid] && !a.followPending[mid] {
			b.followed.Set(r.Followed)
		}
	})
}

func (a *App) fetchFollow(b *playback, mid int64) {
	client := a.bili
	if mid <= 0 {
		return
	}
	version := a.followVersion[mid]
	fetchPlayback(a, b.ctx, func(ctx context.Context) (bool, error) { return client.FetchFollowState(ctx, mid) }, func(f bool, err error) {
		if err == nil && version == a.followVersion[mid] && !a.followPending[mid] {
			b.followed.Set(f)
		}
	})
}

func (a *App) followButton(mid int64, state *ui.Signal[bool]) {
	if mid <= 0 {
		return
	}
	toggle := func() {
		if !a.requireLogin() || a.followPending[mid] {
			return
		}
		old := state.Peek()
		apply := func(v bool) {
			state.Set(v)
			if s := a.social.followed[mid]; s != nil {
				s.Set(v)
			}
			for _, u := range a.users {
				if u.mid == mid {
					u.followed.Set(v)
				}
			}
			if b := a.live.Peek(); b != nil && (b.isVOD() && b.vod.detail.Peek() != nil && b.vod.detail.Peek().AuthorMID == mid || b.isLive() && b.live.room.Peek().UID == mid) {
				b.followed.Set(v)
			}
		}
		a.bumpFollowVersion(mid)
		a.followPending[mid] = true
		apply(!old)
		client := a.bili
		fetchPlayback(a, a.session, func(ctx context.Context) (bool, error) { return !old, client.SetFollow(ctx, mid, !old) }, func(v bool, err error) {
			delete(a.followPending, mid)
			a.bumpFollowVersion(mid)
			if err != nil {
				apply(old)
				a.writeError(err)
				return
			}
			apply(v)
		})
	}
	ui.DynamicOn(state.Get, func(on bool) {
		if on {
			ui.Button("已关注").OnClick(toggle).Style(s.NoShrink(true))
		} else {
			ui.PrimaryButton("关注").OnClick(toggle).Style(s.NoShrink(true))
		}
	})
}

func (a *App) writeError(err error) {
	if a.expireAuth(err) {
		a.loginOpen.Set(true)
	} else {
		a.toast("操作失败 · " + friendlyError(err))
	}
}

func boolCount(v bool) int64 {
	if v {
		return 1
	}
	return 0
}

type relationAction string

const (
	likeAction     relationAction = ""
	coinAction     relationAction = "投币成功"
	tripleAction   relationAction = "一键三连成功"
	favoriteAction relationAction = "收藏已更新"
)

func (a *App) changeRelation(b *playback, write func(context.Context, bili.VideoRelation) (bili.VideoRelation, error), action relationAction) {
	if !a.requireLogin() || b.vod.busy.Peek() || b.ctx.Err() != nil {
		return
	}
	old := b.vod.relation.Peek()
	b.vod.relationGen++
	b.vod.busy.Set(true)
	var destinations []int64
	var aid int64
	client := a.bili
	if action == tripleAction && !old.Favorited {
		item := b.vod.detail.Peek().VideoItem
		aid = item.AID
		for id := range a.matchingFolders(item, true) {
			destinations = append(destinations, id)
		}
	}
	type result struct {
		next      bili.VideoRelation
		folderErr error
	}
	fetchPlayback(a, b.ctx, func(ctx context.Context) (result, error) {
		next, err := write(ctx, old)
		r := result{next: next}
		if err == nil && next.Favorited && len(destinations) > 0 {
			r.folderErr = client.EditFavorite(ctx, aid, destinations, nil)
		}
		return r, err
	}, func(r result, err error) {
		next := r.next
		b.vod.busy.Set(false)
		if err != nil {
			a.writeError(err)
			return
		}
		d := *b.vod.detail.Peek()
		d.Likes = max(0, d.Likes+boolCount(next.Liked)-boolCount(old.Liked))
		d.Coins = max(0, d.Coins+int64(next.Coins-old.Coins))
		d.Favorites = max(0, d.Favorites+boolCount(next.Favorited)-boolCount(old.Favorited))
		b.vod.relation.Set(next)
		b.vod.favOpen.Set(false)
		b.vod.detail.Set(&d)
		if old.Favorited != next.Favorited || action == favoriteAction {
			a.feeds[tabs.SectionFavorites].reset()
			a.favoritesCount.Set(-1)
			a.loadBadgeCounts()
		}
		switch {
		case r.folderErr != nil:
			a.toast("三连成功，自动整理失败 · " + friendlyError(r.folderErr))
		case len(destinations) > 0 && next.Favorited:
			a.toast(fmt.Sprintf("三连成功，已整理到 %d 个收藏夹", len(destinations)))
		case action != "":
			a.toast(string(action))
		}
	})
}

func (a *App) interactionBar(b *playback, d *bili.VideoDetail, p theme.Palette) {
	client, bvid := a.bili, ui.Untrack(func() string { return onlineID(a.video(b.id)) })
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Padding(8, 10), s.Radius(theme.RadiusMD), s.Background(p.Bg), s.BorderWidth(1), s.BorderColor(p.Hairline)).Children(func() {
		ui.ButtonBase().Label(d.Author).OnClick(func() { a.openUser(d.AuthorMID, d.Author, d.AuthorFace) }).Style(theme.HoverMotion(), s.Grow(1), s.MinWidth(0), s.Gap(10), s.Justify(s.Start), s.Cursor(s.CursorPointer), s.Hover(s.TextColor(p.Accent))).Children(func() {
			w.Avatar(p, d.AuthorFace, d.Author, 34)
			ui.Text(d.Author).Style(theme.Body, s.FontWeight(600), s.MinWidth(0), s.MaxLines(1))
		})
		a.followButton(d.AuthorMID, b.followed)
	})
	ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(4, s.Fr(1))), s.Gap(6), s.Padding(4), s.Background(p.Bg), s.BorderWidth(1), s.BorderColor(p.Hairline), s.Radius(theme.RadiusMD)).Children(func() {
		button := func(icon *ui.SVG, label, text string, on func(bili.VideoRelation) bool) ui.Element {
			return ui.ButtonBase().Label(label).Tooltip(label).Disabled(b.vod.busy.Get).Style(theme.TapMotion(), s.Width(s.Fill), s.MinWidth(0), s.Height(48), s.Justify(s.Center), s.Padding(4), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.TextColor(p.TextSecondary), s.Hover(s.Background(p.OverlayHover)), s.When(func() bool { return on(b.vod.relation.Get()) }, s.TextColor(p.Accent))).Children(func() {
				ui.Column().Style(s.Align(s.Center), s.Gap(3)).Children(func() {
					ui.Icon(icon).Style(s.Size(16))
					ui.Text(text).Style(theme.Micro, theme.Tabular, s.MaxLines(1))
				})
			})
		}
		button(w.ThumbsUp, "点赞", countLabel(d.Likes), func(r bili.VideoRelation) bool { return r.Liked }).OnClick(func() {
			a.changeRelation(b, func(ctx context.Context, r bili.VideoRelation) (bili.VideoRelation, error) {
				r.Liked = !r.Liked
				return r, client.LikeVideo(ctx, bvid, r.Liked)
			}, likeAction)
		})
		coin := func(n int, like bool) {
			a.changeRelation(b, func(ctx context.Context, r bili.VideoRelation) (bili.VideoRelation, error) {
				r.Coins += n
				r.Liked = r.Liked || like
				return r, client.CoinVideo(ctx, bvid, n, like)
			}, coinAction)
		}
		w.MenuButton(button(w.Coins, "投币", countLabel(d.Coins), func(r bili.VideoRelation) bool { return r.Coins > 0 }), func(m *w.Menu) {
			n := b.vod.relation.Get().Coins
			if n >= 2 {
				m.Item("已投 2 枚硬币").Disabled(true)
				return
			}
			m.Item("投 1 枚硬币").OnClick(func() { coin(1, false) })
			if n == 0 {
				m.Item("投 2 枚硬币").OnClick(func() { coin(2, false) })
			}
			m.Item("投币并点赞").OnClick(func() { coin(1, true) })
		})
		button(w.Star, "收藏", countLabel(d.Favorites), func(r bili.VideoRelation) bool { return r.Favorited }).OnClick(func() { a.pickFolders(b, d.AID) })
		complete := func(r bili.VideoRelation) bool { return r.Liked && r.Coins > 0 && r.Favorited }
		button(w.Zap, "三连", "三连", complete).Disabled(func() bool { return b.vod.busy.Get() || complete(b.vod.relation.Get()) }).OnClick(func() {
			a.changeRelation(b, func(ctx context.Context, r bili.VideoRelation) (bili.VideoRelation, error) {
				next, err := client.TripleVideo(ctx, bvid)
				next.Coins = max(next.Coins, r.Coins)
				next.Liked = next.Liked || r.Liked
				next.Favorited = next.Favorited || r.Favorited
				return next, err
			}, tripleAction)
		})
	})
	a.favDialog(b, d.VideoItem, p)
}

func (a *App) pickFolders(b *playback, aid int64) {
	if !a.requireLogin() {
		return
	}
	mid, _ := strconv.ParseInt(a.auth.Peek().Account.UID, 10, 64)
	client := a.bili
	b.vod.folderGen++
	gen := b.vod.folderGen
	b.vod.folders.Set(nil)
	b.vod.favOpen.Set(true)
	fetchPlayback(a, b.ctx, func(ctx context.Context) ([]bili.FavFolderWithState, error) {
		return client.FavFoldersForVideo(ctx, mid, aid)
	}, func(rows []bili.FavFolderWithState, err error) {
		if gen != b.vod.folderGen {
			return
		}
		b.vod.folders.Set(&result[bili.FavFolderWithState]{rows, err})
	})
}

func (a *App) favDialog(b *playback, item bili.VideoItem, p theme.Palette) {
	aid := item.AID
	w.DialogFrame(p, b.vod.favOpen, "选择收藏夹", 360, 16, func(panel ui.Element, p theme.Palette) {
		panel.Style(s.Background(p.DrawerSurface))
		w.DialogTitle("选择收藏夹", "关闭收藏夹", func() { b.vod.favOpen.Set(false) }, nil)
		ui.DynamicOn(b.vod.folders.Get, func(r *result[bili.FavFolderWithState]) {
			if r == nil {
				ui.Text("加载中…")
				return
			}
			if r.err != nil {
				ui.Button("加载失败，重试").OnClick(func() { a.pickFolders(b, aid) })
				return
			}
			if len(r.items) == 0 {
				w.EmptyState(p, w.FolderOpen, "暂无收藏夹").Style(s.MinHeight(136))
				return
			}
			var matched map[int64]bool
			if !slices.ContainsFunc(r.items, func(f bili.FavFolderWithState) bool { return f.Favored }) {
				matched = a.matchingFolders(item, false)
			}
			choices := make([]*ui.Signal[bool], len(r.items))
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(min(288, len(r.items)*40)), s.Gap(10)).Children(func() {
				for i, f := range r.items {
					label := fmt.Sprintf("%s (%d)", f.Title, f.MediaCount)
					auto := matched[f.ID] && !f.Favored
					if auto {
						label += " · 规则匹配"
					}
					choices[i] = ui.NewSignal(f.Favored || auto)
					ui.Checkbox(choices[i], label)
				}
			})
			ui.PrimaryButton("保存").Disabled(b.vod.busy.Get).OnClick(func() {
				var add, del []int64
				anySelected := false
				for i, f := range r.items {
					checked := choices[i].Peek()
					anySelected = anySelected || checked
					if checked != f.Favored {
						if checked {
							add = append(add, f.ID)
						} else {
							del = append(del, f.ID)
						}
					}
				}
				if len(add)+len(del) == 0 {
					b.vod.favOpen.Set(false)
					return
				}
				client := a.bili
				a.changeRelation(b, func(ctx context.Context, r bili.VideoRelation) (bili.VideoRelation, error) {
					r.Favorited = anySelected
					return r, client.EditFavorite(ctx, aid, add, del)
				}, favoriteAction)
			})
		})
	})
}
