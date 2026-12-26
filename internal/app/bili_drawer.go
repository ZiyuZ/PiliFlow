package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/danmaku"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo"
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
	row := s.Of(s.Gap(8), s.Padding(7, 10), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.OverlayHover)))
	if tab == tabs.DrawerTabRelated {
		ui.DynamicOn(b.vod.related.Get, func(r *result[bili.VideoItem]) {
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
			a.drawerVideos(func() []bili.VideoItem { return r.items }, "推荐", b.vod.relatedScroll, p)
		})
		return
	}
	ui.DynamicOn(b.vod.detail.Get, func(d *bili.VideoDetail) {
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
		case tabs.DrawerTabAuthor:
			a.authorDrawer(b, d, p)
		case tabs.DrawerTabOverview:
			ui.Column().Style(s.Gap(5)).Children(func() {
				ui.Text(d.Title).Style(theme.SectionTitle, s.TextColor(p.Text))
				meta := "播放 " + countLabel(d.Views)
				if d.Danmaku > 0 {
					meta += " · 弹幕 " + countLabel(d.Danmaku)
				}
				if d.PubDate > 0 {
					meta += " · " + time.Unix(d.PubDate, 0).Format("2006-01-02")
				}
				ui.Text(meta).Style(muted, theme.Tabular, s.MaxLines(1))
			})
			a.interactionBar(b, d, p)
			if desc := strings.TrimSpace(d.Desc); desc != "" && desc != "-" {
				ui.Box().Style(s.Height(1), s.Background(p.Hairline))
				ui.Text(desc).Style(theme.Body, s.LineHeight(1.55), s.TextColor(p.TextSecondary))
			}
			ui.Dynamic(func() {
				tags := b.vod.tags.Get()
				if len(tags) > 0 {
					ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
						for _, tag := range tags {
							pill("#"+tag, p)
						}
					})
				}
			})
		case tabs.DrawerTabEpisodes:
			a.chaptersBlock(b, p)
			season := d.Season != nil && len(d.Season.Sections) > 0
			if season && len(d.Pages) <= 1 {
				a.seasonBlock(d, p)
				return
			}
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
				ui.Row().Style(row, s.When(func() bool { return a.video(b.id).CID == page.CID }, s.Background(p.AccentSoft), s.TextColor(p.AccentText))).OnClick(func() {
					a.playIntent[b.id] = resumeOnReturn
					a.loadPart(b, i, 0, b.qn)
				}).Children(func() {
					ui.Text(fmt.Sprintf("P%d", page.Page)).Style(theme.Mono)
					ui.Text(title).Style(theme.Body, s.Grow(1), s.MinWidth(0), s.MaxLines(2))
					ui.Text(stamp(seconds(float64(page.DurationSec)))).Style(muted)
				})
			}
			if season {
				a.seasonBlock(d, p)
			}
		case tabs.DrawerTabDanmaku:
			a.airdropChips(b, p)
			a.danmakuComposer(b, p)
			ui.DynamicOn(func() *bulletCache { return a.processedBullets(b) }, func(r *bulletCache) {
				if r == nil {
					w.CompactRowSkeleton(p)
					return
				}
				if r.raw.err != nil {
					ui.Button("弹幕加载失败，点击重试").OnClick(func() { a.retryDanmaku(b) })
					return
				}
				if len(r.items) == 0 {
					ui.Text("暂无弹幕").Style(muted)
					return
				}
				header := s.Of(theme.Micro, s.TextColor(p.TextMuted))
				ui.Row().Style(s.Width(s.Fill), s.Padding(4, 8), s.Gap(10), s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.Hairline)).Children(func() {
					ui.Text("时间").Style(header, s.Width(46))
					ui.Text("弹幕内容").Style(header)
					ui.Spacer()
					ui.Text(fmt.Sprintf("共 %d 条", len(r.items))).Style(header, theme.Tabular)
				})
				ui.List(r.items, func(item danmaku.Bullet) int64 { return item.ID }, func(item danmaku.Bullet, _ ui.ListRow) {
					at := seconds(item.TimeSec)
					ui.Row().Style(row, s.Width(s.Fill), s.Height(28), s.Padding(0, 8), s.Gap(10), s.Align(s.Center)).PopoverMenu(func(m *ui.Menu) {
						styleMenu(m)
						m.Item("跳转到此时间").OnClick(func() { a.seek(at) })
						m.Item("复制弹幕文本").OnClick(func() { mygo.Clipboard.WriteText(item.RawText) })
						m.Item("屏蔽该发送者").Disabled(item.MidHash == "").OnClick(func() { a.blockSender(item.MidHash) })
						m.Item("屏蔽关键词（此文本）").OnClick(func() { a.addDanmakuRule(item.RawText, false) })
					}).OnClick(func() { a.seek(at) }).Children(func() {
						ui.Text(stamp(at)).Style(theme.Mono, theme.Micro, theme.Tabular, s.Width(46), s.Shrink(0), s.TextColor(p.TextMuted), s.MaxLines(1))
						ui.Text(item.DisplayText).Style(s.FontSize(13), s.TextColor(p.Text), s.Width(s.Fill), s.MaxLines(1))
					})
				}).RowHeight(28).Style(s.Size(s.Fill))
			})
		case tabs.DrawerTabComments:
			a.commentComposer(b.vod.commentState, p)
			ui.DynamicOn(b.vod.comments.Get, func(list *commentList) {
				if list == nil {
					w.CommentSkeleton(p)
					return
				}
				ui.Row().Children(func() {
					ui.Text(fmt.Sprintf("评论 %d", list.total)).Style(theme.SectionTitle)
					ui.Spacer()
					w.SegmentedControl(p, []string{"最热", "最新"}, func() int { return list.order }, func(i int) {
						if i != list.order {
							a.loadComments(b.vod.commentState, commentList{order: i})
						}
					}, 116)
				})
			})
			a.commentRows(b.vod.commentState, p)
		}
	})
}

func (a *App) authorDrawer(b *playback, detail *bili.VideoDetail, p theme.Palette) {
	muted := s.Of(theme.Caption, s.TextColor(p.TextMuted))
	if detail.AuthorMID <= 0 {
		ui.Text("暂无 UP 主信息").Style(muted)
		return
	}
	videos := b.vod.authorVideos
	load := func() {
		d := videos.state.Peek()
		if d != nil && (d.loading || d.loadingMore || !d.more && d.errText == "") {
			return
		}
		a.loadSubmissions(b.ctx, videos, detail.AuthorMID, "pubdate", d != nil && d.page > 0, detail)
	}
	ui.OnCleanup(ui.Current().After(0, func() {
		if videos.state.Peek() == nil {
			load()
		}
	}))
	ui.Text(detail.Author+" · 最新投稿").Style(theme.SectionTitle, s.MaxLines(1), s.Shrink(0))
	ui.Show(func() bool { return videos.state.Get().hasItems() }, func() {
		a.drawerVideos(func() []bili.VideoItem { return videos.state.Get().items }, "投稿", b.vod.authorScroll, p)
	})
	ui.DynamicOn(videos.state.Get, func(d *feedData) {
		if d == nil || d.loading {
			for range 3 {
				w.CompactRowSkeleton(p)
			}
			return
		}
		if d.errText != "" {
			ui.Text("投稿加载失败 · " + d.errText).Style(muted)
			ui.Button("重试").OnClick(load)
			return
		}
		if len(d.items) == 0 && !d.more {
			ui.Text("暂无其他投稿").Style(muted)
		}
		pageFooter(p, d, load)
	})
}

func (a *App) chaptersBlock(b *playback, p theme.Palette) {
	ui.Dynamic(func() {
		chapters := b.vod.chapters.Get()
		if len(chapters) == 0 {
			return
		}
		ui.Text("视频看点 / 章节").Style(theme.SectionTitle)
		for _, ch := range chapters {
			at := seconds(ch.From)
			ui.Row().Style(s.Gap(8), s.Padding(7, 10), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.OverlayHover))).OnClick(func() { a.seek(at) }).Children(func() {
				ui.Text(stamp(at)).Style(theme.Mono, s.TextColor(p.Accent))
				ui.Text(ch.Content).Style(theme.Body, s.Width(s.Fill), s.MaxLines(2))
			})
		}
	})
}
func episodeSnapshot(ep bili.UGCSeasonEpisode) tabs.VideoSnapshot {
	return tabs.VideoSnapshot{ID: ep.BVID, BVID: ep.BVID, AID: ep.AID, CID: ep.CID, Title: ep.Title, CoverURL: ep.CoverURL, DurationSec: float64(ep.DurationSec)}
}
func (a *App) seasonBlock(d *bili.VideoDetail, p theme.Palette) {
	season := d.Season
	initial := 0
	var videos []tabs.VideoSnapshot
	for i, sec := range season.Sections {
		for _, ep := range sec.Episodes {
			if ep.BVID == d.BVID {
				initial = i
			}
			videos = append(videos, episodeSnapshot(ep))
		}
	}
	active := ui.NewSignal(initial)
	ui.Column().Style(s.Padding(12), s.Gap(8), s.Background(p.Bg), s.BorderWidth(1), s.BorderColor(p.Hairline), s.Radius(theme.RadiusMD)).Children(func() {
		ui.Text("合集 · "+season.Title).Style(theme.SectionTitle, s.MaxLines(2))
		ui.Row().Children(func() {
			ui.Text(fmt.Sprintf("共 %d 集", len(videos))).Style(theme.Caption, s.TextColor(p.TextMuted))
			ui.Spacer()
			ui.PrimaryButton("全部加入队列").OnClick(func() { a.setQueue(season.Title, videos); a.toast("已将合集加入播放队列") })
		})
	})
	if len(season.Sections) > 1 {
		ui.Row().Style(s.Overflow(s.ScrollX), s.Gap(6)).Children(func() {
			for i, sec := range season.Sections {
				ui.Button(sec.Title).Style(s.Shrink(0), s.When(func() bool { return active.Get() == i }, s.TextColor(p.Accent))).OnClick(func() { active.Set(i) })
			}
		})
	}
	ui.DynamicOn(active.Get, func(index int) {
		for _, ep := range season.Sections[index].Episodes {
			v := episodeSnapshot(ep)
			over := ui.NewSignal(false)
			ui.Row().OnHover(over.Set).Style(s.Padding(7, 10), s.Radius(theme.RadiusSM), s.Gap(8), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.OverlayHover)), s.When(func() bool { return ep.BVID == d.BVID }, s.Background(p.AccentSoft), s.TextColor(p.AccentText))).OnClick(func() { a.openRelated(v) }).Children(func() {
				ui.Text(ep.Title).Style(theme.Body, s.Width(s.Fill), s.MaxLines(2))
				ui.Show(over.Get, func() {
					ui.DynamicOn(func() bool { return a.cfg.Get().Navigation.OpenRelatedInBackground }, func(bg bool) {
						label := "后台新开"
						if bg {
							label = "立即观看"
						}
						ui.ButtonBase().Label(label).OnClick(func() { a.open(v, bg) }).Style(s.Padding(4, 8), s.Radius(theme.RadiusPill), s.Background(p.AccentSoft), s.TextColor(p.AccentText)).Children(func() { ui.Text(label).Style(theme.Micro) })
					})
				})
				ui.Text(stamp(seconds(float64(ep.DurationSec)))).Style(theme.Micro, s.TextColor(p.TextMuted))
			})
		}
	})
}
