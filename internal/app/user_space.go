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

	videos *feed
	scroll *ui.ScrollState
	order  *ui.Signal[string]
}

func (a *App) openUser(mid int64, name, face string) {
	if mid <= 0 {
		return
	}
	origin := a.tabs.ActiveID.Peek()
	bg := a.cfg.Peek().Navigation.OpenUserInBackground
	before := len(a.tabs.Tabs.Peek())
	id := a.tabs.OpenUser(tabs.UserSnapshot{MID: mid, Name: name, Face: face, Sort: "pubdate"})
	if id != origin {
		a.tabOrigin[id] = origin
	}
	if bg {
		a.noteBackground(id, before, "")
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
	author := a.social.author(u.mid)
	version := author.version
	client := a.bili
	fetchPlayback(a, ctx, func(ctx context.Context) (bili.UserCard, error) { return client.FetchUserCard(ctx, u.mid) }, func(card bili.UserCard, err error) {
		if err != nil {
			u.cardError.Set(friendlyError(err))
			return
		}
		u.card.Set(&card)
		author.remember(card.Name, card.Face, true)
		author.acceptFollow(version, card.Followed && a.auth.Peek().IsSignedIn())
		a.tabs.UpdateUser(u.id, func(t *tabs.UserSnapshot) { t.Name, t.Face, t.Sign = card.Name, card.Face, card.Sign })
	})
}

func (a *App) loadUserVideos(u *userSpaceState, more bool) {
	a.loadSubmissions(a.session, u.videos, u.mid, u.order.Peek(), more, nil)
}

// Space and drawer use the same paging and retry rules. Only the drawer
// excludes the playing video and keeps its own scroll position.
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
	client := a.videoClient()
	if current == nil && !more && videos.state.Peek() != nil {
		client.submissions.forget(submissionKey{mid, order, 1})
	}
	a.requestWithContext(parent, videos, data, func(ctx context.Context, d *feedData) error {
		key := submissionKey{mid, order, d.page + 1}
		page, err := client.submissions.get(ctx, key, func(ctx context.Context) (bili.UserVideosPage, error) {
			return client.FetchUserVideos(ctx, mid, order, key.page)
		})
		if err != nil {
			return err
		}
		rows := slices.DeleteFunc(slices.Clone(page.Items), func(v bili.VideoItem) bool {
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
		ui.Text("暂时无法访问该 UP 主的空间").Style(theme.Body)
		return
	}
	orders := []string{"pubdate", "click", "stow"}
	u := a.users[id]
	if u == nil {
		order := orders[max(0, slices.Index(orders, t.User.Sort))]
		u = &userSpaceState{id: id, mid: t.User.MID, card: ui.NewSignal((*bili.UserCard)(nil)), cardError: ui.NewSignal(""), videos: newFeed(), scroll: ui.NewScrollState(), order: ui.NewSignal(order)}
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
	page := ui.Column().Style(theme.PaneMotion(), s.Size(s.Fill), s.PaddingTop(theme.PagePadY), s.Gap(18))
	size := page.Size()
	page.Children(func() {
		ui.Column().Style(a.feedContent(), s.Gap(18)).Children(func() {
			ui.Dynamic(func() {
				if message := u.cardError.Get(); message != "" {
					w.StateCard(p, w.User, "空间信息加载失败", message, "重试", func() { a.loadUserCard(u) })
					return
				}
				c := u.card.Get()
				if c == nil {
					w.CompactRowSkeleton(p)
					return
				}
				ui.Row().Style(s.Width(s.Fill), s.Padding(20), s.Align(s.Center), s.Gap(16), s.Background(p.Surface), s.Radius(theme.RadiusLG), theme.CardShadow).Children(func() {
					w.AuthorHeaderCard(p, c.Face, c.Name, c.Sign, fmt.Sprintf("粉丝 %s  ·  关注 %s  ·  投稿 %s", countLabel(c.Follower), countLabel(c.Following), countLabel(c.ArchiveCount)), false, func() { a.followButton(u.mid); a.blockSpace(p, u) })
				})
			})
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				w.SegmentedControl(p, []string{"最新发布", "最多播放", "最多收藏"}, func() int { return slices.Index(orders, u.order.Get()) }, func(i int) {
					if u.order.Peek() == orders[i] {
						return
					}
					u.order.Set(orders[i])
					a.tabs.UpdateUser(id, func(t *tabs.UserSnapshot) { t.Sort = orders[i] })
					u.scroll.ScrollTo(0, 0)
					a.loadUserVideos(u, false)
				}, 294)
				ui.Spacer()
				a.topButton(p, u.scroll)
			})
		})
		ui.DynamicOn(func() string {
			if d := u.videos.state.Get(); d != nil && len(d.items) == 0 {
				return d.errText
			}
			return ""
		}, func(_ string) {
			d := u.videos.state.Peek()
			if d != nil && d.errText != "" && len(d.items) == 0 {
				w.StateCard(p, w.User, "投稿加载失败", d.errText, "重试", func() { a.loadUserVideos(u, false) })
				return
			}
			a.feedGrid(p, "", "", u.videos.state.Get, func() float32 { return size.Get().Width - 2*theme.PagePadX }, func() { a.loadUserVideos(u, false) }, a.feedLayout(p, u.scroll, u.videos, more))
		})
	})
}
