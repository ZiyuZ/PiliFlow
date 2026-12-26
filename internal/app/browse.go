package app

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/dev"
	"github.com/ZiyuZ/PiliFlow/internal/filter"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) cardBaseWidth() float32 {
	if a.cfg != nil {
		switch a.cfg.Get().Appearance.CardSize {
		case "compact":
			return 246
		case "large":
			return 360
		}
	}
	return 300
}

func (a *App) contentMaxWidth() float32 {
	if a.cfg != nil {
		switch a.cfg.Get().Appearance.ContentWidth {
		case "full":
			return 0
		case "narrow":
			return 1200
		}
	}
	return 1560
}

func (a *App) effectiveContentWidth(avail float32) float32 {
	if w := a.contentMaxWidth(); w > 0 && avail > w {
		return w
	}
	return avail
}

func (a *App) centeredContent() s.Attr {
	return s.Of(s.AlignSelf(s.Center), s.MaxWidth(func() s.Length {
		if w := a.contentMaxWidth(); w > 0 {
			return s.Px(w)
		}
		return s.Auto
	}))
}

func (a *App) cardColumns(width float32) int {
	return max(2, int((a.effectiveContentWidth(width)+theme.CardGap)/a.cardBaseWidth()))
}

func (a *App) browse(p theme.Palette, sec tabs.BrowseSection) {
	if sec == tabs.SectionDevPreview && dev.Enabled() {
		dev.PreviewView(func() theme.Palette { return p })
		return
	}
	if a.scroll[sec] == nil {
		a.scroll[sec] = ui.NewScrollState()
	}
	scroll := a.scroll[sec]
	if a.scheduleSessionSave != nil {
		ctx := ui.Current()
		ui.Effect(func() {
			scroll.Y()
			ui.OnCleanup(ctx.After(150*time.Millisecond, a.scheduleSessionSave))
		})
	}
	if sec == tabs.SectionDynamic || sec == tabs.SectionWatchLater || sec == tabs.SectionFavorites || a.bili != nil && sec == tabs.SectionHistory {
		ui.DynamicOn(a.auth.Get, func(auth AuthSnapshot) {
			if auth.IsBooting() {
				ui.Column().Style(s.Size(s.Fill), s.Padding(24), s.Gap(14), s.Overflow(s.Clip)).Children(func() {
					for range 6 {
						w.CompactRowSkeleton(p)
					}
				})
				return
			}
			if !auth.canBrowse(sec) {
				a.authGate(p, sec)
				return
			}
			a.browseSection(p, sec, scroll)
		})
		return
	}
	a.browseSection(p, sec, scroll)
}

func (a *App) browseSection(p theme.Palette, sec tabs.BrowseSection, scroll *ui.ScrollState) {
	if saved := a.tabs.BrowseScroll[sec]; saved > 0 {
		ctx := ui.Current()
		ui.Effect(func() {
			if scroll.MaxY() > 0 && saved > 0 {
				ui.OnCleanup(ctx.After(0, func() {
					if scroll.MaxY() > 0 {
						if scroll.Y() == 0 {
							scroll.ScrollTo(0, saved)
						}
						saved = 0
					}
				}))
			}
		})
	}
	if sec == tabs.SectionLive {
		ui.Themed(ui.Untrack(p.Theme)).Style(s.Size(s.Fill), s.Background(p.Bg)).Children(func() { a.liveBrowse(p, scroll) })
		return
	}
	if f := a.feeds[sec]; f != nil {
		watchScrollBottom(scroll, f, func() { a.loadFeed(sec, 0, true) })
		if f.state.Peek() == nil {
			ui.OnCleanup(ui.Current().After(0, func() {
				if f.state.Peek() == nil {
					a.reload(sec)
				}
			}))
		}
	}
	if sec == tabs.SectionDynamic {
		a.dynamicFeed(p, scroll)
		return
	}
	if sec == tabs.SectionSettings {
		a.settings(p)
		return
	}
	page := ui.Column().Style(s.Size(s.Fill), s.PaddingTop(theme.PagePadY), s.Gap(18))
	size := page.Size()
	page.Children(func() {
		ui.Row().Style(a.centeredContent(), s.Width(s.Fill), s.Align(s.Center), s.Padding(0, theme.PagePadX), s.Gap(14)).Children(func() {
			ui.Text(sections[sec].title).Style(theme.PageTitle, s.TextColor(p.Text))
			if sec == tabs.SectionHome {
				a.categoryStrip(p, scroll)
				if a.bili != nil {
					actionButton(ui.Button(""), w.RefreshCw, "换一换").OnClick(func() { a.freshIdx++; scroll.ScrollTo(0, 0); a.reload(sec) })
				}
				actionButton(ui.Button(""), w.ListVideo, "批量打开").Label("批量后台打开 15 个视频").Tooltip("后台打开前 15 个视频").OnClick(func() {
					opened := 0
					openVisible := func(v tabs.VideoSnapshot) {
						if !a.blocked(v) {
							a.open(v, false)
							opened++
						}
					}
					if a.bili != nil {
						if d := a.feeds[sec].state.Peek(); d != nil {
							for _, item := range d.items {
								openVisible(snapshot(item))
								if opened == 15 {
									break
								}
							}
						}
						return
					}
					for _, f := range catalog {
						openVisible(f.snapshot())
						if opened == 15 {
							break
						}
					}
				})
			} else if sec == tabs.SectionWatchLater {
				ui.Spacer()
				ui.Select(a.watchOrder, []string{"默认顺序", "时长升序", "时长降序"}).Label("稍后再看排序").Style(s.Width(116))
				if a.bili != nil {
					a.laterActions(p)
				}
				actionButton(ui.Button(""), w.Headphones, "仅音频连播").OnClick(func() { a.audioQueue(sec) })
				actionButton(ui.PrimaryButton(""), w.Play, "全部连播").OnClick(func() {
					videos := sortedLater(a.watchLater.Peek(), a.watchOrder.Peek())
					if len(videos) > 0 {
						a.setQueue("稍后再看", videos)
						a.playQueued(videos[0], true)
					}
				})
			} else if sec == tabs.SectionHistory && a.bili != nil {
				a.historyActions(p)
			} else if sec == tabs.SectionHot {
				if a.bili != nil {
					ui.Spacer()
					actionButton(ui.Button(""), w.RefreshCw, "刷新").OnClick(func() { scroll.ScrollTo(0, 0); a.reload(sec) })
					return
				}
				ui.Text("按播放量排序").Style(theme.Caption, s.TextColor(p.TextMuted))
			} else {
				if sec == tabs.SectionFavorites {
					ui.Spacer()
					actionButton(ui.Button(""), w.Headphones, "仅音频连播").OnClick(func() { a.audioQueue(sec) })
				}
				ui.Text(map[tabs.BrowseSection]string{tabs.SectionFavorites: "我的收藏", tabs.SectionHistory: "最近观看", tabs.SectionDevPreview: "控件与动效"}[sec]).Style(theme.Caption)
			}
		})
		if a.bili != nil && sec == tabs.SectionFavorites {
			ui.Column().Style(s.Width(s.Fill), a.centeredContent()).Children(func() { a.folderActions(p, scroll) })
		}
		ui.ScrollView().TrackScroll(scroll).Style(s.Size(s.Fill), s.Padding(6, theme.PagePadX, 24)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), a.centeredContent()).Children(func() {
				if f := a.feeds[sec]; f != nil {
					ui.Column().Style(s.Width(s.Fill)).Children(func() {
						a.feedGrid(p, feedScope(sec), sec, f.state.Get, func() float32 { return size.Get().Width - 2*theme.PagePadX }, func() {
							if d := f.state.Peek(); d != nil {
								a.loadFeed(sec, d.folderID, false)
							}
						})
						ui.DynamicOn(f.state.Get, func(d *feedData) { pageFooter(p, d, func() { a.loadFeed(sec, 0, true) }) })
					})
					return
				}
				if sec == tabs.SectionWatchLater || sec == tabs.SectionHot {
					a.videoList(p, sec, func() float32 { return size.Get().Width - 2*theme.PagePadX })
					return
				}
				ui.Box().Style(s.Columns(func() s.TrackList {
					return s.Repeat(a.cardColumns(size.Get().Width-2*theme.PagePadX), s.Fr(1))
				}), s.Gap(theme.CardGap), s.Align(s.Start), s.Width(s.Fill)).Children(func() {
					ui.DynamicOn(a.category.Get, func(category int) {
						show := func(v tabs.VideoSnapshot) {
							ui.Show(func() bool { return sec != tabs.SectionHome || !a.blocked(v) }, func() { a.videoCard(p, v) })
						}
						if sec == tabs.SectionHistory {
							for _, v := range a.history {
								a.recentVideoCard(p, v)
							}
							if len(a.history) > 0 {
								return
							}
						}
						for i, f := range catalog {
							switch sec {
							case tabs.SectionHome:
								if category != 0 && f.category != category {
									continue
								}
							case tabs.SectionFavorites:
								if i%3 != 0 {
									continue
								}
							case tabs.SectionHistory:
								if i%4 != 2 {
									continue
								}
							}
							show(f.snapshot())
						}
					})
				})
			})
		})
	})
}

func horizontalStrip(strip *ui.ScrollState) ui.Element {
	return ui.Row().TrackScroll(strip).Scrollbars(false).OnScroll(func(ev ui.ScrollEvent) bool {
		if ev.DX != 0 || ev.DY == 0 || strip.MaxX() == 0 {
			return false
		}
		x := strip.X()
		if target, _, ok := strip.Target(); ok {
			x = target
		}
		x = min(strip.MaxX(), max(0, x+ev.DY))
		if ev.Precise || theme.ReduceMotion.Peek() {
			strip.ScrollTo(x, 0)
		} else {
			strip.ScrollTo(x, 0, theme.AnimTab)
		}
		return true
	}).Style(s.MinWidth(0), s.Overflow(s.ScrollX))
}

func (a *App) categoryStrip(p theme.Palette, scroll *ui.ScrollState) {
	horizontalStrip(a.catStrip).Style(s.Grow(1), s.Gap(6)).Children(func() {
		for i, label := range categories {
			if a.bili != nil && i != 0 && bili.RegionIDs[label] == 0 {
				continue
			}
			ui.ButtonBase().Label(label).OnClick(func() {
				a.category.Set(i)
				scroll.ScrollTo(0, 0)
				if a.bili != nil {
					a.freshIdx = 0
					a.reload(tabs.SectionHome)
				}
			}).Style(s.NoShrink(true), s.Padding(6, 10), s.Cursor(s.CursorPointer), s.Radius(theme.RadiusSM), s.TextColor(p.TextSecondary), s.Hover(s.Background(p.TabHoverBg)), s.When(func() bool { return a.category.Get() == i }, s.Background(p.AccentSoft), s.TextColor(p.AccentText))).Children(func() { ui.Text(label).Style(s.FontSize(13), s.FontWeight(500)) })
		}
	})
}

func (a *App) authGate(p theme.Palette, sec tabs.BrowseSection) {
	icon, title, subtitle := w.Dynamic, "登录后查看关注动态", "同步你关注的 UP 主最新投稿、图文与专栏动态"
	switch sec {
	case tabs.SectionWatchLater:
		icon, title, subtitle = w.WatchLater, "登录后使用稍后再看", "跨设备同步待看视频清单，支持一键连播"
	case tabs.SectionHistory:
		icon, title, subtitle = w.Clock, "登录后查看观看历史", "同步你的哔哩哔哩观看记录"
	case tabs.SectionFavorites:
		icon, title, subtitle = w.Bookmark, "登录后查看我的收藏", "浏览你的全部收藏夹与珍藏视频"
	}
	ui.Box().Style(s.Size(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(24)).Children(func() {
		if auth := a.auth.Peek(); auth.Reason != "" {
			subtitle = auth.Reason
		}
		actionCard(p, icon, title, subtitle, "立即登录", func() { a.loginOpen.Set(true) })
	})
}

func (a *App) openPreferred(v tabs.VideoSnapshot) {
	a.open(v, !a.cfg.Peek().Navigation.ClickOpensInBackground)
}

func rankedFilms() []film {
	list := slices.Clone(catalog)
	views := func(f film) float64 { n, _ := strconv.ParseFloat(strings.TrimSuffix(f.views, "万"), 64); return n }
	slices.SortStableFunc(list, func(a, b film) int { return cmp.Compare(views(b), views(a)) })
	return list
}

func savedVideos() []tabs.VideoSnapshot {
	var videos []tabs.VideoSnapshot
	for i, f := range catalog {
		if i%4 == 1 {
			videos = append(videos, f.snapshot())
		}
	}
	return videos
}

func (a *App) videoList(p theme.Palette, sec tabs.BrowseSection, availW func() float32) {
	ui.Box().Style(s.Columns(func() s.TrackList {
		cols := max(1, int((a.effectiveContentWidth(availW())+theme.CardGap)/460))
		return s.Repeat(cols, s.Fr(1))
	}), s.Gap(12), s.Width(s.Fill)).Children(func() {
		if sec == tabs.SectionWatchLater {
			ui.Dynamic(func() { a.videoRows(p, sec, sortedLater(a.watchLater.Get(), a.watchOrder.Get())) })
			return
		}
		var videos []tabs.VideoSnapshot
		for _, f := range rankedFilms() {
			videos = append(videos, f.snapshot())
		}
		ui.Dynamic(func() { a.videoRows(p, sec, videos) })
	})
}

func (a *App) videoRows(p theme.Palette, sec tabs.BrowseSection, videos []tabs.VideoSnapshot) {
	for i, v := range videos {
		if sec == tabs.SectionHot && a.blockedIn(filter.ScopeHot, v) {
			continue
		}
		a.videoRow(p, sec, i, v, card(v))
	}
}

func (a *App) videoRow(p theme.Palette, sec tabs.BrowseSection, i int, v tabs.VideoSnapshot, c w.Card) {
	ui.ButtonBase().Group().Label(v.Title).PopoverMenu(a.sectionMenu(v, sec)).OnClick(func() { a.openPreferred(v) }).OnPointer(func(e ui.PointerEvent) {
		if e.Kind == ui.PointerRelease && e.Button == 2 {
			a.open(v, false)
		}
	}).Style(s.Width(s.Fill), s.Padding(12), s.Background(p.Surface), s.Radius(theme.RadiusMD), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.TabHoverBg)), ui.Animate(ui.Untrack(theme.TransitionHover))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
			if sec == tabs.SectionHot {
				color, bg := p.TextMuted, p.TabHoverBg
				if i < 3 {
					color, bg = p.AccentText, p.AccentSoft
				}
				ui.Text(fmt.Sprintf("#%d", i+1)).Style(theme.Body, theme.Tabular, s.FontWeight(700), s.Background(bg), s.Radius(theme.RadiusSM), s.Padding(6, 0), s.TextAlign(s.Center), s.TextColor(color), s.Width(36), s.AlignSelf(s.Center))
			}
			ui.Column().Style(s.Width(136)).Children(func() { w.CompactCover(c, theme.RadiusMD) })
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(8), s.AlignSelf(s.Center)).Children(func() {
				ui.Text(v.Title).Style(theme.CardTitle, s.TextColor(p.Text))
				meta := c.Duration
				if sec == tabs.SectionHot && c.Views != "" {
					meta = c.Views + "播放"
				}
				ui.Text(v.Author+"  ·  "+meta).Style(theme.Caption, s.TextColor(p.TextMuted))
			})
			if sec == tabs.SectionWatchLater {
				ui.ButtonBase().Label("移出稍后再看").Tooltip("移出稍后再看").OnClick(func() { a.removeLibraryItem(sec, v) }).Style(s.AlignSelf(s.Center), s.Padding(6), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.Focused(s.Opacity(1)), s.Cursor(s.CursorPointer), s.TextColor(p.TextMuted)).Children(func() { ui.Icon(w.X).Style(s.Size(16)) })
			}
		})
	})
}
