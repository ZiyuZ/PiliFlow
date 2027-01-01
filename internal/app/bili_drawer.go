package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/danmaku"
	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) liveDrawer(b *playback, tab tabs.DrawerTab, p theme.Palette) {
	muted := s.Of(theme.Caption, s.TextColor(p.TextMuted))
	row := s.Of(theme.HoverMotion(), s.Gap(8), s.Padding(7, 10), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.OverlayHover)))
	if tab == tabs.DrawerTabRelated {
		ui.DynamicOn(b.vod.related.Get, func(r *result[bili.VideoItem]) {
			if r == nil {
				for range 3 {
					w.CompactRowSkeleton(p)
				}
				return
			}
			if r.err != nil {
				w.StateCard(p, w.Play, "推荐加载失败", friendlyError(r.err), "重试", func() {
					if b.ctx.Err() == nil && b.vod.related.Peek() == r {
						a.loadRelated(b, a.video(b.id).OnlineID())
					}
				})
				return
			}
			if len(r.items) == 0 {
				w.EmptyState(p, w.Compass, "暂无推荐")
				return
			}
			a.drawerVideos(func() []bili.VideoItem { return r.items }, "推荐", b.vod.relatedScroll, nil, p)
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
			if b.vod.season != nil {
				a.seasonOverview(b, p)
				return
			}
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
				w.CopyableText(desc, func() ui.Element {
					return linkedText(desc, p, a.openContentLink)
				}).Style(theme.Body, s.Width(s.Fill), s.LineHeight(1.55), s.TextColor(p.TextSecondary))
				timeLinks(desc, a.tabDuration(b), func(at time.Duration) { a.seekTab(b.id, at) }, p)
			}
			ui.Dynamic(func() {
				tags := b.vod.tags.Get()
				if len(tags) > 0 {
					ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
						for _, tag := range tags {
							w.Pill("#"+tag, p)
						}
					})
				}
			})
		case tabs.DrawerTabEpisodes:
			a.chaptersBlock(b, p)
			if b.vod.season != nil {
				a.seasonEpisodes(b, p)
				return
			}
			season := d.Season != nil && len(d.Season.Sections) > 0
			if season && len(d.Pages) <= 1 {
				a.seasonBlock(d, p)
				return
			}
			if len(d.Pages) == 0 {
				ui.Show(func() bool { return len(b.vod.chapters.Get()) == 0 }, func() {
					w.EmptyState(p, w.ListVideo, "暂无其他选集")
				})
			}
			if len(d.Pages) == 1 {
				ui.Text("共 1 集").Style(muted)
			}
			if len(d.Pages) > 1 {
				a.lastPartButton(p, func(yield func(int64) bool) {
					for _, v := range d.Pages {
						if !yield(v.CID) {
							return
						}
					}
				}, func(cid int64, pos float64) {
					for i, v := range d.Pages {
						if v.CID == cid {
							a.playPartAt(b.id, i, pos)
							break
						}
					}
				})
			}
			for i, page := range d.Pages {
				part := media.Video{Identity: media.Submission(d.BVID, d.AID, page.CID), Metadata: media.Metadata{DurationSec: float64(page.DurationSec)}}
				title := page.Part
				if len(d.Pages) == 1 && d.Title != "" {
					title = d.Title
				}
				ui.ButtonBase().Label(fmt.Sprintf("播放 P%d %s", page.Page, title)).Selected(func() bool { return a.video(b.id).CID == page.CID }).Style(s.Direction(s.Horizontal), s.Align(s.Center), row, s.When(func() bool { return a.video(b.id).CID == page.CID }, s.Background(p.AccentSoft), s.TextColor(p.AccentText))).OnClick(func() {
					a.playPartAt(b.id, i, a.partResume(part))
				}).Children(func() {
					ui.Text(fmt.Sprintf("P%d", page.Page)).Style(theme.Mono)
					ui.Text(title).TooltipTruncated().Style(theme.Body, s.Grow(1), s.MinWidth(0), s.MaxLines(2))
					a.partBadge(p, part)
					ui.Text(stamp(seconds(float64(page.DurationSec)))).Style(muted)
				})
			}
			if season {
				a.seasonBlock(d, p)
			}
		case tabs.DrawerTabDanmaku:
			a.airdropChips(b, p)
			query := ui.NewSignal("")
			a.danmakuComposer(b, p, query)
			ui.Show(b.vod.dmFailed.Get, func() {
				ui.Button("弹幕加载失败，点击重试").OnClick(func() { a.retryDanmaku(b) })
			})
			report := a.danmakuReport(b, p)
			ui.DynamicOn(func() *bulletCache { return a.processedBullets(b) }, func(r *bulletCache) {
				if r == nil {
					ui.Show(func() bool { return !b.vod.dmFailed.Get() }, func() { w.CompactRowSkeleton(p) })
					return
				}
				if len(r.items) == 0 {
					ui.Show(func() bool { return !b.vod.dmFailed.Get() }, func() {
						if len(r.raw.items) > 0 {
							w.EmptyState(p, w.EyeOff, "弹幕已全部过滤")
							return
						}
						w.EmptyState(p, w.Danmaku, "暂无弹幕")
					})
					return
				}
				matches := drawerMatches(a, query, func() []danmaku.Bullet { return r.items }, func(item danmaku.Bullet, q string) bool {
					return strings.Contains(strings.ToLower(item.DisplayText), q)
				})
				ui.Dynamic(func() {
					items := matches()
					if len(items) == 0 {
						w.EmptyState(p, w.Search, "没有匹配的弹幕")
						return
					}
					header := s.Of(theme.Micro, s.TextColor(p.TextMuted))
					ui.Row().Style(s.Width(s.Fill), s.Padding(4, 8), s.Gap(10), s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.Hairline)).Children(func() {
						ui.Text("时间").Style(header, s.Width(60))
						ui.Text("弹幕内容").Style(header)
						ui.Spacer()
						ui.Text(fmt.Sprintf("共 %d 条", len(items))).Style(header, theme.Tabular)
					})
					drawerScroll(ui.List(items, func(item danmaku.Bullet) int64 { return item.ID }, func(item danmaku.Bullet, _ ui.ListRow) {
						at := seconds(item.TimeSec)
						w.ContextMenu(ui.Row().Style(row, s.Width(s.Fill), s.Height(28), s.Padding(0, 8), s.Gap(10), s.Align(s.Center)), func(m *w.Menu) {
							m.Item("跳转到此处").OnClick(func() { a.seek(at) })
							m.CopyText("复制弹幕", item.RawText)
							if item.ID > 0 && !item.Own {
								cid := b.vod.dmCID
								sig := b.vod.likeSignal(item.ID)
								label := "点赞弹幕"
								if sig.Get().on {
									label = "取消点赞"
								}
								m.Item(label).Disabled(sig.Get().busy).OnClick(func() { a.likeDanmaku(b, cid, item.ID) })
								m.Item("举报弹幕…").OnClick(func() { report(cid, item.ID, item.RawText) })
							}
							m.Separator()
							m.Danger("屏蔽该发送者").Disabled(item.MidHash == "").OnClick(func() { a.blockSender(item.MidHash) })
							m.Danger("将整条弹幕设为屏蔽关键词").OnClick(func() { a.addDanmakuRule(item.RawText, false) })
						}).OnClick(func() { a.seek(at) }).Children(func() {
							ui.Text(stamp(at)).Style(theme.Mono, theme.Micro, theme.Tabular, s.Width(60), s.Shrink(0), s.TextColor(p.TextMuted), s.MaxLines(1))
							ui.Text(item.DisplayText).Style(s.FontSize(13), s.TextColor(p.Text), s.Width(s.Fill), s.MaxLines(1))
						})
					}).RowHeight(28).Element, nil, p).Style(s.Size(s.Fill))
				})
			})
		case tabs.DrawerTabComments:
			if d.AID == 0 {
				w.EmptyState(p, w.Comments, "暂无评论")
				return
			}
			if b == a.reading.Peek() {
				ui.OnCleanup(ui.Current().After(0, func() {
					if b == a.reading.Peek() {
						a.openVideoComments(b)
					}
				}))
			}
			a.thread(b.vod.commentState).render(p, nil, nil)
		}
	})
}

func (a *App) authorDrawer(b *playback, detail *bili.VideoDetail, p theme.Palette) {
	muted := s.Of(theme.Caption, s.TextColor(p.TextMuted))
	if detail.AuthorMID <= 0 {
		w.EmptyState(p, w.User, "暂无 UP 主信息")
		return
	}
	videos := b.vod.authorVideos
	load := func() {
		d := videos.state.Peek()
		if d != nil && (d.loading || d.loadingMore || !d.more && d.errText == "") {
			return
		}
		a.loadSubmissions(b.vod.tabCtx, videos, detail.AuthorMID, "pubdate", "", d != nil && d.page > 0, detail)
	}
	ui.OnCleanup(ui.Current().After(0, func() {
		if videos.state.Peek() == nil {
			load()
		}
	}))
	ui.Text(detail.Author+" · 最新投稿").Style(theme.SectionTitle, s.MaxLines(1), s.Shrink(0))
	ui.Show(func() bool { return videos.state.Get().hasItems() }, func() {
		a.drawerVideos(func() []bili.VideoItem { return videos.state.Get().items }, "投稿", b.vod.authorScroll, detail, p)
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
			w.EmptyState(p, w.Monitor, "暂无投稿")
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
		ui.Text("看点与章节").Style(theme.SectionTitle)
		for _, ch := range chapters {
			at := seconds(ch.From)
			ui.Row().Style(theme.HoverMotion(), s.Gap(8), s.Padding(7, 10), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.OverlayHover))).OnClick(func() { a.seek(at) }).Children(func() {
				ui.Text(stamp(at)).Style(theme.Mono, s.TextColor(p.Accent))
				ui.Text(ch.Content).Style(theme.Body, s.Width(s.Fill), s.MaxLines(2))
			})
		}
	})
}
func episodeSnapshot(ep bili.UGCSeasonEpisode) media.Video {
	return media.Video{Identity: media.Submission(ep.BVID, ep.AID, ep.CID), Metadata: media.Metadata{Title: ep.Title, CoverURL: ep.CoverURL, DurationSec: float64(ep.DurationSec)}}
}
func (a *App) seasonBlock(d *bili.VideoDetail, p theme.Palette) {
	season := d.Season
	initial := 0
	var videos []media.Video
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
		ui.Text("合集 · "+season.Title).TooltipTruncated().Style(theme.SectionTitle, s.MaxLines(2))
		ui.Row().Children(func() {
			ui.Text(fmt.Sprintf("共 %d 集", len(videos))).Style(theme.Caption, s.TextColor(p.TextMuted))
			ui.Spacer()
			ui.PrimaryButton("全部加入队列").OnClick(func() { a.setQueue(season.Title, videos); a.toast("已将合集加入播放队列") })
		})
	})
	a.lastPartButton(p, func(yield func(int64) bool) {
		for _, v := range videos {
			if !yield(v.CID) {
				return
			}
		}
	}, func(cid int64, pos float64) {
		for _, v := range videos {
			if v.CID == cid {
				a.openLinkedVideo(v, bili.LinkTarget{Timed: true, Seconds: int(pos)})
				return
			}
		}
	})
	if len(season.Sections) > 1 {
		w.FilterStrip(p, ui.NewScrollState(), "合集分区", func(add w.FilterButton) {
			for i, sec := range season.Sections {
				add(sec.Title, func() bool { return active.Get() == i }, func() { active.Set(i) })
			}
		}).Style(s.Width(s.Fill))
	}
	ui.DynamicOn(active.Get, func(index int) {
		for _, ep := range season.Sections[index].Episodes {
			v := episodeSnapshot(ep)
			over := ui.NewSignal(false)
			row := ui.ButtonBase().Label("播放合集中的" + ep.Title).Selected(func() bool { return ep.BVID == d.BVID }).OnHover(over.Set)
			row.Style(s.Direction(s.Horizontal), s.Align(s.Center), theme.HoverMotion(), s.Padding(7, 10), s.Radius(theme.RadiusSM), s.Gap(8), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.OverlayHover)), s.When(func() bool { return ep.BVID == d.BVID }, s.Background(p.AccentSoft), s.TextColor(p.AccentText))).OnClick(func() { a.openRelated(v) }).Children(func() {
				ui.Column().Style(s.Width(0), s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
					cut := ui.Text(ep.Title).Style(theme.Body, s.Width(s.Fill), s.MaxLines(2)).Truncated()
					row.Tooltip(func() string {
						if cut.Get() {
							return ep.Title
						}
						return ""
					})
					if ep.PubDate > 0 {
						ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
							ui.Text(time.Unix(ep.PubDate, 0).Format("2006-01-02")).Style(theme.Micro, theme.Tabular, s.TextColor(p.TextMuted))
							a.partBadge(p, v)
						})
					}
				})
				if ep.PubDate <= 0 {
					a.partBadge(p, v)
				}
				showAction := func() bool { return over.Get() || row.FocusWithin() }
				// The duration still sizes this slot when the alternate action is visible.
				ui.Box().Style(s.MinWidth(32), s.Height(28), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Text(stamp(seconds(float64(ep.DurationSec)))).Style(theme.Micro, theme.Tabular, s.TextColor(p.TextMuted), s.When(showAction, s.Opacity(0)))
					ui.Show(showAction, func() {
						ui.DynamicOn(func() bool { return a.cfg.Get().Navigation.OpenRelatedInBackground }, func(bg bool) {
							icon, label, click := alternateVideoAction(bg, func(front bool) { a.open(v, front) })
							w.IconButton(icon, label, click, theme.HintMotion(), s.Position(s.Absolute), s.Insets(0), s.Size(s.Fill), s.TextColor(p.AccentText))
						})
					})
				})
			})
		}
	})
}
