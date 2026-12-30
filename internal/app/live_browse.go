package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) openLiveTarget(input string) bool {
	id, ok := bili.ParseLiveTarget(strings.Trim(strings.TrimSpace(input), "\""))
	if ok {
		a.openLiveRoom(bili.LiveRoom{RoomID: id, Title: fmt.Sprintf("直播间 %d", id)}, true)
	}
	return ok
}

func (a *App) openLiveRoom(r bili.LiveRoom, front bool) {
	if r.RoomID <= 0 {
		return
	}
	a.open(liveVideo(r), front)
}

func liveVideo(r bili.LiveRoom) media.Video {
	return media.Video{Identity: media.Live(r.RoomID), Metadata: media.Metadata{Title: r.Title, Author: r.Uname, AuthorMID: r.UID, CoverURL: r.Cover}}
}

func (a *App) roomMenu(r bili.LiveRoom) func(*w.Menu) {
	return (&cardAction{app: a, video: liveVideo(r)}).menu("")
}

func (a *App) loadRooms(f *feed, area int, more, followed bool) {
	client := a.bili
	d := feedData{area: area}
	if more {
		if !canAppend(f.state.Peek()) {
			return
		}
		d = *f.state.Peek()
		d.loadingMore = true
	}
	a.request(f, d, func(ctx context.Context, d *feedData) error {
		var rows []bili.LiveRoom
		var err error
		if followed {
			rows, d.more, err = client.FetchLiveFollowed(ctx, d.page+1)
		} else {
			rows, d.more, err = client.FetchLivePopular(ctx, d.area, d.page+1)
		}
		if err != nil {
			return err
		}
		d.rooms = mergePage(d.rooms, rows, func(r bili.LiveRoom) (int64, bool) { return r.RoomID, r.RoomID > 0 })
		d.page++
		return nil
	}, nil)
}

func (a *App) liveBrowse(p theme.Palette, scroll *ui.ScrollState) {
	f := a.liveFeed
	if f == nil {
		ui.Text("直播服务暂不可用")
		return
	}
	followed := a.followedLive
	area := func() int {
		if d := f.state.Get(); d != nil {
			return d.area
		}
		return 0
	}
	loadFollowed := func() {
		if a.auth.Peek().IsSignedIn() {
			a.loadRooms(followed, 0, false, true)
		} else {
			followed.reset()
		}
	}
	reload := func(id int) { scroll.ScrollTo(0, 0); a.loadRooms(f, id, false, false) }
	more := func() { a.loadRooms(f, 0, true, false) }
	watchScrollBottom(scroll, f, more)
	ui.Watch(a.auth.Get, func(_, _ AuthSnapshot) {
		loadFollowed()
		if f.state.Peek() == nil {
			reload(0)
		}
	})
	ui.OnCleanup(ui.Current().After(0, func() {
		if f.state.Peek() == nil {
			reload(0)
		}
		if followed.state.Peek() == nil {
			loadFollowed()
		}
	}))

	page := ui.Column().Style(s.Size(s.Fill), s.PaddingTop(theme.PagePadY), s.Gap(18))
	size := page.Size()
	page.Children(func() {
		ui.Row().Style(a.feedContent(), s.Gap(14), s.Align(s.Center)).Children(func() {
			ui.Text("直播").Style(theme.PageTitle, s.NoShrink(true), s.TextColor(p.Text), s.AlignSelf(s.Baseline))
			w.FilterStrip(p, a.filterScroll(tabs.SectionLive), "分区", func(add w.FilterButton) {
				for _, opt := range bili.LiveAreas {
					add(opt.Name, func() bool { return area() == opt.ID }, func() { reload(opt.ID) })
				}
			}).Style(s.Width(0), s.Grow(1), s.AlignSelf(s.Baseline))
			a.topButton(p, scroll)
			w.ActionButton(ui.Button(""), w.RefreshCw, "刷新").OnClick(func() { reload(area()); loadFollowed() })
		})
		a.feedViewport(tabs.SectionLive, scroll, f).Children(func() {
			ui.DynamicOn(followed.state.Get, func(d *feedData) {
				if d == nil || len(d.rooms) == 0 || !a.auth.Peek().IsSignedIn() {
					return
				}
				ui.Column().Style(a.feedContent()).Children(func() {
					ui.Text("我关注的直播").Style(theme.SectionTitle, s.TextColor(p.Text))
					w.HorizontalStrip(a.liveFollowedStrip).Style(s.Width(s.Fill), s.Gap(10), s.PaddingBottom(8)).Children(func() {
						for _, r := range d.rooms {
							w.ContextMenu(ui.Row(), a.roomMenu(r)).Label(r.Uname).Tooltip(r.Title).OnClick(func() { a.openLiveRoom(r, true) }).Style(theme.HoverMotion(), s.NoShrink(true), s.Padding(6, 10), s.Gap(8), s.Align(s.Center), s.Radius(theme.RadiusMD), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.SurfaceHover))).Children(func() {
								ui.Box().Style(s.Size(36)).Children(func() {
									liveAvatar(r, p)
									ui.Box().Style(s.Position(s.Absolute), s.Right(0), s.Bottom(0), s.Size(10), s.Radius(5), s.Background(s.Hex("#ff635e")))
								})
								ui.Text(r.Uname).Style(theme.Body, s.TextColor(p.Text))
							})
						}
						if d.more {
							ui.Button("加载更多").Disabled(func() bool { return d.loadingMore }).OnClick(func() { a.loadRooms(followed, 0, true, true) })
						}
					})
				})
			})
			ui.DynamicOn(func() *feedData {
				d := f.state.Get()
				if d != nil && !d.loading && len(d.rooms) == 0 {
					return d
				}
				return nil
			}, func(d *feedData) {
				if d != nil && !d.loading && len(d.rooms) == 0 {
					title := "暂无直播"
					if d.errText != "" {
						title = "直播加载失败"
					}
					w.StateCard(p, w.Radio, title, d.errText, "重试", func() { reload(d.area) })
					return
				}
				cols := func() int { return a.cardColumns(size.Get().Width - 2*theme.PagePadX) }
				ui.Show(func() bool { d := f.state.Get(); return d == nil || d.loading }, func() { skeletonGrid(a.feedContent(), cols, 12, func() { w.VideoCardSkeleton(p) }) })
				w.VirtualGrid(a.feedLayout(p, scroll, f, more), cols, func() []bili.LiveRoom {
					d := f.state.Get()
					if d == nil || d.loading {
						return nil
					}
					return d.rooms
				}, func(r bili.LiveRoom) int64 { return r.RoomID }, func(r bili.LiveRoom) { a.roomCard(r, p) })
			})
		})
	})
}

func liveAvatar(r bili.LiveRoom, p theme.Palette) {
	w.Avatar(p, r.Face, r.Uname, 34)
}

func (a *App) roomCard(r bili.LiveRoom, p theme.Palette) {
	w.ContextMenu(ui.Column(), a.roomMenu(r)).Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
		a.roomLink(r, p, false)
		author := ui.Text(r.Uname).TooltipTruncated().Style(theme.Caption, s.TextColor(p.TextMuted), s.MaxLines(1))
		if r.UID > 0 {
			author.Label("查看 "+r.Uname+" 的空间").OnClick(func() { a.openUser(r.UID, r.Uname, r.Face) }).Style(theme.HoverMotion(), s.Cursor(s.CursorPointer), s.Hover(s.TextColor(p.AccentText)))
		}
	})
}

func (a *App) roomLink(r bili.LiveRoom, p theme.Palette, flush bool) ui.Element {
	radius, titleStyle := float32(theme.RadiusMD), s.Of(theme.Body, s.FontWeight(600), s.MaxLines(1))
	if flush {
		radius, titleStyle = 0, s.Of(theme.CardTitle, s.Padding(0, 16, 11), s.MaxLines(2))
	}
	return ui.Column().Group().Role(ui.RoleButton).Focusable().Label(r.Title).OnClick(func() {
		a.openLiveRoom(r, true)
	}).Style(theme.CardMotion(), s.Width(s.Fill), s.Cursor(s.CursorPointer), s.Gap(8), s.TextColor(p.Text), s.Hover(s.TextColor(p.AccentText))).Children(func() {
		var preview func(*ui.Signal[float32])
		if r.LiveStatus == 1 || r.Badge == "" {
			preview = a.coverPreview(media.Video{Identity: media.Live(r.RoomID)}, false, nil)
		}
		w.LiveCover(r.Cover, radius, preview, func() {
			badge := s.Of(s.Position(s.Absolute), theme.Micro, s.TextColor(s.Hex("#ffffff")), s.Padding(3, 7), s.Radius(theme.RadiusPill))
			label, bg := r.Badge, s.Hex("#e94b50")
			if label == "" {
				label = "LIVE"
			} else if r.LiveStatus != 1 {
				bg = s.RGBA(0, 0, 0, .65)
			}
			ui.Text(label).Style(badge, s.Left(8), s.Top(8), s.FontWeight(700), s.Background(bg))
			watched := r.WatchedText
			if watched == "" && r.Online > 0 {
				watched = countLabel(r.Online) + " 人气"
			}
			if detail := strings.TrimSpace(r.AreaName + "  " + watched); detail != "" {
				ui.Text(detail).Style(badge, s.Right(8), s.Bottom(8), s.MaxWidth(s.Percent(94)), s.SingleLine(true), s.Background(s.RGBA(0, 0, 0, .65)))
			}
		})
		ui.Text(r.Title).TooltipTruncated().Style(titleStyle)
	})
}
