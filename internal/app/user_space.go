package app

import (
	"context"
	"fmt"
	"slices"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type userSpaceState struct {
	id        tabs.TabID
	mid       int64
	cancel    context.CancelFunc
	card      *ui.Signal[*bili.UserCard]
	cardError *ui.Signal[string]
	followed  *ui.Signal[bool]
	videos    *feed
	scroll    *ui.ScrollState
	order     *ui.Signal[string]
}

func (a *App) openUser(mid int64, name, face string) {
	if mid <= 0 {
		return
	}
	origin := a.tabs.ActiveID.Peek()
	bg := a.cfg.Peek().Navigation.OpenUserInBackground
	id := a.tabs.OpenUser(tabs.UserSnapshot{MID: mid, Name: name, Face: face, Sort: "pubdate"}, !bg)
	if id != origin {
		a.tabOrigin[id] = origin
	}
	if bg {
		a.toast("已在后台打开 UP 主空间")
		return
	}
	a.activate(id)
}

func (a *App) dropUser(id tabs.TabID) {
	if u := a.users[id]; u != nil {
		if u.cancel != nil {
			u.cancel()
		}
		u.videos.reset()
		delete(a.users, id)
	}
}

func (a *App) loadUserCard(u *userSpaceState) {
	if u.cancel != nil {
		u.cancel()
	}
	ctx, cancel := context.WithCancel(a.session)
	u.cancel = cancel
	u.cardError.Set("")
	version := a.followVersion[u.mid]
	client := a.bili
	fetchPlayback(a, ctx, func(ctx context.Context) (bili.UserCard, error) { return client.FetchUserCard(ctx, u.mid) }, func(card bili.UserCard, err error) {
		if err != nil {
			u.cardError.Set(friendlyError(err))
			return
		}
		u.card.Set(&card)
		if version == a.followVersion[u.mid] && !a.followPending[u.mid] {
			u.followed.Set(card.Followed && a.auth.Peek().IsSignedIn())
		}
		a.tabs.UpdateUser(u.id, func(t *tabs.UserSnapshot) { t.Name, t.Face, t.Sign = card.Name, card.Face, card.Sign })
	})
}

func (a *App) loadUserVideos(u *userSpaceState, more bool) {
	a.loadSubmissions(a.session, u.videos, u.mid, u.order.Peek(), more, nil)
}

// Space and drawer use the same paging and retry rules. Only the drawer
// excludes the playing video and ties its requests to a playback lifetime.
func (a *App) loadSubmissions(parent context.Context, videos *feed, mid int64, order string, more bool, current *bili.VideoDetail) {
	if parent.Err() != nil {
		return
	}
	var data feedData
	if more {
		d := videos.state.Peek()
		if !canAppend(d) {
			return
		}
		data = *d
		data.loadingMore = true
	}
	client := a.bili
	a.requestWithContext(parent, videos, data, func(ctx context.Context, d *feedData) error {
		page, err := client.FetchUserVideos(ctx, mid, order, d.page+1)
		if err != nil {
			return err
		}
		rows := slices.DeleteFunc(page.Items, func(v bili.VideoItem) bool {
			return v.BVID == "" || current != nil && (v.BVID == current.BVID || current.AID > 0 && v.AID == current.AID)
		})
		if current != nil {
			for i := range rows {
				if rows[i].Author == "" {
					rows[i].Author = current.Author
				}
			}
		}
		d.appendPage(rows)
		d.more = page.HasMore
		return nil
	}, nil)
}

func (a *App) userSpace(id tabs.TabID, p theme.Palette) {
	t := ui.Untrack(func() tabs.Tab { t, _ := a.tabs.TabByID(id); return t })
	if t.User == nil || a.bili == nil {
		ui.Text("暂时无法访问空间").Style(theme.Body)
		return
	}
	orders := []string{"pubdate", "click", "stow"}
	u := a.users[id]
	if u == nil {
		order := orders[max(0, slices.Index(orders, t.User.Sort))]
		u = &userSpaceState{id: id, mid: t.User.MID, card: ui.NewSignal((*bili.UserCard)(nil)), cardError: ui.NewSignal(""), followed: ui.NewSignal(false), videos: newFeed(), scroll: ui.NewScrollState(), order: ui.NewSignal(order)}
		a.users[id] = u
	}
	ui.OnCleanup(ui.Current().After(0, func() {
		if u.cancel == nil {
			a.loadUserCard(u)
		}
		if u.videos.state.Peek() == nil {
			a.loadUserVideos(u, false)
		}
	}))
	more := func() { a.loadUserVideos(u, true) }
	watchScrollBottom(u.scroll, u.videos, more)
	page := ui.ScrollView().TrackScroll(u.scroll).Style(s.Size(s.Fill), s.Padding(theme.PagePadY, theme.PagePadX))
	size := page.Size()
	page.Children(func() {
		ui.Column().Style(s.Width(s.Fill), a.centeredContent(), s.Gap(18)).Children(func() {
			ui.Dynamic(func() {
				if message := u.cardError.Get(); message != "" {
					actionCard(p, w.User, "空间信息加载失败", message, "重试", func() { a.loadUserCard(u) })
					return
				}
				c := u.card.Get()
				if c == nil {
					w.CompactRowSkeleton(p)
					return
				}
				ui.Row().Style(s.Width(s.Fill), s.Padding(20), s.Align(s.Center), s.Gap(16), s.Background(p.Surface), s.Radius(theme.RadiusLG), theme.CardShadow).Children(func() {
					ui.Box().Style(s.Size(64), s.Shrink(0), s.Radius(32), s.Overflow(s.Clip), s.Background(p.AccentSoft)).Children(func() {
						if c.Face != "" {
							w.RemoteImage(c.Face, 160)
						} else {
							ui.Icon(w.User).Style(s.Size(32), s.AlignSelf(s.Center))
						}
					})
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
						ui.Text(c.Name).Style(theme.PageTitle, s.TextColor(p.Text))
						if c.Sign != "" {
							ui.Text(c.Sign).Style(theme.Body, s.TextColor(p.TextSecondary), s.MaxLines(2))
						}
						ui.Text(fmt.Sprintf("粉丝 %s  ·  关注 %s  ·  投稿 %s", countLabel(c.Follower), countLabel(c.Following), countLabel(c.ArchiveCount))).Style(theme.Caption, s.TextColor(p.TextMuted))
					})
					a.followButton(u.mid, u.followed)
				})
			})
			w.SegmentedControl(p, []string{"最新发布", "最多播放", "最多收藏"}, func() int { return slices.Index(orders, u.order.Get()) }, func(i int) {
				if u.order.Peek() == orders[i] {
					return
				}
				u.order.Set(orders[i])
				a.tabs.UpdateUser(id, func(t *tabs.UserSnapshot) { t.Sort = orders[i] })
				u.scroll.ScrollTo(0, 0)
				a.loadUserVideos(u, false)
			}, 294)
			ui.DynamicOn(u.videos.state.Get, func(d *feedData) {
				if d != nil && d.errText != "" && len(d.items) == 0 {
					actionCard(p, w.User, "投稿加载失败", d.errText, "重试", func() { a.loadUserVideos(u, false) })
					return
				}
				a.liveGrid(p, "", "", d, func() float32 { return size.Get().Width - 2*theme.PagePadX }, func() { a.loadUserVideos(u, false) })
				pageFooter(p, d, more)
			})
		})
	})
}
