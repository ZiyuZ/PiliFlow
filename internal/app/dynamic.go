package app

import (
	"unicode/utf8"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type post struct {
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

func (a *App) dynamicFeed(p theme.Palette, scroll *ui.ScrollState) {
	filter := ui.NewSignal(0)
	centered := s.Of(s.Width(s.Fill), s.MaxWidth(760), s.AlignSelf(s.Center))
	ui.Column().Style(s.Size(s.Fill), s.PaddingTop(theme.PagePadY), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Padding(0, theme.PagePadX), s.Justify(s.Center)).Children(func() {
			ui.Row().Style(centered, s.Gap(10)).Children(func() {
				ui.Text("动态").Style(theme.PageTitle, s.PaddingRight(12))
				for i, label := range []string{"全部", "视频投稿", "图文动态", "专栏转发"} {
					active := func() bool { return filter.Get() == i }
					ui.Text(label).Label(label).OnClick(func() { filter.Set(i); scroll.ScrollTo(0, 0) }).Style(theme.Body, s.FontWeight(500), s.Padding(7, 14), s.Cursor(s.CursorPointer), s.Radius(theme.RadiusSM), s.Background(p.Surface), s.TextColor(p.TextSecondary), s.Hover(s.Background(p.SurfaceActive)), s.When(active, s.Background(p.Text), s.TextColor(p.Bg)), ui.Animate(ui.Untrack(theme.TransitionHover)))
				}
				ui.Spacer()
				ui.Row().Label("连播动态视频").OnClick(a.startDynamicQueue).Style(s.Padding(7, 12), s.Gap(6), s.Radius(theme.RadiusSM), s.Background(p.Accent), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.AccentHover))).Children(func() {
					ui.Icon(w.Play).Style(s.Size(16), s.TextColor(p.OnAccent))
					ui.Text("连播动态视频").Style(theme.Body, s.FontWeight(600), s.TextColor(p.OnAccent))
				})
			})
		})
		ui.ScrollView().TrackScroll(scroll).Style(s.Size(s.Fill), s.Padding(10, theme.PagePadX, 24)).Children(func() {
			ui.Column().Style(centered, s.Gap(theme.CardGap)).Children(func() {
				ui.DynamicOn(filter.Get, func(i int) {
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
	v := catalog[post.film].snapshot()
	ui.Column().Style(s.Width(s.Fill), s.Padding(20, 22), s.Gap(14), s.Background(p.Surface), s.Radius(theme.RadiusLG), s.BorderWidth(1), s.BorderColor(p.Hairline), theme.CardShadow).Children(func() {
		ui.Row().Style(s.Gap(10)).Children(func() {
			avatar(v.Author, p)
			ui.Column().Style(s.Gap(3)).Children(func() {
				ui.Text(v.Author).Style(theme.CardTitle)
				ui.Text(post.when).Style(theme.Caption, theme.Tabular)
			})
		})
		ui.Text(post.body).Style(theme.Body, s.LineHeight(1.65))
		inset := s.Of(s.Background(p.Bg), s.Radius(theme.RadiusMD), s.Padding(12), s.Gap(8))
		switch {
		case post.video:
			c := card(v)
			ui.Row().Style(inset, s.Gap(14)).Children(func() {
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
		case post.quote != "":
			ui.Column().Style(inset, s.Padding(16), s.BorderWidth(1), s.BorderColor(p.Hairline)).Children(func() {
				ui.Text(post.source).Style(theme.Caption, s.FontWeight(500), s.TextColor(p.AccentText))
				ui.Text(post.quote).Style(theme.Body, s.TextColor(p.TextSecondary), s.LineHeight(1.55))
			})
		case len(post.gallery) > 0:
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
