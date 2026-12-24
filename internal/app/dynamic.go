package app

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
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

func avatar(name string, p theme.Palette) {
	initial, _ := utf8.DecodeRuneInString(name)
	if name == "" {
		initial = '影'
	}
	ui.Box().Style(s.Size(38), s.Shrink(0), s.Radius(theme.RadiusPill), s.Align(s.Center), s.Justify(s.Center), s.Background(p.AccentSoft)).Children(func() {
		ui.Text(string(initial)).Style(theme.SectionTitle, s.TextColor(p.AccentText))
	})
}

func (a *App) refreshDynamic() {
	if scroll := a.scroll[tabs.SectionDynamic]; scroll != nil {
		scroll.ScrollTo(0, 0)
	}
	a.reload(tabs.SectionDynamic)
}

func (a *App) dynamicFeed(p theme.Palette, scroll *ui.ScrollState) {
	filter := ui.NewSignal(0)
	centered := s.Of(s.Width(s.Fill), s.MaxWidth(760), s.AlignSelf(s.Center))
	ui.Column().Style(s.Size(s.Fill), s.PaddingTop(theme.PagePadY), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Padding(0, theme.PagePadX), s.Justify(s.Center)).Children(func() {
			ui.Row().Style(centered, s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text("动态").Style(theme.PageTitle, s.PaddingRight(12))
				w.SegmentedAuto(p, filter, []string{"全部", "视频投稿", "图文动态", "专栏转发"}).Label("动态类型").OnChange(func() { scroll.ScrollTo(0, 0) })
				ui.Spacer()
				if a.bili != nil {
					ui.DynamicOn(a.dynamicUnread.Get, func(n int) {
						if n > 0 {
							label := fmt.Sprintf("有 %d 条新动态 · 刷新", n)
							ui.ButtonBase().Label(label).OnClick(a.refreshDynamic).Style(s.Height(28), s.Padding(0, 10), s.Radius(theme.RadiusPill), s.Background(p.AccentSoft), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.TabHoverBg)), s.Align(s.Center)).Children(func() {
								ui.Text(label).Style(theme.Caption, theme.Tabular, s.FontWeight(600), s.TextColor(p.AccentText))
							})
						}
					})
					w.IconButton(w.RefreshCw, "刷新", a.refreshDynamic, s.Size(30), s.TextColor(p.TextSecondary))
				}
				ui.PrimaryButton("").Label("连播动态视频").OnClick(a.startDynamicQueue).Style(s.Padding(7, 12), s.Gap(6), s.Radius(theme.RadiusSM), s.Background(p.Accent), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.AccentHover))).Children(func() {
					ui.Icon(w.Play).Style(s.Size(16), s.TextColor(p.OnAccent))
					ui.Text("连播动态视频").Style(theme.Body, s.FontWeight(600), s.TextColor(p.OnAccent))
				})
			})
		})
		ui.ScrollView().TrackScroll(scroll).Style(s.Size(s.Fill), s.Padding(10, theme.PagePadX, 24)).Children(func() {
			ui.Column().Style(centered, s.Gap(theme.CardGap)).Children(func() {
				ui.DynamicOn(filter.Get, func(i int) {
					if a.bili != nil {
						ui.DynamicOn(a.feeds[tabs.SectionDynamic].state.Get, func(d *feedData) { a.dynamicPosts(p, d, i) })
						return
					}
					for _, post := range posts {
						kind := 2
						if post.video {
							kind = 1
						} else if post.quote != "" {
							kind = 3
						}
						if i == 0 || i == kind {
							a.feedCard(post, p)
						}
					}
				})
			})
		})
	})
}

func (a *App) feedCard(post post, p theme.Palette) {
	var v tabs.VideoSnapshot
	var name, face string
	var c w.Card
	if live := post.live; live != nil {
		name, face = live.Author, live.AuthorFace
		if live.Video != nil {
			v = snapshot(*live.Video)
			c = liveCard(*live.Video)
		}
	} else {
		v = catalog[post.film].snapshot()
		name = v.Author
		c = card(v)
	}
	ui.Column().Style(s.Width(s.Fill), s.Padding(20, 22), s.Gap(14), s.Background(p.Surface), s.Radius(theme.RadiusLG), s.BorderWidth(1), s.BorderColor(p.Hairline), theme.CardShadow).Children(func() {
		author := ui.Row()
		if post.live != nil && post.live.AuthorMID > 0 {
			author.Label("查看 "+name+" 的空间").OnClick(func() { a.openUser(post.live.AuthorMID, name, face) }).Style(s.Cursor(s.CursorPointer), s.Hover(s.TextColor(p.AccentText)))
		}
		author.Style(s.Gap(10)).Children(func() {
			if face != "" {
				ui.Box().Style(s.Size(38), s.Shrink(0), s.Overflow(s.Clip), s.Radius(theme.RadiusPill)).Children(func() { w.RemoteImage(face, 96) })
			} else {
				avatar(name, p)
			}
			ui.Column().Style(s.Gap(3)).Children(func() {
				ui.Text(name).Style(theme.CardTitle)
				ui.Text(post.when).Style(theme.Caption, theme.Tabular)
			})
		})
		if post.body != "" {
			ui.Text(post.body).Style(theme.Body, s.LineHeight(1.65))
		}
		inset := s.Of(s.Background(p.Bg), s.Radius(theme.RadiusMD), s.Padding(12), s.Gap(8))
		if post.video {
			ui.Row().PopoverMenu(a.videoCardMenu(v)).Style(inset, s.Gap(14)).Children(func() {
				ui.Row().Group().Label(v.Title).OnClick(func() { a.openPreferred(v) }).OnPointer(func(e ui.PointerEvent) {
					if e.Kind == ui.PointerRelease && e.Button == 2 {
						a.open(v, false)
					}
				}).Style(s.Width(s.Fill), s.Gap(16), s.Cursor(s.CursorPointer)).Children(func() {
					ui.Box().Style(s.Width(192), s.Shrink(0)).Children(func() { w.Cover(c) })
					ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
						ui.Text(v.Title).Style(theme.CardTitle, s.GroupHover(s.TextColor(p.AccentText)))
						ui.Text(c.Views+" 播放").Style(theme.Caption, theme.Tabular)
					})
				})
				w.IconButton(w.Plus, "后台新开", func() { a.open(v, false) }, s.TextColor(p.TextMuted), s.Radius(theme.RadiusPill), s.Hover(s.Background(p.AccentSoft), s.TextColor(p.AccentText)))
			})
		}
		if post.quote != "" {
			ui.Column().Style(inset, s.Padding(16), s.BorderWidth(1), s.BorderColor(p.Hairline)).Children(func() {
				ui.Text(post.source).Style(theme.Caption, s.FontWeight(500), s.TextColor(p.AccentText))
				ui.Text(post.quote).Style(theme.Body, s.TextColor(p.TextSecondary), s.LineHeight(1.55))
			})
		}
		if post.live != nil && len(post.live.Images) > 0 {
			ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(min(3, len(post.live.Images)), s.Fr(1))), s.Gap(8)).Children(func() {
				for _, url := range post.live.Images {
					ui.Box().Style(s.Width(s.Fill), s.AspectRatio(1), s.Radius(theme.RadiusMD), s.Overflow(s.Clip)).Children(func() { w.RemoteImage(url, 720).Style(s.Position(s.Absolute), s.Insets(0)) })
				}
			})
		}
		if len(post.gallery) > 0 {
			ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(len(post.gallery), s.Fr(1))), s.Gap(8)).Children(func() {
				for _, art := range post.gallery {
					w.Cover(w.Card{Art: art})
				}
			})
		}
		ui.Box().Style(s.Height(1), s.Background(p.Hairline))
		ui.Row().Children(func() {
			for _, label := range []string{"转发  " + post.shares, "评论  " + post.replies, "点赞  " + post.likes} {
				ui.Text(label).Style(theme.Caption, theme.Tabular, s.FontWeight(500), s.Width(s.Fill), s.TextAlign(s.Center))
			}
		})
	})
}

func (a *App) dynamicPosts(p theme.Palette, d *feedData, filter int) {
	shown := 0
	if d != nil {
		for i := range d.posts {
			v := &d.posts[i]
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
			shown++
			a.feedCard(post{live: v, when: v.TimeLabel, body: v.Text, video: v.Video != nil, source: v.QuoteSource, quote: strings.TrimSpace(v.QuoteTitle + "\n" + v.QuoteText), shares: countLabel(v.Shares), replies: countLabel(v.Comments), likes: countLabel(v.Likes)}, p)
		}
	}
	load := func() { a.loadFeed(tabs.SectionDynamic, 0, true) }
	switch {
	case d == nil || d.loading:
		for range 3 {
			w.FeedCardSkeleton(p)
		}
	case d.errText != "" && !d.more:
		actionCard(p, w.Dynamic, "动态加载失败", d.errText, "重试", func() { a.reload(tabs.SectionDynamic) })
	default:
		if shown == 0 {
			ui.Text("暂无此类动态").Style(theme.Body, s.TextColor(p.TextMuted))
		}
		pageFooter(p, d, load)
	}
}
