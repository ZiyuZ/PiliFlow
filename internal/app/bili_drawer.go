package app

import (
	"fmt"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func face(url, name string, p theme.Palette) {
	if url == "" {
		avatar(name, p)
		return
	}
	ui.Box().Style(s.Size(34), s.Shrink(0), s.Radius(17), s.Overflow(s.Clip)).Children(func() { w.RemoteImage(url, 96) })
}

func (a *App) liveDrawer(b *playback, tab tabs.DrawerTab, p theme.Palette) {
	muted := s.Of(theme.Caption, s.TextColor(p.TextMuted))
	row := s.Of(s.Gap(8), s.Padding(10), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.OverlayHover)))
	if tab == tabs.DrawerTabRelated {
		ui.DynamicOn(b.related.Get, func(r *result[bili.VideoItem]) {
			if r == nil {
				for range 3 {
					w.CompactRowSkeleton(p)
				}
				return
			}
			if r.err != nil {
				ui.Text("推荐加载失败 · " + friendlyError(r.err)).Style(muted)
				return
			}
			if len(r.items) == 0 {
				ui.Text("暂无推荐").Style(muted)
			}
			for _, v := range r.items {
				a.relatedRow(snapshot(v), p)
			}
		})
		return
	}
	ui.DynamicOn(b.detail.Get, func(d *bili.VideoDetail) {
		if d == nil {
			ui.DynamicOn(b.stream.Get, func(st *streamInfo) {
				if st != nil && st.err != nil {
					ui.Text("视频信息加载失败 · " + friendlyError(st.err)).Style(muted)
				} else if tab == tabs.DrawerTabComments {
					w.CommentSkeleton(p)
				} else {
					w.FeedCardSkeleton(p)
				}
			})
			return
		}
		switch tab {
		case tabs.DrawerTabOverview:
			ui.Text(d.Title).Style(theme.SectionTitle, s.TextColor(p.Text))
			ui.Text("播放 " + countLabel(d.Views)).Style(muted)
			a.interactionBar(b, d, p)
			ui.Text(d.Desc).Style(theme.Body, s.LineHeight(1.55))
			ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
				for _, tag := range d.Tags {
					pill("#"+tag, p)
				}
			})
		case tabs.DrawerTabEpisodes:
			if len(d.Pages) == 0 {
				ui.Text("暂无分集").Style(muted)
			}
			if len(d.Pages) == 1 {
				ui.Text("共 1 集").Style(muted)
			}
			for i, page := range d.Pages {
				title := page.Part
				if len(d.Pages) == 1 && d.Title != "" {
					title = d.Title
				}
				ui.Row().Style(row, s.When(func() bool { return a.video(b.id).CID == page.CID }, s.Background(p.Hairline), s.TextColor(p.Accent))).OnClick(func() { a.loadPart(b, i, 0, b.qn) }).Children(func() {
					ui.Text(fmt.Sprintf("P%d", page.Page)).Style(theme.Mono)
					ui.Text(title).Style(theme.Body, s.Grow(1), s.MinWidth(0), s.MaxLines(2))
					ui.Text(stamp(seconds(float64(page.DurationSec)))).Style(muted)
				})
			}
		case tabs.DrawerTabDanmaku:
			a.danmakuComposer(b, p)
			ui.DynamicOn(b.dm.Get, func(r *result[bili.DanmakuItem]) {
				if r == nil {
					w.CompactRowSkeleton(p)
					return
				}
				if r.err != nil {
					ui.Button("弹幕加载失败，点击重试").OnClick(func() { a.retryDanmaku(b) })
					return
				}
				if len(r.items) == 0 {
					ui.Text("暂无弹幕").Style(muted)
					return
				}
				ui.List(r.items, func(item bili.DanmakuItem) int64 { return item.ID }, func(item bili.DanmakuItem, _ ui.ListRow) {
					at := seconds(item.TimeSec)
					ui.Row().Style(row, s.Width(s.Fill)).OnClick(func() { a.seek(at) }).Children(func() {
						ui.Text(stamp(at)).Style(theme.Mono, s.TextColor(p.Accent))
						ui.Text(item.Text).Style(theme.Body, s.Width(s.Fill), s.MaxLines(1))
					})
				}).RowHeight(42).Style(s.Size(s.Fill))
			})
		case tabs.DrawerTabComments:
			a.commentComposer(b, p)
			ui.DynamicOn(b.comments.Get, func(list *commentList) {
				if list == nil {
					w.CommentSkeleton(p)
					return
				}
				ui.Row().Children(func() {
					ui.Text(fmt.Sprintf("评论 %d", list.total)).Style(theme.SectionTitle)
					ui.Spacer()
					w.SegmentedControl(p, []string{"最热", "最新"}, func() int { return list.order }, func(i int) {
						if i != list.order {
							a.loadComments(b, commentList{order: i})
						}
					}, 116)
				})
				for _, c := range list.items {
					commentRow(c, p, func() {
						if a.requireLogin() {
							b.replying.Set(&c)
						}
					})
				}
				switch {
				case list.loading:
					w.CommentSkeleton(p)
				case list.err != nil || list.next != 0:
					icon, label := w.ChevronDown, "加载更多"
					if list.err != nil {
						icon, label = w.RefreshCw, "评论加载失败，重试"
					}
					actionButton(ui.ButtonBase(), icon, label).Style(row, s.TextColor(p.Accent)).OnClick(func() { a.loadComments(b, *list) })
				case len(list.items) == 0:
					ui.Text("暂无评论").Style(muted)
				}
			})
		}
	})
}
func commentRow(c bili.Comment, p theme.Palette, reply func()) {
	ui.Row().Style(s.Align(s.Start), s.Gap(8), s.Padding(8), s.Background(p.Hairline), s.Radius(theme.RadiusMD)).Children(func() {
		face(c.AuthorFace, c.Author, p)
		ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
			ui.Text(c.Author).Style(theme.Body, s.FontWeight(600))
			ui.Text(time.Unix(c.TimeUnix, 0).Format("2006-01-02 15:04")+" · 赞 "+countLabel(c.Likes)).Style(theme.Micro, s.TextColor(p.TextMuted))
			ui.Text(c.Content).Style(theme.Body, s.LineHeight(1.5))
			if reply != nil {
				ui.ButtonBase().Label("回复").OnClick(reply).Style(s.AlignSelf(s.Start), s.Cursor(s.CursorPointer), s.TextColor(p.TextMuted), s.Hover(s.TextColor(p.Accent))).Children(func() { ui.Text("回复").Style(theme.Caption) })
			}
			for _, reply := range c.Replies {
				commentRow(reply, p, nil)
			}
		})
	})
}
