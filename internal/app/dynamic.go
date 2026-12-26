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
	live                   *bili.DynamicPost
	film                   int // catalog entry for the creator and optional video
	when, body             string
	video                  bool
	gallery                []int
	quote, source          string
	shares, replies, likes string
}

var posts = []post{
	{film: 0, when: "12 分钟前", body: "第三天早上，云终于散了。等日出的四十分钟里没人说话，山尖变金色的时候，身后突然有人小声说了句「值了」。这句也留在了片子里。", video: true, shares: "328", replies: "642", likes: "1.8万"},
	{film: 2, when: "38 分钟前", body: "末班车的三张色彩草稿，从傍晚一直画到入夜。\n本来只打算用第二张，后来干脆让天空跟着车窗慢慢变色了。你们最喜欢哪一张？", gallery: []int{4, 6, 7}, shares: "96", replies: "183", likes: "4621"},
	{film: 24, when: "1 小时前", body: "这篇把我上期没讲清楚的机位问题画出来了，尤其推荐看最后那组对照图。", source: "镜头里的光 · 摄影笔记", quote: "为什么退后几步，远山就变大了？｜用同一条街上的三个机位，拆解焦距、距离和透视的关系。", shares: "213", replies: "48", likes: "1206"},
	{film: 1, when: "2 小时前", body: "今晚的电台推迟到九点半，乐手们还在路上。想听的曲子可以先留在评论里，我们从留言里抽三首现场即兴。", shares: "17", replies: "263", likes: "857"},
	{film: 7, when: "3 小时前", body: "从第一张分镜到今天，刚好一年零三个月。谢谢陪我们熬过无数个通宵的朋友，毕业快乐！", video: true, shares: "1240", replies: "803", likes: "2.6万"},
	{film: 12, when: "昨天 21:06", body: "周末写生回来，给云上的小镇补了两个场景。\n一张是清晨的雪山，一张是暴雨来临前的山谷。", gallery: []int{0, 12}, shares: "61", replies: "92", likes: "3072"},
	{film: 11, when: "昨天 18:30", body: "周末准备去山里拍星星的朋友，可以先收藏这份清单。", source: "野外相簿 · 观星指南", quote: "第一次拍银河要带什么？从查询月相、寻找暗空到给镜头防露，附一份可以直接打印的装备表。", shares: "362", replies: "76", likes: "2193"},
	{film: 5, when: "昨天 15:20", body: "拆到一半才发现，底板上还贴着一张手写的维修记录，最后一行是 1987 年。今天在下面续了一行。", video: true, shares: "82", replies: "174", likes: "5089"},
	{film: 17, when: "昨天 13:04", body: "在渡口等船的时候，录下了这首吉他小曲。", video: true, shares: "67", replies: "92", likes: "2310"},
	{film: 1, when: "昨天 10:16", body: "上周的午夜电台现场，完整录音来了。", video: true, shares: "125", replies: "367", likes: "8200"},
	{film: 16, when: "前天 17:45", body: "雪停了，带大家一起滑完今天的最后一趟。", video: true, shares: "52", replies: "86", likes: "1792"},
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
	if filter == nil {
		filter = ui.NewSignal(0)
	}
	page := ui.Column().Style(s.Size(s.Fill), s.PaddingTop(theme.PagePadY), s.Gap(10))
	size := page.Size()
	cols := func() int { return a.dynamicColumns(size.Get().Width - 2*theme.PagePadX) }
	centered := s.Of(s.Width(s.Fill), s.MaxWidth(func() float32 {
		if cols() == 3 {
			return a.effectiveContentWidth(size.Get().Width)
		}
		return a.effectiveContentWidth([...]float32{740, 1180}[cols()-1])
	}), s.AlignSelf(s.Center))
	var reading *dynamicReading
	if a.bili != nil {
		reading = a.trackDynamicReading(scroll, filter)
	}
	page.Children(func() {
		ui.Row().Style(s.Padding(0, theme.PagePadX), s.Justify(s.Center)).Children(func() {
			compact := func() bool { return size.Get().Width < 660 }
			ui.Row().Style(centered, s.Align(s.Center), s.Gap(8), s.When(compact, s.Gap(4))).Children(func() {
				ui.Text("动态").Style(theme.PageTitle, s.NoShrink(true), s.AlignSelf(s.Baseline), s.When(func() bool { return size.Get().Width >= 630 }, s.PaddingRight(12)))
				types := w.SegmentedAuto(p, filter, []string{"全部", "视频投稿", "图文动态", "专栏转发"})
				types.Style(s.AlignSelf(s.Baseline))
				types.Label("动态类型").OnChange(func() {
					a.rememberDynamic()
					a.tabs.BrowseScroll[tabs.SectionDynamic] = 0
					scroll.ScrollTo(0, 0)
				})
				ui.Spacer()
				if a.bili != nil {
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
				}
				a.topButton(p, scroll)
				if reading != nil {
					reading.button(p)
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
				}
				ui.PrimaryButton("").Label("连播动态视频").OnClick(a.startDynamicQueue).Style(theme.TapMotion(), s.Padding(7, 12), s.Gap(6), s.Radius(theme.RadiusSM), s.Background(p.Accent), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.AccentHover))).Children(func() {
					ui.Icon(w.Play).Style(s.Size(16), s.TextColor(p.OnAccent))
					ui.Show(func() bool { return size.Get().Width >= 750 }, func() { ui.Text("连播动态视频").Style(theme.Body, s.FontWeight(600), s.TextColor(p.OnAccent)) })
				})
			})
		})
		if a.bili != nil && a.auth.Peek().IsSignedIn() {
			a.followFilters(p)
		}
		viewport := w.TrackFeed(ui.ScrollView(), scroll).Style(s.Size(s.Fill), s.Padding(10, theme.PagePadX, 24))
		if reading != nil {
			reading.viewport = viewport
		}
		viewport.Children(func() {
			ui.Column().Style(centered, s.Gap(theme.CardGap)).Children(func() {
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
					style := ui.NewMemo(func() string {
						if a.cfg == nil {
							return ""
						}
						return a.cfg.Get().Appearance.DynamicCardStyle
					})
					ui.Dynamic(func() {
						_ = style.Get()
						i := filter.Get()
						if a.bili != nil {
							a.dynamicPostGrid(p, a.feeds[tabs.SectionDynamic].state.Get, i, n, reading)
							return
						}
						var items []post
						for _, post := range posts {
							if a.blockedSamplePost(post) {
								continue
							}
							kind := 2
							if post.video {
								kind = 1
							} else if post.quote != "" {
								kind = 3
							}
							if i == 0 || i == kind {
								items = append(items, post)
							}
						}
						a.waterfall(p, items, n)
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

func (item post) imageCount() int {
	if item.live != nil {
		return len(item.live.Images)
	}
	return len(item.gallery)
}

func (item post) referencedVideo() bool {
	return item.video && item.live != nil && item.live.Type != "" && item.live.Type != "video"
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
	if item.body != "" {
		h += 10 + 22*lines(item.body)
	}
	if item.referencedVideo() {
		h += 10 + 22 + 78 + 16
		if item.quote != "" {
			h += 8 + 21*lines(item.quote)
		}
	} else if item.video {
		titleLines := 1
		if item.live != nil && item.live.Video != nil {
			titleLines = min(2, lines(item.live.Video.Title))
		}
		h += 10 + 390*9/16 + 10 + titleLines*21 + 4 + 16
	}
	if item.quote != "" && !item.referencedVideo() {
		h += 10 + 16 + 21*lines(item.quote)
		if item.source != "" {
			h += 20
		}
	}
	if n := min(item.imageCount(), 9); n == 1 {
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

func (a *App) waterfall(p theme.Palette, items []post, cols int) {
	if len(items) == 0 {
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(theme.CardGap)).Children(func() {
		for _, column := range distributeWaterfall(items, cols) {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Width(s.Fill), s.Gap(theme.CardGap)).Children(func() {
				for _, item := range column {
					a.feedCard(item, p, cols > 1)
				}
			})
		}
	})
}

func (a *App) dynamicCardStyle() string {
	if a != nil && a.cfg != nil && a.cfg.Peek().Appearance.DynamicCardStyle == "inset" {
		return "inset"
	}
	return "flush"
}

func (a *App) dynamicPosts(p theme.Palette, d *feedData, filter, cols int) {
	a.dynamicPostGrid(p, func() *feedData { return d }, filter, cols, nil)
}

func (a *App) filteredPosts(d *feedData, filter int) []post {
	var items []post
	if d != nil {
		for i := range d.posts {
			v := &d.posts[i]
			if a.blockedDynamic(*v) {
				continue
			}
			kind := 2
			switch v.Type {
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
			items = append(items, post{live: v, when: v.TimeLabel, body: v.Text, video: v.Video != nil, source: v.QuoteSource, quote: quote, shares: countLabel(v.Shares), replies: countLabel(v.Comments), likes: countLabel(v.Likes)})
		}
	}
	return items
}

func (a *App) dynamicPostGrid(p theme.Palette, get func() *feedData, filter, cols int, reading *dynamicReading) {
	// Split in feed order before balancing columns. The saved post always
	// starts the left column of the second waterfall, even after a resize.
	type layout struct {
		above, below [][]post
		atTop        bool
		first        string
	}
	grid := ui.NewMemoFunc(func() layout {
		items := a.filteredPosts(get(), filter)
		cut := len(items)
		var result layout
		if reading != nil && len(items) > 0 {
			result.first = items[0].live.ID
			if id := reading.anchor.Get(); id != "" {
				for i, item := range items {
					if item.live.ID == id {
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
			result.above = distributeWaterfall(items[:cut], cols)
		}
		if cut < len(items) {
			result.below = distributeWaterfall(items[cut:], cols)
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
					}, func(item post) string { return item.live.ID }, func(item post) {
						card := a.feedCard(item, p, cols > 1)
						if reading != nil {
							reading.trackCard(item.live.ID, card)
						}
					})
				})
			}
		})
	}
	ui.Show(func() bool { return grid.Get().above != nil }, func() {
		section(func() [][]post { return grid.Get().above })
	})
	if reading != nil {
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
	}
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
			if g := grid.Get(); g.above == nil && g.below == nil {
				ui.Text("暂无此类动态").Style(theme.Body, s.TextColor(p.TextMuted))
			}
			pageFooter(p, d, load)
		}
	})
}

func (a *App) blockedDynamic(p bili.DynamicPost) bool {
	input := contentfilter.DynamicInput{Author: p.Author, AuthorMID: p.AuthorMID, Text: p.Text, QuoteTitle: p.QuoteTitle, QuoteText: p.QuoteText, IsForward: p.Type == "DYNAMIC_TYPE_FORWARD" || p.Type == "forward" || p.QuoteText != "", IsImagesOnly: p.Video == nil && len(p.Images) > 0 && p.QuoteText == ""}
	if p.Video != nil {
		input.VideoTitle = p.Video.Title
	}
	return a.filterEngine().MatchDynamic(input)
}

func (a *App) blockedSamplePost(item post) bool {
	v := catalog[item.film].snapshot()
	input := contentfilter.DynamicInput{Text: item.body, QuoteText: item.quote, Author: v.Author, IsForward: item.quote != "", IsImagesOnly: len(item.gallery) > 0}
	if item.video {
		input.VideoTitle = v.Title
	}
	return a.filterEngine().MatchDynamic(input)
}
