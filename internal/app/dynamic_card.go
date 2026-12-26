package app

import (
	"fmt"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type dynamicCard struct {
	like                func(bili.DynamicPost, theme.Palette)
	openTarget          func(bili.LinkTarget)
	style               string
	bindCard            func(*w.Card, tabs.VideoSnapshot) *cardAction
	openUser            func(int64, string, string)
	openDynamicComments func(bili.DynamicPost)
	blockDynamicAuthor  func(int64, string)
	openLightbox        func([]string, int)
}

const dynamicPreviewLines = 6

// Use the actual line breaks at this column width, including explicit newlines.
func dynamicParagraph(text string, p theme.Palette, quoted bool) {
	if text == "" {
		return
	}
	expanded := ui.NewSignal(false)
	body := ui.Text(text).Selectable().Style(theme.Body, s.Width(s.Fill), s.MinWidth(0), s.LineHeight(1.6), s.When(func() bool { return !expanded.Get() }, s.MaxLines(dynamicPreviewLines)))
	if quoted {
		body.Style(s.TextColor(p.TextSecondary))
	}
	cut := body.Truncated()
	ui.Show(func() bool { return expanded.Get() || cut.Get() }, func() {
		label := func() string {
			if expanded.Get() {
				return "收起全文"
			}
			return "展开全文"
		}
		ui.ButtonBase().Label(label).OnClick(func() { expanded.Set(!expanded.Peek()) }).Style(theme.HoverMotion(), s.AlignSelf(s.Start), s.Cursor(s.CursorPointer), s.TextColor(p.AccentText), s.Hover(s.TextColor(p.Accent))).Children(func() {
			ui.Text(label).Style(theme.Caption, s.FontWeight(600))
		})
	})
}

func dynamicMetric(el ui.Element, icon *ui.SVG, label, count string, p theme.Palette) ui.Element {
	if count == "" {
		count = "0"
	}
	return el.Label(label+"  "+count).Tooltip(label).Style(s.Width(0), s.Grow(1), s.MinWidth(0), s.Height(28), s.Gap(6), s.Align(s.Center), s.Justify(s.Center), s.TextColor(p.TextMuted), s.Radius(theme.RadiusSM)).Children(func() {
		ui.Icon(icon).Style(s.Size(15))
		ui.Text(count).Style(theme.Tabular, s.FontSize(12), s.FontWeight(500))
	})
}

func (a *App) feedCard(post post, p theme.Palette, stacked bool) ui.Element {
	view := dynamicCard{
		like:                a.dynamicLikeButton,
		openTarget:          a.openTarget,
		style:               a.dynamicCardStyle(),
		bindCard:            a.bindCard,
		openUser:            a.openUser,
		openDynamicComments: a.openDynamicComments,
		blockDynamicAuthor:  a.blockDynamicAuthor,
		openLightbox:        a.openLightbox,
	}
	return view.render(post, p, stacked)
}

func (a dynamicCard) render(post post, p theme.Palette, stacked bool) ui.Element {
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
	full := s.Of(s.Width(s.Fill), s.MinWidth(0))
	reference := post.referencedVideo()
	var action *cardAction
	if post.video || reference {
		action = a.bindCard(&c, v)
		if post.live != nil {
			action.key += "/" + post.live.ID
		}
	}
	videoLink := func(el ui.Element) ui.Element {
		return el.Group().Label(v.Title).PopoverMenu(action.menu("")).OnClick(func() { action.click(false) }).OnPointer(func(e ui.PointerEvent) {
			if e.Kind == ui.PointerRelease && e.Button == 2 {
				action.click(true)
			}
		}).Style(full, s.Cursor(s.CursorPointer))
	}
	videoDetails := func() {
		ui.Text(v.Title).Style(theme.HoverMotion(), theme.CardTitle, full, s.MaxLines(2), s.GroupHover(s.TextColor(p.AccentText)))
		if c.Views != "" {
			ui.Text(c.Views+" 播放").Style(theme.Caption, theme.Tabular, s.TextColor(p.TextMuted))
		}
	}
	authorHeader := func() {
		ui.Row().Style(full, s.Align(s.Center), s.Gap(8)).Children(func() {
			author := ui.Row()
			if post.live != nil && post.live.AuthorMID > 0 {
				author.PopoverMenu(func(m *ui.Menu) {
					styleMenu(m)
					m.Item("在动态中屏蔽该 UP 主").OnClick(func() { a.blockDynamicAuthor(post.live.AuthorMID, name) })
					m.Item("查看 UP 主空间").OnClick(func() { a.openUser(post.live.AuthorMID, name, face) })
				})
				author.Label("查看 "+name+" 的空间").OnClick(func() { a.openUser(post.live.AuthorMID, name, face) }).Style(theme.HoverMotion(), s.Cursor(s.CursorPointer), s.Hover(s.TextColor(p.AccentText)))
			}
			author.Style(s.Shrink(1), s.MinWidth(0), s.Align(s.Center), s.Gap(8)).Children(func() {
				w.Avatar(p, face, name, 30)
				ui.Text(name).Style(theme.Body, s.FontWeight(600), s.MaxLines(1), s.MinWidth(0))
			})
			if post.video {
				action := "投稿了视频"
				if reference {
					action = "引用了视频"
					if post.live.Type == "forward" {
						action = "转发了视频"
					}
				}
				ui.Text(action).Style(theme.Caption, s.Shrink(0), s.TextColor(p.TextSecondary))
			} else {
				ui.Text("·").Style(theme.Caption, s.TextColor(p.TextMuted))
			}
			ui.Text(post.when).Style(theme.Caption, theme.Tabular, s.Shrink(0), s.TextColor(p.TextMuted))
			ui.Spacer()
			if post.video {
				w.IconButton(w.Plus, "后台新开", func() { action.click(true) }, s.Size(26), s.Shrink(0), s.TextColor(p.TextMuted), s.Hover(s.Background(p.AccentSoft), s.TextColor(p.AccentText)))
			}
		})
	}
	footerBar := func(pad s.Attr) {
		ui.Row().Style(full, pad).Children(func() {
			metric := func(icon *ui.SVG, label, count string, interactive bool) {
				el := ui.Row()
				if interactive {
					el.Role(ui.RoleButton)
					el.OnClick(func() { a.openDynamicComments(*post.live) }).Style(theme.TapMotion(), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.AccentSoft), s.TextColor(p.AccentText)))
				}
				dynamicMetric(el, icon, label, count, p)
			}
			metric(w.Share, "转发", post.shares, false)
			metric(w.MessageSquare, "评论", post.replies, post.live != nil && post.live.CommentOID > 0)
			if post.live != nil && post.live.ID != "" {
				a.like(*post.live, p)
			} else {
				metric(w.ThumbsUp, "点赞", post.likes, false)
			}
		})
	}
	reading := post.live != nil && post.live.Reading.ReadingURL() != ""
	quoteBlock := func() {
		if post.quote == "" && !reference && !reading {
			return
		}
		ui.Column().Style(full, s.Padding(10, 12), s.Gap(8), s.Radius(theme.RadiusSM), s.Background(p.Bg), s.BorderWidth(0, 0, 0, 3), s.BorderColor(p.AccentSoft)).Children(func() {
			if reference && (v.Author != "" || post.source != "") {
				author := v.Author
				if author == "" {
					author = post.source
				}
				link := ui.Row().Style(s.MinWidth(0), s.Align(s.Center), s.Gap(6))
				if v.AuthorMID > 0 {
					link.Label("查看原作者 " + author + " 的空间").Style(s.Cursor(s.CursorPointer)).OnClick(func() { a.openUser(v.AuthorMID, author, post.live.Video.AuthorFace) })
				}
				link.Children(func() {
					ui.Icon(w.Share).Style(s.Size(14), s.TextColor(p.TextMuted))
					ui.Text("@"+author).Style(theme.Caption, s.MaxLines(1), s.MinWidth(0), s.FontWeight(600), s.TextColor(p.AccentText))
				})
			} else if post.source != "" {
				ui.Text(post.source).Style(theme.Caption, full, s.FontWeight(500), s.TextColor(p.AccentText))
			}
			if reading {
				target := post.live.Reading
				ui.ButtonBase().Label("阅读原文").Tooltip("阅读原文").OnClick(func() { a.openTarget(target) }).Style(theme.HoverMotion(), full, s.Cursor(s.CursorPointer), s.Align(s.Center), s.Gap(8), s.TextColor(p.AccentText), s.Hover(s.TextColor(p.Accent))).Children(func() {
					title := post.live.QuoteTitle
					if title == "" {
						title = "阅读原文"
					}
					ui.Text(title).Style(theme.CardTitle, s.Width(0), s.Grow(1), s.MaxLines(3))
					ui.Icon(w.ChevronRight).Style(s.Size(16))
				})
				if text := post.live.QuoteText; text != "" && text != post.live.QuoteTitle {
					dynamicParagraph(text, p, true)
				}
			} else if post.quote != "" {
				dynamicParagraph(post.quote, p, true)
			}
			if reference {
				videoLink(ui.Row()).Style(theme.HoverMotion(), s.Gap(10), s.Align(s.Center), s.Background(p.Surface), s.Radius(theme.RadiusSM), s.Overflow(s.Clip), s.Hover(s.Background(p.SurfaceHover))).Children(func() {
					ui.Box().Style(s.Width(s.Percent(40)), s.MaxWidth(160), s.Shrink(0)).Children(func() { w.CompactCover(c, 0) })
					ui.Column().Style(s.MinWidth(0), s.Grow(1), s.Width(0), s.Gap(5), s.Padding(6, 8, 6, 0)).Children(videoDetails)
				})
			}
		})
	}

	if a.style == "flush" {
		return ui.Column().Style(full, s.Overflow(s.Clip), s.Background(p.Surface), s.Radius(theme.RadiusLG), s.BorderWidth(1), s.BorderColor(p.Hairline), theme.CardShadow).Children(func() {
			// Segment 1: Header + optional caption
			ui.Column().Style(full, s.Padding(12, 16, 10), s.Gap(8)).Children(func() {
				authorHeader()
				dynamicParagraph(post.body, p, false)
			})
			// Segment 2: Full-bleed edge-to-edge video band (no side padding, no inner corner radius)
			if post.video && !reference {
				videoLink(ui.Column()).Style(s.Background(p.Bg), s.BorderWidth(1, 0, 0, 0), s.BorderColor(p.Hairline)).Children(func() {
					w.CoverFlush(c)
					ui.Column().Style(full, s.Padding(10, 16, 11), s.Gap(4)).Children(videoDetails)
				})
			}
			if reading || reference || post.quote != "" || post.imageCount() > 0 {
				ui.Column().Style(full, s.Padding(0, 16, 12), s.Gap(10)).Children(func() {
					quoteBlock()
					a.renderGallery(post)
				})
			}
			// Segment 3: Footer action bar
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.Hairline))
			footerBar(s.Padding(5, 10, 6))
		})
	}

	return ui.Column().Style(full, s.Overflow(s.Clip), s.Padding(14, 16, 10), s.Gap(10), s.Background(p.Surface), s.Radius(theme.RadiusLG), s.BorderWidth(1), s.BorderColor(p.Hairline), theme.CardShadow).Children(func() {
		authorHeader()
		dynamicParagraph(post.body, p, false)
		if post.video && !reference {
			var region ui.Element
			if stacked {
				region = ui.Column()
			} else {
				region = ui.Row()
			}
			videoLink(region).Style(s.Gap(10)).Children(func() {
				if stacked {
					w.Cover(c)
				} else {
					ui.Box().Style(s.Width(176), s.Shrink(0)).Children(func() { w.CompactCover(c, theme.RadiusMD) })
				}
				ui.Column().Style(full, s.Gap(4)).Children(videoDetails)
			})
		}
		quoteBlock()
		a.renderGallery(post)
		ui.Box().Style(s.Height(1), s.Background(p.Hairline))
		footerBar(s.Padding(0))
	})
}

func (a dynamicCard) renderGallery(item post) {
	var open func(int)
	if item.live != nil {
		open = func(i int) { a.openLightbox(item.live.Images, i) }
	}
	w.PhotoGrid(item.imageCount(), false, open, func(i, side int) {
		if item.live != nil {
			w.RemoteImage(item.live.Images[i], side).Label(fmt.Sprintf("动态配图 %d", i+1))
		} else {
			w.GalleryArt(item.gallery[i])
		}
	})
}
