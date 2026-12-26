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
	a.open(tabs.VideoSnapshot{ID: fmt.Sprintf("live-%d", r.RoomID), RoomID: r.RoomID, IsLive: true, Title: r.Title, Author: r.Uname, AuthorMID: r.UID, CoverURL: r.Cover, DrawerTab: tabs.DrawerTabDanmaku}, front)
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
		seen := make(map[int64]bool)
		for _, r := range d.rooms {
			seen[r.RoomID] = true
		}
		d.rooms = slices.Clip(d.rooms)
		for _, r := range rows {
			if r.RoomID > 0 && !seen[r.RoomID] {
				seen[r.RoomID] = true
				d.rooms = append(d.rooms, r)
			}
		}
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
		ui.Row().Style(a.centeredContent(), s.Padding(0, theme.PagePadX), s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text("直播").Style(theme.PageTitle, s.TextColor(p.Text), s.MarginRight(12))
			for _, opt := range bili.LiveAreas {
				ui.Button(opt.Name).OnClick(func() { reload(opt.ID) }).Style(s.Radius(theme.RadiusPill), s.When(func() bool { return area() == opt.ID }, s.Background(p.AccentSoft), s.TextColor(p.AccentText)))
			}
			ui.Spacer()
			w.ActionButton(ui.Button(""), w.RefreshCw, "刷新").OnClick(func() { reload(area()); loadFollowed() })
		})
		ui.ScrollView().TrackScroll(scroll).Style(s.Size(s.Fill), s.Padding(6, theme.PagePadX, 24)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), a.centeredContent(), s.Gap(14)).Children(func() {
				ui.DynamicOn(followed.state.Get, func(d *feedData) {
					if d == nil || len(d.rooms) == 0 || !a.auth.Peek().IsSignedIn() {
						return
					}
					ui.Text("正在直播的关注主播").Style(theme.SectionTitle, s.TextColor(p.Text))
					w.HorizontalStrip(a.liveFollowedStrip).Style(s.Width(s.Fill), s.Gap(10), s.PaddingBottom(8)).Children(func() {
						for _, r := range d.rooms {
							ui.Row().Label(r.Uname).Tooltip(r.Title).OnClick(func() { a.openLiveRoom(r, true) }).Style(s.NoShrink(true), s.Padding(6, 10), s.Gap(8), s.Align(s.Center), s.Radius(theme.RadiusMD), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.SurfaceHover))).Children(func() {
								ui.Box().Style(s.Size(36)).Children(func() {
									liveAvatar(r, p)
									ui.Box().Style(s.Position(s.Absolute), s.Right(0), s.Bottom(0), s.Size(10), s.Radius(5), s.Background(s.Hex("#ff635e")))
								})
								ui.Text(r.Uname).Style(theme.Body, s.TextColor(p.Text))
							})
						}
						if d.more {
							ui.Button("更多关注").Disabled(func() bool { return d.loadingMore }).OnClick(func() { a.loadRooms(followed, 0, true, true) })
						}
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
						title := "暂时没有直播"
						if d.errText != "" {
							title = "直播加载失败"
						}
						w.StateCard(p, w.Radio, title, d.errText, "重试", func() { reload(d.area) })
						return
					}
					ui.Box().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(theme.CardGap), s.Columns(func() s.TrackList {
						return s.Repeat(a.cardColumns(size.Get().Width-2*theme.PagePadX), s.Fr(1))
					})).Children(func() {
						ui.Show(func() bool { d := f.state.Get(); return d == nil || d.loading }, func() {
							for range 12 {
								w.VideoCardSkeleton(p)
							}
						})
						ui.For(func() []bili.LiveRoom {
							d := f.state.Get()
							if d == nil || d.loading {
								return nil
							}
							return d.rooms
						}, func(r bili.LiveRoom) int64 { return r.RoomID }, func(r bili.LiveRoom) { a.roomCard(r, p) })
					})
					ui.DynamicOn(f.state.Get, func(d *feedData) { pageFooter(p, d, more) })
				})
			})
		})
	})
}

func liveAvatar(r bili.LiveRoom, p theme.Palette) {
	w.Avatar(p, r.Face, r.Uname, 34)
}

func (a *App) roomCard(r bili.LiveRoom, p theme.Palette) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
		ui.Column().Label(r.Title).Tooltip(r.Title).OnClick(func() { a.openLiveRoom(r, true) }).Style(s.Width(s.Fill), s.Cursor(s.CursorPointer), s.Gap(8), s.TextColor(p.Text), s.Hover(s.TextColor(p.AccentText))).Children(func() {
			ui.Box().Style(s.Width(s.Fill), s.AspectRatio(16.0/9), s.Background(p.SurfaceHover), s.Overflow(s.Clip), s.Radius(theme.RadiusMD)).Children(func() {
				if r.Cover != "" {
					w.RemoteImage(r.Cover, 640)
				}
				badge := s.Of(s.Position(s.Absolute), theme.Micro, s.TextColor(s.Hex("#ffffff")), s.Padding(3, 7), s.Radius(theme.RadiusPill))
				ui.Text("LIVE").Style(badge, s.Left(8), s.Top(8), s.FontWeight(700), s.Background(s.Hex("#e94b50")))
				ui.Text(strings.TrimSpace(r.AreaName+"  "+countLabel(r.Online)+" 人气")).Style(badge, s.Right(8), s.Bottom(8), s.Background(s.RGBA(0, 0, 0, .65)))
			})
			ui.Text(r.Title).Style(theme.Body, s.FontWeight(600), s.MaxLines(1))
		})
		author := ui.Text(r.Uname).Style(theme.Caption, s.TextColor(p.TextMuted), s.MaxLines(1))
		if r.UID > 0 {
			author.Label("查看 "+r.Uname+" 的空间").OnClick(func() { a.openUser(r.UID, r.Uname, r.Face) }).Style(s.Cursor(s.CursorPointer), s.Hover(s.TextColor(p.AccentText)))
		}
	})
}
