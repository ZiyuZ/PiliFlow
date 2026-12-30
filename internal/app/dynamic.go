package app

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	contentfilter "github.com/ZiyuZ/PiliFlow/internal/filter"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type post struct {
	*bili.DynamicPost
	quote string
	tail  *[]post
}

func (a *App) refreshDynamic() {
	a.rememberDynamic()
	a.tabs.BrowseScroll[tabs.SectionDynamic] = 0
	if scroll := a.scroll[tabs.SectionDynamic]; scroll != nil {
		scroll.ScrollTo(0, 0)
	}
	a.reload(tabs.SectionDynamic)
}

func (a *App) dynamicFeed(p theme.Palette, scroll *ui.ScrollState) {
	filter := a.dynamicFilter
	page := ui.Column().Style(s.Size(s.Fill), s.PaddingTop(theme.PagePadY), s.Gap(10))
	size := page.Size()
	cols := func() int { return a.dynamicColumns(size.Get().Width - 2*theme.PagePadX) }
	centered := s.Of(s.Width(s.Fill), s.MaxWidth(func() float32 {
		if cols() == 3 {
			return a.effectiveContentWidth(size.Get().Width)
		}
		return a.effectiveContentWidth([...]float32{740, 1180}[cols()-1])
	}), s.AlignSelf(s.Center))
	reading := a.trackDynamicReading(scroll, filter)
	page.Children(func() {
		ui.Row().Style(s.Padding(0, theme.PagePadX), s.Justify(s.Center)).Children(func() {
			compact := func() bool { return size.Get().Width < 660 }
			ui.Row().Style(centered, s.Align(s.Center), s.Gap(8), s.When(compact, s.Gap(4))).Children(func() {
				ui.Text("动态").Style(theme.PageTitle, s.NoShrink(true), s.AlignSelf(s.Baseline), s.When(func() bool { return size.Get().Width >= 630 }, s.PaddingRight(12)))
				types := w.SegmentedAuto(p, filter, []string{"全部", "视频投稿", "图文动态", "专栏转发", "直播"})
				types.Style(s.AlignSelf(s.Baseline))
				types.Label("动态类型").OnChange(func() {
					a.rememberDynamic()
					a.tabs.BrowseScroll[tabs.SectionDynamic] = 0
					scroll.ScrollTo(0, 0)
				})
				ui.Spacer()
				ui.DynamicOn(func() int {
					if compact() {
						return 0
					}
					return a.dynamicUnread.Get()
				}, func(n int) {
					if n > 0 {
						label := fmt.Sprintf("有 %d 条新动态 · 刷新", n)
						ui.ButtonBase().Label(label).OnClick(a.refreshDynamic).Style(theme.HintMotion(), s.Height(28), s.Padding(0, 10), s.Radius(theme.RadiusPill), s.Background(p.AccentSoft), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.TabHoverBg)), s.Align(s.Center)).Children(func() {
							ui.Text(func() string {
								if size.Get().Width < 820 {
									return fmt.Sprintf("%d 条新动态", n)
								}
								return label
							}).Style(s.MaxLines(1), theme.Caption, theme.Tabular, s.FontWeight(600), s.TextColor(p.AccentText))
						})
					}
				})
				a.topButton(p, scroll)
				reading.button(p, func() bool { return size.Get().Width >= 1100 })
				ui.DynamicOn(func() int {
					if compact() {
						return a.dynamicUnread.Get()
					}
					return 0
				}, func(n int) {
					if n <= 0 {
						w.IconButton(w.RefreshCw, "刷新", a.refreshDynamic, s.Size(30), s.TextColor(p.TextSecondary))
						return
					}
					label := fmt.Sprintf("有 %d 条新动态 · 刷新", n)
					ui.ButtonBase().Label("刷新").Tooltip(label).OnClick(a.refreshDynamic).Style(theme.HintMotion(), s.Height(28), s.NoShrink(true), s.Align(s.Center), s.Gap(4), s.Padding(0, 6), s.Cursor(s.CursorPointer), s.Radius(theme.RadiusSM), s.Background(p.AccentSoft), s.TextColor(p.AccentText)).Children(func() {
						ui.Icon(w.RefreshCw).Style(s.Size(14))
						count := fmt.Sprint(n)
						if n > 99 {
							count = "99+"
						}
						ui.Text(count).Style(theme.Caption, theme.Tabular)
					})
				})
				ui.PrimaryButton("").Label("连播动态视频").OnClick(a.startDynamicQueue).Style(theme.TapMotion(), s.Padding(7, 12), s.Gap(6), s.Radius(theme.RadiusSM), s.Background(p.Accent), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.AccentHover))).Children(func() {
					ui.Icon(w.Play).Style(s.Size(16), s.TextColor(p.OnAccent))
					ui.Show(func() bool { return size.Get().Width >= 750 }, func() { ui.Text("连播动态视频").Style(theme.Body, s.FontWeight(600), s.TextColor(p.OnAccent)) })
				})
			})
		})
		if a.auth.Peek().IsSignedIn() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(0, theme.PagePadX)).Children(func() { a.followFilters(p, centered) })
		}
		viewport := w.TrackFeed(ui.ScrollView(), scroll).Style(s.Size(s.Fill), s.Padding(0, theme.PagePadX))
		if f := a.feeds[tabs.SectionDynamic]; f != nil {
			w.ContextMenu(viewport, a.feedMenu(tabs.SectionDynamic, scroll, f))
		}
		reading.viewport = viewport
		viewport.Children(func() {
			ui.Column().Style(centered, w.ViewportMinHeight(viewport), s.Padding(10, 0, 24), s.Gap(theme.CardGap)).Children(func() {
				// Wait for a real width before deciding whether the mark is in the first row.
				ui.DynamicOn(func() int {
					if size.Get().Width <= 0 {
						return 0
					}
					return cols()
				}, func(n int) {
					if n == 0 {
						return
					}
					ui.DynamicOn(func() string { return a.cfg.Get().Appearance.DynamicCardStyle }, func(style string) {
						ui.DynamicOn(filter.Get, func(i int) {
							a.dynamicPostGrid(p, a.feeds[tabs.SectionDynamic].state.Get, i, n, reading, style == "inset")
						})
					})
				})
			})
		})
	})
}

func (a *App) dynamicColumns(width float32) int {
	n := waterfallColumns(a.effectiveContentWidth(width))
	if a.cfg != nil {
		switch a.cfg.Get().Appearance.DynamicLayout {
		case "single":
			return 1
		case "two":
			return min(2, n)
		}
	}
	return n
}

func waterfallColumns(width float32) int {
	if width >= 1260 {
		return 3
	}
	if width >= 840 {
		return 2
	}
	return 1
}

func (item post) referencedVideo() bool {
	return item.Video != nil && item.Type != "" && item.Type != "video"
}

// Estimate at a typical column width so resizing within a breakpoint keeps the order.
func (item post) estimatedHeight() int {
	lines := func(text string) int {
		if text == "" {
			return 0
		}
		n := 0
		for line := range strings.SplitSeq(text, "\n") {
			n += max(1, (utf8.RuneCountInString(line)+25)/26)
		}
		return min(n, dynamicPreviewLines+1)
	}
	// Padding and borders, author, divider, footer and two gaps.
	h := 26 + 30 + 1 + 28 + 20
	if item.Text != "" {
		h += 10 + 22*lines(item.Text)
	}
	if item.Room != nil {
		h += 390*9/16 + 10 + min(2, lines(item.Room.Title))*21
		if item.Type == "forward" && item.quote == "" {
			h += 36
		}
	} else if item.referencedVideo() {
		h += 10 + 22 + 78 + 16
		if item.quote != "" {
			h += 8 + 21*lines(item.quote)
		}
	} else if item.Video != nil {
		titleLines := min(2, lines(item.Video.Title))
		h += 10 + 390*9/16 + 10 + titleLines*21 + 4 + 16
	}
	if item.quote != "" && !item.referencedVideo() {
		h += 10 + 16 + 21*lines(item.quote)
		if item.QuoteSource != "" {
			h += 20
		}
	}
	if n := min(len(item.Images), 9); n == 1 {
		h += 250
	} else if n > 1 {
		cols := w.PhotoColumns(n)
		rows := (n + cols - 1) / cols
		h += 10 + rows*((390-8*(cols-1))/cols) + 8*(rows-1)
	}
	return h
}

func distributeWaterfall(items []post, cols int) [][]post {
	columns := make([][]post, cols)
	heights := make([]int, cols)
	for _, item := range items {
		shortest := 0
		for i, h := range heights {
			if h < heights[shortest] {
				shortest = i
			}
		}
		columns[shortest] = append(columns[shortest], item)
		heights[shortest] += item.estimatedHeight()
	}
	return columns
}

func (a *App) filteredPosts(d *feedData, filter int) []post {
	var items []post
	if d != nil {
		for i := range d.posts {
			v := &d.posts[i]
			if a.blockedDynamic(*v) || v.Video != nil && a.hiddenByProgress(*v.Video) {
				continue
			}
			kind := 2
			switch v.Type {
			case "live":
				kind = 4
			case "video":
				kind = 1
			case "article", "forward":
				kind = 3
			}
			if filter != 0 && filter != kind {
				continue
			}
			quote := strings.TrimSpace(v.QuoteTitle + "\n" + v.QuoteText)
			if v.Video != nil && v.QuoteTitle == v.Video.Title {
				quote = strings.TrimSpace(v.QuoteText)
				if quote == v.Video.Title {
					quote = ""
				}
			}
			items = append(items, post{DynamicPost: v, quote: quote})
		}
	}
	return items
}

func (a *App) dynamicPostGrid(p theme.Palette, get func() *feedData, filter, cols int, reading *dynamicReading, inset bool) {
	// Split in feed order before balancing columns. The saved post always
	// starts the left column of the second waterfall, even after a resize.
	type layout struct {
		above, below [][]post
		atTop        bool
		first        string
	}
	balance := func(items []post) [][]post {
		if !a.cfg.Get().Navigation.FoldPosts {
			return distributeWaterfall(items, cols)
		}
		var grouped []post
		for len(items) > 0 {
			first := items[0]
			n := 1
			for n < len(items) && first.AuthorMID != 0 && first.Published > 0 && items[n].AuthorMID == first.AuthorMID && items[n].Published <= first.Published && items[n].Published >= first.Published-1800 && first.Room == nil && items[n].Room == nil {
				n++
			}
			if n > 1 {
				rest := items[1:n]
				first.tail = &rest
			}
			grouped = append(grouped, first)
			items = items[n:]
		}
		return distributeWaterfall(grouped, cols)
	}
	grid := ui.NewMemoFunc(func() layout {
		items := a.filteredPosts(get(), filter)
		cut := len(items)
		var result layout
		if len(items) > 0 {
			result.first = items[0].ID
			if id := reading.anchor.Get(); id != "" {
				for i, item := range items {
					if item.ID == id {
						// Keep the first row intact. There is no earlier row to
						// separate, even if the saved post is in column two.
						if i < cols {
							result.atTop = true
						} else {
							cut = i
						}
						break
					}
				}
			}
		}
		if cut > 0 {
			result.above = balance(items[:cut])
		}
		if cut < len(items) {
			result.below = balance(items[cut:])
		}
		return result
	}, nil)
	section := func(columns func() [][]post) {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(theme.CardGap)).Children(func() {
			for i := range cols {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Width(s.Fill), s.Gap(theme.CardGap)).Children(func() {
					ui.For(func() []post {
						if list := columns(); i < len(list) {
							return list[i]
						}
						return nil
					}, func(item post) string { return item.ID }, func(item post) {
						card := a.feedCard(item, p, cols > 1, inset)
						reading.trackCard(item.ID, card)
						if item.tail != nil {
							expanded := ui.NewSignal(false)
							ui.ButtonBase().OnClick(func() { expanded.Set(!expanded.Peek()) }).Style(theme.HoverMotion(), s.Width(s.Fill), s.Padding(6), s.Cursor(s.CursorPointer), s.Radius(theme.RadiusSM), s.Background(p.AccentSoft)).Children(func() {
								ui.Text(func() string {
									if expanded.Get() {
										return "收起连续动态"
									}
									return fmt.Sprintf("展开 %s 的另外 %d 条动态", item.Author, len(*item.tail))
								}).Style(theme.Caption, s.MaxLines(1), s.TextColor(p.AccentText))
							})
							ui.Show(expanded.Get, func() {
								for _, sub := range *item.tail {
									reading.trackCard(sub.ID, a.feedCard(sub, p, cols > 1, inset))
								}
							})
						}
					})
				})
			}
		})
	}
	ui.Show(func() bool { return grid.Get().above != nil }, func() {
		section(func() [][]post { return grid.Get().above })
	})
	seen := func() {
		a.saveDynamic(reading.scope, grid.Peek().first)
	}
	ui.Watch(func() bool { return grid.Get().atTop }, func(top, _ bool) {
		reading.atTop.Set(top)
		if top {
			reading.seeking.Set(false)
			seen()
		}
	})
	ui.Show(func() bool { return grid.Get().below != nil }, func() {
		reading.divider(p, seen)
		section(func() [][]post { return grid.Get().below })
	})
	load := func() { a.loadFeed(tabs.SectionDynamic, 0, true) }
	ui.Dynamic(func() {
		d := get()
		switch {
		case d == nil || d.loading:
			for range 3 {
				w.FeedCardSkeleton(p)
			}
		case d.errText != "" && !d.more:
			w.StateCard(p, w.Dynamic, "动态加载失败", d.errText, "重试", func() { a.reload(tabs.SectionDynamic) })
		default:
			if g := grid.Get(); g.above == nil && g.below == nil && !d.loadingMore {
				w.EmptyState(p, w.Dynamic, "暂无此类动态")
			}
			pageFooter(p, d, load)
		}
	})
}

func (a *App) blockedDynamic(p bili.DynamicPost) bool {
	input := contentfilter.DynamicInput{Author: p.Author, AuthorMID: p.AuthorMID, Text: p.Text, QuoteTitle: p.QuoteTitle, QuoteText: p.QuoteText, IsForward: p.Type == "DYNAMIC_TYPE_FORWARD" || p.Type == "forward" || p.QuoteText != "", IsImagesOnly: p.Video == nil && len(p.Images) > 0 && p.QuoteText == ""}
	if p.Video != nil {
		input.VideoTitle = p.Video.Title
	} else if p.Room != nil {
		input.VideoTitle = p.Room.Title
	}
	return a.filterEngine().MatchDynamic(input)
}
