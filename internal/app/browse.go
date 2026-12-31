package app

import (
	"slices"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/dev"
	"github.com/ZiyuZ/PiliFlow/internal/filter"
	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var categories = []string{"推荐", "番剧", "国创", "科技", "知识", "游戏", "动画", "音乐", "影视", "生活", "美食", "汽车"}

func (a *App) cardBaseWidth() float32 {
	if a.cfg != nil {
		switch a.cfg.Get().Appearance.CardSize {
		case "custom":
			return float32(a.cfg.Get().Appearance.CardWidthPx)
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
		case "custom":
			return float32(a.cfg.Get().Appearance.ContentWidthPx)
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

// The width setting describes the usable content, excluding both gutters.
// Keep this on the inner column or toolbar, never on the scroll viewport.
func (a *App) feedContent() s.Attr {
	return s.Of(s.Width(s.Fill), s.AlignSelf(s.Center), s.Padding(0, theme.PagePadX), s.MaxWidth(func() s.Length {
		if w := a.contentMaxWidth(); w > 0 {
			return s.Px(w + 2*theme.PagePadX)
		}
		return s.Auto
	}))
}

func (a *App) cardColumns(width float32) int {
	available := a.effectiveContentWidth(width) + theme.CardGap
	if a.cfg != nil && a.cfg.Get().Appearance.CardSize == "custom" {
		// Use whole columns, including each gap only once.
		return max(1, int(available/(a.cardBaseWidth()+theme.CardGap)+.5))
	}
	return max(2, int(available/a.cardBaseWidth()))
}

func (a *App) homeGridSize() (int, int) {
	v := a.homeViewport

	width := ui.Untrack(func() float32 { return a.effectiveContentWidth(v.Width - 2*theme.PagePadX) })
	cols := ui.Untrack(func() int { return a.cardColumns(width) })
	cardWidth := (width+theme.CardGap)/float32(cols) - theme.CardGap
	// Include partial rows. The text area reserves two title lines and metadata.
	rowHeight := cardWidth*9/16 + 72 + theme.CardGap
	return cols, max(1, int((v.Height+rowHeight-1)/rowHeight))
}

// Sidebar re-selection and keyboard refresh use the current list and filters.
func (a *App) refreshBrowse(sec tabs.BrowseSection) {
	scroll := a.scroll[sec]
	if sec == tabs.SectionHistory && a.historyKind.Peek() != 0 {
		// Local history tabs already reflect the current session.
		if scroll != nil {
			a.scrollTop(scroll)
		}
		return
	}
	if !a.auth.Peek().canBrowse(sec) {
		return
	}
	if sec == tabs.SectionMessages {
		if !a.inbox.loading.Peek() || a.inbox.page.Peek() != nil {
			if scroll != nil {
				scroll.ScrollTo(0, 0)
			}
			a.loadMessages(false)
		}
		return
	}
	f := a.feeds[sec]
	if sec == tabs.SectionFavorites && a.libraryKind.Peek() > 0 {
		f = a.libraryFeed
	}
	if f == nil {
		return
	}
	d := f.state.Peek()
	if d != nil && d.loading {
		return
	}
	// Home and Hot retain the old list and scroll position until success.
	if scroll != nil && sec != tabs.SectionHome && sec != tabs.SectionHot && sec != tabs.SectionDynamic {
		scroll.ScrollTo(0, 0)
	}
	switch sec {
	case tabs.SectionDynamic:
		a.refreshDynamic()
	case tabs.SectionLive:
		area := 0
		if d != nil {
			area = d.area
		}
		a.loadRooms(f, area, false, false)
		if a.auth.Peek().IsSignedIn() {
			a.loadRooms(a.followedLive, 0, false, true)
		}
	case tabs.SectionFavorites:
		if kind := a.libraryKind.Peek(); kind > 0 {
			a.loadLibrary(kind, false)
		} else if d != nil {
			a.reloadFolder(d.folderID)
		} else {
			a.reload(sec)
		}
	default:
		a.reload(sec)
	}
}

func (a *App) browse(p theme.Palette, sec tabs.BrowseSection) {
	if sec == tabs.SectionDevPreview && a.cfg.Peek().DeveloperMode {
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
	if requiresAccount(sec) {
		ui.DynamicOn(a.auth.Get, func(auth AuthSnapshot) {
			if auth.IsBooting() {
				ui.Column().Style(s.Size(s.Fill), s.Padding(24), s.Gap(14), s.Overflow(s.Clip)).Children(func() {
					for range 6 {
						w.CompactRowSkeleton(p)
					}
				})
				return
			}
			if sec != tabs.SectionHistory && !auth.canBrowse(sec) {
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
	if saved := a.tabs.BrowseScroll[sec]; saved > 0 && sec != tabs.SectionDynamic {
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
	if sec == tabs.SectionHistory {
		ui.DynamicOn(a.historyKind.Get, func(kind int) {
			if kind == 3 {
				a.bookmarksPage(p, scroll)
			} else if kind == 2 {
				a.viewingPage(p, scroll)
			} else if kind == 1 {
				a.openedPage(p, scroll)
			} else if !a.auth.Peek().canBrowse(sec) {
				ui.Column().Style(s.Size(s.Fill), s.PaddingTop(theme.PagePadY), s.Gap(18)).Children(func() {
					ui.Row().Style(a.feedContent(), s.Align(s.Center), s.Gap(14)).Children(func() {
						ui.Text(sections[sec].title).Style(theme.PageTitle, s.AlignSelf(s.Baseline), s.TextColor(p.Text))
						a.historyTabs(p, scroll)
					})
					a.authGate(p, sec)
				})
			} else {
				a.browseBody(p, sec, scroll)
			}
		})
		return
	}
	if sec == tabs.SectionFavorites {
		ui.DynamicOn(a.libraryKind.Get, func(kind int) {
			if kind > 0 {
				a.seasonLibrary(p, scroll, kind)
				return
			}
			a.browseBody(p, sec, scroll)
		})
		return
	}
	a.browseBody(p, sec, scroll)
}
func (a *App) browseBody(p theme.Palette, sec tabs.BrowseSection, scroll *ui.ScrollState) {
	if sec == tabs.SectionMessages {
		a.messageCenter(p, scroll)
		return
	}
	if sec == tabs.SectionLive {
		ui.Themed(ui.Untrack(p.Theme)).Style(s.Size(s.Fill), s.Background(p.Bg)).Children(func() { a.liveBrowse(p, scroll) })
		return
	}
	if f := a.feeds[sec]; f != nil {
		more := func() { a.loadFeed(sec, 0, true) }
		if sec == tabs.SectionHome {
			watchNearBottom(scroll, f, more)
		} else {
			watchScrollBottom(scroll, f, more)
		}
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
		homeWidth := func() float32 { return a.effectiveContentWidth(size.Get().Width - 2*theme.PagePadX) }
		compactHome := func() bool { return sec == tabs.SectionHome && homeWidth() < 850 }
		wrapHome := func() bool { return sec == tabs.SectionHome && homeWidth() < 560 }
		narrowLater := func() bool { return sec == tabs.SectionWatchLater && size.Get().Width < 800 }
		ui.Row().Style(a.feedContent(), s.Align(s.Center), s.Gap(14), s.Wrap(func() bool { return narrowLater() || wrapHome() || sec == tabs.SectionHistory }), s.When(func() bool { return narrowLater() || compactHome() }, s.Gap(8))).Children(func() {
			title := ui.Text(sections[sec].title).Style(theme.PageTitle, s.NoShrink(true), s.TextColor(p.Text))
			if sec == tabs.SectionHome || sec == tabs.SectionHistory || sec == tabs.SectionFavorites {
				title.Style(s.AlignSelf(s.Baseline))
			}
			if sec == tabs.SectionHistory {
				a.historyTabs(p, scroll)
			}
			if sec == tabs.SectionHome {
				a.categoryStrip(p, scroll)
				empty := ui.NewMemo(func() bool { return len(a.visibleHomeVideos(1)) == 0 })
				ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(10), s.When(compactHome, s.Gap(6)), s.When(wrapHome, s.Width(s.Fill), s.Justify(s.End))).Children(func() {
					ui.Show(func() bool { return a.category.Get() == 0 }, func() {
						ui.DynamicOn(func() bool { return a.auth.Get().IsSignedIn() }, func(signed bool) {
							sources := []string{"默认推荐", "游客推荐", "热门视频", "高赞优先"}
							if a.cfg.Peek().Navigation.HomeProtocol == "app" {
								sources = []string{"默认推荐", "游客推荐", "热门视频"}
								if !a.bili.HasAppLogin() {
									sources = sources[1:]
								}
							}
							if signed {
								sources = append(sources, "关注投稿")
							}
							source := ui.NewSignal(a.recommendationSource())
							w.Select(source, sources).Label("推荐来源").Style(s.Width(118)).OnChange(func() {
								a.change(func(c *store.Config) { c.Navigation.HomeSource = source.Peek() })
							})
						})
						ui.Show(func() bool { return a.cfg.Get().Navigation.ContinuousHome }, func() {
							toolbarAction(w.Play, "连续观看", "", compactHome).Disabled(empty.Get).OnClick(a.startContinuous)
						})
					})
					a.topButton(p, scroll)
					a.homeBatchButtons(p, scroll)
					a.feedRefreshButton(p, sec, "换一换", compactHome)
					toolbarAction(w.ListVideo, "批量打开", "在后台打开前 15 个视频", compactHome).Label("在后台打开前 15 个视频").Disabled(empty.Get).OnClick(func() {
						before := len(a.tabs.Tabs.Peek())
						var last tabs.TabID
						for _, v := range a.visibleHomeVideos(15) {
							last = a.openVideoTab(v)
						}
						a.noteBackground(last, before, "")
					})
				})
			} else if sec == tabs.SectionWatchLater {
				ui.Spacer()
				a.topButton(p, scroll)
				w.Select(a.watchOrder, []string{"默认顺序", "时长升序", "时长降序"}).Label("稍后再看排序").Style(s.Width(116))
				ui.Row().Style(s.Gap(10), s.Align(s.Center), s.When(narrowLater, s.Width(s.Fill))).Children(func() {
					a.laterActions(p)
					empty := func() bool { return len(a.laterVideos()) == 0 }
					w.ActionButton(ui.Button(""), w.Headphones, "仅音频连播").Disabled(empty).OnClick(func() { a.audioQueue(sec) })
					w.ActionButton(ui.PrimaryButton(""), w.Play, "全部连播").Disabled(empty).OnClick(func() {
						videos := ui.Untrack(a.laterVideos)
						if len(videos) > 0 {
							a.setQueue("稍后再看", videos)
							a.playQueued(videos[0], true)
						}
					})
				})
			} else if sec == tabs.SectionHistory {
				a.historyActions(p, scroll)
			} else if sec == tabs.SectionHot {
				ui.Spacer()
				a.topButton(p, scroll)
				a.feedRefreshButton(p, sec, "刷新", compactHome)
			} else if sec == tabs.SectionFavorites {
				a.libraryTabs(p, scroll)
				ui.Spacer()
				a.topButton(p, scroll)
				play := func() { a.audioQueue(sec) }
				empty := func() bool {
					f := a.feeds[sec]
					if f == nil {
						return true
					}
					d := f.state.Get()
					return d == nil || len(d.items) == 0
				}
				ui.DynamicOn(func() bool { return size.Get().Width < 640 }, func(compact bool) {
					if compact {
						w.IconButton(w.Headphones, "仅音频连播", play).Disabled(empty)
						return
					}
					w.ActionButton(ui.Button(""), w.Headphones, "仅音频连播").Disabled(empty).OnClick(play)
				})
			}
		})
		if sec == tabs.SectionHistory {
			ui.Row().Style(a.feedContent(), s.Gap(6), s.Align(s.Center)).Children(func() { a.historySearch(scroll) })
		}
		if sec == tabs.SectionWatchLater {
			ui.Row().Style(a.feedContent(), s.Align(s.Center), s.Gap(6)).Children(func() {
				w.SearchField(a.watchQuery, "搜索稍后再看", w.SearchOptions{Placeholder: "搜索稍后再看 · 标题、UP 主或 BV 号"}, s.MaxWidth(340))
				ui.Watch(a.watchQuery.Get, func(_, _ string) { scroll.ScrollTo(0, 0) })
			})
		}
		if sec == tabs.SectionFavorites {
			ui.Column().Style(a.feedContent(), s.Gap(10)).Children(func() { a.folderActions(p, scroll) })
		}
		if f := a.feeds[sec]; f != nil {
			viewport := a.feedViewport(sec, scroll, f)
			if sec == tabs.SectionHome {
				ui.Watch(viewport.Size().Get, func(v, _ ui.Size) {
					if v.Width > 0 && v.Height > 0 {
						a.homeViewport = v
						if a.waitHomeLayout {
							a.waitHomeLayout = false
							a.reload(tabs.SectionHome)
						}
					}
				})
			}
			viewport.Children(func() {
				a.feedGrid(p, feedScope(sec), sec, f.state.Get, func() float32 { return size.Get().Width - 2*theme.PagePadX }, func() {
					if d := f.state.Peek(); d != nil {
						a.loadFeed(sec, d.folderID, false)
					}
				}, a.feedLayout(p, scroll, f, func() { a.loadFeed(sec, 0, true) }))
			})
		}
	})
}

func (a *App) visibleHomeVideos(limit int) []media.Video {
	home := a.feeds[tabs.SectionHome]
	if home == nil {
		return nil
	}
	d := home.state.Get()
	if d == nil {
		return nil
	}
	items := make([]media.Video, 0, limit)
	for _, season := range d.seasons {
		v := seasonVideo(season)
		if !a.blocked(v) {
			items = append(items, v)
		}
		if len(items) == limit {
			return items
		}
	}
	for _, item := range d.items {
		v := snapshot(item)
		if !a.filteredCard(filter.ScopeHome, v, item, true) {
			items = append(items, v)
			if len(items) == limit {
				break
			}
		}
	}
	return items
}

func toolbarButton(label, hint string, compact func() bool) ui.Element {
	return ui.Button("").Label(label).Tooltip(func() string {
		if hint == "" && compact() {
			return label
		}
		return hint
	}).Style(s.NoShrink(true), s.Gap(6), s.When(compact, s.Padding(6, 9)))
}

func toolbarAction(icon *ui.SVG, label, hint string, compact func() bool) ui.Element {
	return toolbarButton(label, hint, compact).Children(func() {
		ui.Icon(icon).Style(s.Size(16))
		ui.Show(func() bool { return !compact() }, func() { ui.Text(label).Style(theme.Body, s.FontWeight(500)) })
	})
}

func (a *App) feedRefreshButton(p theme.Palette, sec tabs.BrowseSection, label string, compact func() bool) {
	f := a.feeds[sec]
	refresh := func() { a.reload(sec) }
	ui.DynamicOn(func() string {
		if d := f.state.Get(); d != nil {
			return d.refreshError
		}
		return ""
	}, func(failure string) {
		if failure != "" {
			toolbarAction(w.RefreshCw, "重试", "刷新失败 · "+failure, compact).OnClick(refresh)
			return
		}
		toolbarButton(label, "", compact).Disabled(func() bool { d := f.state.Get(); return d != nil && d.loading }).OnClick(refresh).Children(func() {
			ui.DynamicOn(func() bool {
				d := f.state.Get()
				return d != nil && d.loading
			}, func(loading bool) {
				if loading {
					ui.Spinner().Label("正在刷新").Style(s.Size(16), s.TextColor(p.AccentText))
				} else {
					ui.Icon(w.RefreshCw).Style(s.Size(16))
				}
			})
			ui.Show(func() bool { return !compact() }, func() { ui.Text(label).Style(theme.Body, s.FontWeight(500)) })
		})
	})
}

func (a *App) filterScroll(sec tabs.BrowseSection) *ui.ScrollState {
	if a.filterStrips[sec] == nil {
		a.filterStrips[sec] = ui.NewScrollState()
	}
	return a.filterStrips[sec]
}

func (a *App) categoryStrip(p theme.Palette, scroll *ui.ScrollState) {
	w.FilterStrip(p, a.filterScroll(tabs.SectionHome), "分区", func(add w.FilterButton) {
		nav := a.cfg.Peek().Navigation
		for _, label := range visibleLabels(categories, nav.HomeSections, nav.HiddenSections) {
			i := slices.Index(categories, label)
			if i != 0 && bili.RegionIDs[label] == 0 {
				continue
			}
			add(label, func() bool { return a.category.Get() == i }, func() {
				if i != a.category.Peek() {
					a.recommendations = homeBatches{}
					a.category.Set(i)
				}
				scroll.ScrollTo(0, 0)
				a.reload(tabs.SectionHome)
			})
		}
	}).Style(s.Width(0), s.Grow(1), s.AlignSelf(s.Baseline))
}

func (a *App) authGate(p theme.Palette, sec tabs.BrowseSection) {
	icon, title, subtitle := w.Dynamic, "登录后查看关注动态", "查看关注的 UP 主发布的视频、图文和专栏"
	switch sec {
	case tabs.SectionMessages:
		icon, title, subtitle = w.Bell, "登录后查看消息", "查看回复、提及、收到的赞与系统通知"
	case tabs.SectionWatchLater:
		icon, title, subtitle = w.WatchLater, "登录后使用稍后再看", "跨设备同步待看视频清单，支持一键连播"
	case tabs.SectionHistory:
		icon, title, subtitle = w.Clock, "登录后同步观看历史", "在这里继续观看其他设备上看过的视频"
	case tabs.SectionFavorites:
		icon, title, subtitle = w.Bookmark, "登录后查看我的收藏", "查看收藏夹、追番、追剧和订阅内容"
	}
	ui.Box().Style(s.Size(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(24)).Children(func() {
		if auth := a.auth.Peek(); auth.Reason != "" {
			subtitle = auth.Reason
		}
		w.StateCard(p, icon, title, subtitle, "立即登录", func() { a.loginOpen.Set(true) }, w.LogIn)
	})
}

// Animate moves inside a visible grid row only. No enter/exit effects on
// virtualized cards: normal scrolling must never bring up a fading row.
func libraryMove() s.Attr {
	t := ui.Untrack(theme.TransitionTabOpen)
	t.Position, t.Shadow = t.Pose, t.Pose
	return ui.Animate(t)
}

func (a *App) videoRow(p theme.Palette, sec tabs.BrowseSection, i int, v media.Video, c w.Card) {
	action := a.bindCard(&c, v)
	motion := theme.HoverMotion()
	if sec == tabs.SectionWatchLater {
		motion = libraryMove()
	}
	w.ContextMenu(ui.ButtonBase().Group().Label(v.Title).OnHover(action.hover), action.menu(sec)).OnClick(func() { action.click(false) }).OnPointer(func(e ui.PointerEvent) {
		if e.Kind == ui.PointerRelease && e.Button == 2 {
			action.click(true)
		}
	}).Style(s.Width(s.Fill), s.Padding(12), s.Background(p.Surface), s.Radius(theme.RadiusMD), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.TabHoverBg)), motion).Children(func() {
		c.Title, c.Author = v.Title, v.Author
		o := w.CompactRowOptions{}
		meta := c.Duration
		if sec == tabs.SectionHot {
			o.Rank = i + 1
			if c.Views != "" {
				meta = c.Views + " 播放"
			}
		}
		o.Meta = v.Author + "  ·  " + meta
		if sec == tabs.SectionWatchLater {
			o.Trailing = func() {
				ui.ButtonBase().Label("移出稍后再看").Tooltip("移出稍后再看").OnClick(func() { a.removeLibraryItem(sec, v) }).Style(theme.TapMotion(), s.AlignSelf(s.Center), s.Padding(6), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.Focused(s.Opacity(1)), s.Cursor(s.CursorPointer), s.TextColor(p.TextMuted)).Children(func() { ui.Icon(w.X).Style(s.Size(16)) })
			}
		}
		w.CompactVideoRow(p, c, o)
	})
}

func gridViewport() ui.Element {
	return ui.Column().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.MinHeight(0), s.PaddingTop(6))
}

func (a *App) feedViewport(sec tabs.BrowseSection, scroll *ui.ScrollState, f *feed) ui.Element {
	return w.ContextMenu(gridViewport(), a.feedMenu(sec, scroll, f))
}
func (a *App) feedLayout(p theme.Palette, scroll *ui.ScrollState, f *feed, more func()) w.GridLayout {
	layout := feedLayout(p, scroll, f, more)
	layout.Content = a.feedContent()
	if f == a.feeds[tabs.SectionHome] {
		lastCount := -1
		layout.WatchFill = func(visible func() bool, count func() int) {
			watchAutoFill(f, func() bool {
				// Stop if the previous automatic page added no visible cards.
				return visible() && scroll.Y() <= 40 && (f.autoFillPages == 0 || count() != lastCount)
			}, func() {
				lastCount = count()
				more()
			})
		}
	}
	return layout
}

func feedLayout(p theme.Palette, scroll *ui.ScrollState, f *feed, more func()) w.GridLayout {
	return w.GridLayout{Scroll: scroll, Estimate: 246, Footer: func() { ui.DynamicOn(f.state.Get, func(d *feedData) { pageFooter(p, d, more) }) }}
}
