package app

import (
	"context"
	"fmt"
	"slices"
	"strings"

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

	videos  *feed
	scroll  *ui.ScrollState
	order   *ui.Signal[string]
	query   *ui.Signal[string]
	keyword string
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
	a.loadSubmissions(a.session, u.videos, u.mid, u.order.Peek(), u.keyword, more, nil)
}

// Space and drawer share cached pages and keep separate scroll positions.
func (a *App) loadSubmissions(parent context.Context, videos *feed, mid int64, order, keyword string, more bool, current *bili.VideoDetail) {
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
		client.submissions.forget(submissionKey{mid, order, keyword, 1})
	}
	a.requestWithContext(parent, videos, data, func(ctx context.Context, d *feedData) error {
		key := submissionKey{mid, order, keyword, d.page + 1}
		page, err := client.submissions.get(ctx, key, func(ctx context.Context) (bili.UserVideosPage, error) {
			return client.FetchUserVideos(ctx, mid, order, keyword, key.page)
		})
		if err != nil {
			return err
		}
		rows := slices.DeleteFunc(slices.Clone(page.Items), func(v bili.VideoItem) bool {
			return v.BVID == ""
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
		u = &userSpaceState{id: id, mid: t.User.MID, card: ui.NewSignal((*bili.UserCard)(nil)), cardError: ui.NewSignal(""), videos: newFeed(), scroll: ui.NewScrollState(), query: ui.NewSignal(""), order: ui.NewSignal(order)}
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
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
				w.SegmentedControl(p, []string{"最新发布", "最多播放", "最多收藏"}, func() int { return slices.Index(orders, u.order.Get()) }, func(i int) {
					if u.order.Peek() == orders[i] {
						return
					}
					u.order.Set(orders[i])
					a.tabs.UpdateUser(id, func(t *tabs.UserSnapshot) { t.Sort = orders[i] })
					u.scroll.ScrollTo(0, 0)
					a.loadUserVideos(u, false)
				}, 294)
				a.userCollections(p, u.mid)
				ui.Spacer()
				submit := func() {
					u.keyword = strings.TrimSpace(u.query.Peek())
					u.scroll.ScrollTo(0, 0)
					a.loadUserVideos(u, false)
				}
				ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
					ui.TextInput(u.query).Placeholder("搜索该 UP 主的投稿").OnSubmit(submit).Label("搜索投稿").Style(s.Width(175))
					ui.Show(func() bool { return u.query.Get() != "" || u.videos.state.Get() != nil && u.keyword != "" }, func() {
						w.IconButton(w.X, "清除投稿搜索", func() {
							u.query.Set("")
							if u.keyword != "" {
								submit()
							}
						})
					})
					w.IconButton(w.Search, "搜索投稿", submit)
				})
				a.topButton(p, u.scroll)
			})
		})
		ui.DynamicOn(func() string {
			if d := u.videos.state.Get(); d != nil && len(d.items) == 0 {
				if !d.loading && d.errText == "" && u.keyword != "" {
					return "empty"
				}
				return d.errText
			}
			return ""
		}, func(_ string) {
			d := u.videos.state.Peek()
			if d != nil && !d.loading && d.errText == "" && len(d.items) == 0 && u.keyword != "" {
				w.StateCard(p, w.Search, "没有找到相关投稿", "试试其他关键词", "查看全部投稿", func() { u.query.Set(""); u.keyword = ""; a.loadUserVideos(u, false) })
				return
			}
			if d != nil && d.errText != "" && len(d.items) == 0 {
				w.StateCard(p, w.User, "投稿加载失败", d.errText, "重试", func() { a.loadUserVideos(u, false) })
				return
			}
			a.feedGrid(p, "", "", u.videos.state.Get, func() float32 { return size.Get().Width - 2*theme.PagePadX }, func() { a.loadUserVideos(u, false) }, a.feedLayout(p, u.scroll, u.videos, more))
		})
	})
}

func (a *App) userCollections(p theme.Palette, mid int64) {
	open := ui.NewSignal(false)
	w.ActionButton(ui.Button(""), w.ListVideo, "合集与系列").OnClick(func() { open.Set(true) })
	w.DialogFrame(p, open, "合集与系列", 680, 16, func(panel ui.Element, p theme.Palette) {
		panel.Style(s.Height(s.Percent(80)), s.MaxHeight(760))
		f := newFeed()
		client := a.bili
		load := func() {
			next := feedData{}
			if old := f.state.Peek(); old != nil && old.page > 0 {
				if !canAppend(old) {
					return
				}
				next = *old
				next.loadingMore = true
			}
			a.request(f, next, func(ctx context.Context, d *feedData) error {
				list, more, err := client.UserCollections(ctx, mid, d.page+1)
				if err != nil {
					return err
				}
				n := len(d.collections)
				type key struct {
					id     int64
					series bool
				}
				d.collections = mergePage(d.collections, list, func(v bili.UserCollection) (key, bool) { return key{v.ID, v.Series}, v.ID > 0 })
				d.more = more && len(d.collections) > n
				d.page++
				return nil
			}, nil)
		}
		ui.OnCleanup(f.reset)
		ui.OnCleanup(ui.Current().After(0, load))
		pick := ui.NewSignal(bili.UserCollection{})
		ui.DynamicOn(pick.Get, func(v bili.UserCollection) {
			closePanel := func() { open.Set(false) }
			if v.ID > 0 {
				w.DialogTitle(v.Title, "关闭合集与系列", closePanel, nil)
				w.ActionButton(ui.Button(""), w.ChevronLeft, "返回目录").OnClick(func() { pick.Set(bili.UserCollection{}) }).Style(s.AlignSelf(s.Start))
				a.collectionVideos(p, func(ctx context.Context, page int) ([]bili.VideoItem, bool, error) {
					return client.CollectionVideos(ctx, mid, v, page)
				})
				return
			}
			w.DialogTitle("合集与系列", "关闭合集与系列", closePanel, nil)
			ui.ScrollView().Style(s.Size(s.Fill)).Children(func() {
				ui.DynamicOn(f.state.Get, func(d *feedData) {
					if d == nil || d.loading {
						w.CompactRowSkeleton(p)
						return
					}
					if len(d.collections) == 0 {
						if d.errText != "" {
							w.StateCard(p, w.ListVideo, "目录加载失败", d.errText, "重试", load)
						} else {
							w.EmptyState(p, w.ListVideo, "暂无合集或系列")
						}
						return
					}
					for _, it := range d.collections {
						kind := "合集"
						if it.Series {
							kind = "系列"
						}
						ui.ButtonBase().Label(it.Title).OnClick(func() { pick.Set(it) }).Style(theme.HoverMotion(), s.Padding(12), s.Width(s.Fill), s.Gap(10), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.SurfaceHover))).Children(func() {
							w.Pill(kind, p)
							ui.Text(it.Title).TooltipTruncated().Style(theme.Body, s.MinWidth(0), s.Grow(1), s.MaxLines(2))
							ui.Text(fmt.Sprintf("%d 个视频", it.Count)).Style(theme.Caption, s.TextColor(p.TextMuted))
							ui.Icon(w.ChevronRight).Style(s.Size(16))
						})
					}
					pageFooter(p, d, load)
				})
			})
		})
	})
}
