package app

import (
	"fmt"

	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const dynamicPreviewLines = 6

// Use the actual line breaks at this column width, including explicit newlines.
func dynamicParagraph(text string, p theme.Palette, quoted bool) {
	if text == "" {
		return
	}
	expanded := ui.NewSignal(false)
	body := w.CopyableText(text, nil).Style(theme.Body, s.Width(s.Fill), s.MinWidth(0), s.LineHeight(1.6), s.When(func() bool { return !expanded.Get() }, s.MaxLines(dynamicPreviewLines)))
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
		ui.ButtonBase().Label(label).OnClick(func() { expanded.Set(!expanded.Peek()) }).Style(theme.HoverMotion(), s.AlignSelf(s.Start), s.Cursor(s.CursorPointer), s.TextColor(p.AccentText), s.Hover(s.Background(p.AccentSoft))).Children(func() {
			ui.Text(label).Style(theme.Caption, s.FontWeight(600))
		})
	})
}

func dynamicMetric(p theme.Palette, icon *ui.SVG, label, count string, click func()) ui.Element {
	var el ui.Element
	if click == nil {
		el = ui.Row()
	} else {
		el = ui.ButtonBase().OnClick(click).Style(theme.TapMotion(), s.Cursor(s.CursorPointer),
			s.Hover(s.Background(p.AccentSoft), s.TextColor(p.AccentText)))
	}
	if count == "" {
		count = "0"
	}
	return el.Label(label+"  "+count).Tooltip(label).Style(s.Width(0), s.Grow(1), s.MinWidth(0), s.Height(28), s.Gap(6), s.Align(s.Center), s.Justify(s.Center), s.TextColor(p.TextMuted), s.Radius(theme.RadiusSM)).Children(func() {
		ui.Icon(icon).Style(s.Size(15))
		ui.Text(count).Style(theme.Tabular, s.FontSize(12), s.FontWeight(500))
	})
}

func (a *App) feedCard(post post, p theme.Palette, stacked, inset bool) ui.Element {
	name, face := post.Author, post.AuthorFace
	room := post.Room
	roomLink := func(flush bool) {
		w.ContextMenu(a.roomLink(*room, p, flush), a.roomMenu(*room))
	}
	var v media.Video
	var c w.Card
	var action *cardAction
	if post.Video != nil {
		v = snapshot(*post.Video)
		c = a.videoItemCard(*post.Video)
		action = a.bindCard(&c, v)
		c.Preview = a.coverPreview(v, true, action)
		action.key += "/" + post.ID
	}
	full := s.Of(s.Width(s.Fill), s.MinWidth(0))
	reference := post.referencedVideo()
	forwardedRoom := room != nil && post.Type == "forward"
	videoLink := func(el ui.Element) ui.Element {
		return w.ContextMenu(el.Group().Role(ui.RoleButton).Focusable().Label(v.Title).OnHover(action.hover), action.menu("")).OnClick(func() { action.click(false) }).OnPointer(func(e ui.PointerEvent) {
			if e.Kind == ui.PointerRelease && e.Button == 2 {
				action.click(true)
			}
		}).Style(full, s.Cursor(s.CursorPointer))
	}
	videoDetails := func() {
		ui.Text(v.Title).TooltipTruncated().Style(theme.HoverMotion(), theme.CardTitle, full, s.MaxLines(2), s.GroupHover(s.TextColor(p.AccentText)))
		if c.Views != "" {
			ui.Text(c.Views+" 播放").Style(theme.Caption, theme.Tabular, s.TextColor(p.TextMuted))
		}
	}
	authorHeader := func() {
		ui.Row().Style(full, s.Align(s.Center), s.Gap(8)).Children(func() {
			author := ui.Row()
			if post.AuthorMID > 0 {
				w.ContextMenu(author, func(m *w.Menu) {
					m.Item("查看 UP 主空间").OnClick(func() { a.openUser(post.AuthorMID, name, face) })
					m.Separator()
					m.Danger("在动态中屏蔽该 UP 主").OnClick(func() { a.blockDynamicAuthor(post.AuthorMID, name) })
				})
				author.Role(ui.RoleButton).Focusable().Label("查看 "+name+" 的空间").OnClick(func() { a.openUser(post.AuthorMID, name, face) }).Style(theme.HoverMotion(), s.Cursor(s.CursorPointer), s.Hover(s.TextColor(p.AccentText)))
			}
			author.Style(s.Shrink(1), s.MinWidth(0), s.Align(s.Center), s.Gap(8)).Children(func() {
				w.Avatar(p, face, name, 30)
				ui.Text(name).Style(theme.Body, s.FontWeight(600), s.MaxLines(1), s.MinWidth(0))
			})
			if post.Video != nil {
				action := "投稿了视频"
				if reference {
					action = "引用了视频"
					if post.Type == "forward" {
						action = "转发了视频"
					}
				}
				ui.Text(action).Style(theme.Caption, s.Shrink(0), s.TextColor(p.TextSecondary))
			} else if forwardedRoom {
				ui.Text("转发了直播间").Style(theme.Caption, s.Shrink(0), s.TextColor(p.TextSecondary))
			} else if post.TimeLabel != "" {
				ui.Text("·").Style(theme.Caption, s.TextColor(p.TextMuted))
			}
			if post.TimeLabel != "" {
				ui.Text(post.TimeLabel).Style(theme.Caption, theme.Tabular, s.Shrink(0), s.TextColor(p.TextMuted))
			}
			ui.Spacer()
			if post.Video != nil {
				ui.DynamicOn(func() bool { return a.cfg.Get().Navigation.ClickOpensInBackground }, func(bg bool) {
					icon, label, click := alternateVideoAction(bg, action.open)
					w.IconButton(icon, label, click, s.Size(26), s.Shrink(0), s.TextColor(p.TextMuted), s.Hover(s.Background(p.AccentSoft), s.TextColor(p.AccentText)))
				})
			}
		})
	}
	link := "https://t.bilibili.com/" + post.ID
	copyLink := func() {
		mygo.Clipboard.WriteText(link)
		a.toast("已复制动态链接")
	}
	panel := ui.Column()
	if post.ID != "" {
		w.ContextMenu(panel, func(m *w.Menu) {
			if post.CommentOID > 0 {
				m.Item("查看评论").OnClick(func() { a.openDynamicComments(*post.DynamicPost) })
			}
			m.Item("复制动态链接").OnClick(copyLink)
			m.Item("在浏览器中打开").OnClick(func() { a.openInBrowser(link) })
		})
	}
	footerBar := func(pad s.Attr) {
		ui.Row().Style(full, pad).Children(func() {
			if post.ID != "" {
				dynamicMetric(p, w.Share, "复制动态链接", countLabel(post.Shares), copyLink)
			} else {
				dynamicMetric(p, w.Share, "转发", countLabel(post.Shares), nil)
			}
			var comments func()
			if post.CommentOID > 0 {
				comments = func() { a.openDynamicComments(*post.DynamicPost) }
			}
			dynamicMetric(p, w.MessageSquare, "评论", countLabel(post.Comments), comments)
			if post.ID != "" {
				a.dynamicLikeButton(*post.DynamicPost, p)
			} else {
				dynamicMetric(p, w.ThumbsUp, "点赞", countLabel(post.Likes), nil)
			}
		})
	}
	reading := post.Reading.ReadingURL() != ""
	hasQuote := post.quote != "" || reference || reading || forwardedRoom
	quoteBlock := func() {
		if !hasQuote {
			return
		}
		ui.Column().Style(full, s.Padding(10, 12), s.Gap(8), s.Radius(theme.RadiusSM), s.Background(p.Bg), s.BorderWidth(0, 0, 0, 3), s.BorderColor(p.AccentSoft)).Children(func() {
			if reference && (v.Author != "" || post.QuoteSource != "") {
				author := v.Author
				if author == "" {
					author = post.QuoteSource
				}
				link := ui.Row().Style(s.MinWidth(0), s.Align(s.Center), s.Gap(6))
				if v.AuthorMID > 0 {
					link.Label("查看原作者 " + author + " 的空间").Style(s.Cursor(s.CursorPointer)).OnClick(func() { a.openUser(v.AuthorMID, author, post.Video.AuthorFace) })
				}
				link.Children(func() {
					ui.Icon(w.Share).Style(s.Size(14), s.TextColor(p.TextMuted))
					ui.Text("@"+author).Style(theme.Caption, s.MaxLines(1), s.MinWidth(0), s.FontWeight(600), s.TextColor(p.AccentText))
				})
			} else if post.QuoteSource != "" {
				ui.Text(post.QuoteSource).Style(theme.Caption, full, s.FontWeight(500), s.TextColor(p.AccentText))
			}
			if reading {
				target := post.Reading
				ui.ButtonBase().Label("阅读原文").OnClick(func() { a.openTarget(target) }).Style(theme.HoverMotion(), full, s.Cursor(s.CursorPointer), s.Align(s.Center), s.Gap(8), s.TextColor(p.AccentText), s.Hover(s.Background(p.AccentSoft))).Children(func() {
					title := post.QuoteTitle
					if title == "" {
						title = "阅读原文"
					}
					ui.Text(title).TooltipTruncated().Style(theme.CardTitle, s.Width(0), s.Grow(1), s.MaxLines(3))
					ui.Icon(w.ChevronRight).Style(s.Size(16))
				})
				if text := post.QuoteText; text != "" && text != post.QuoteTitle {
					dynamicParagraph(text, p, true)
				}
			} else if post.quote != "" {
				dynamicParagraph(post.quote, p, true)
			}
			if forwardedRoom {
				roomLink(false)
			} else if reference {
				videoLink(ui.Row()).Style(theme.HoverMotion(), s.Gap(10), s.Align(s.Center), s.Background(p.Surface), s.Radius(theme.RadiusSM), s.Overflow(s.Clip), s.Hover(s.Background(p.SurfaceHover))).Children(func() {
					ui.Box().Style(s.Width(s.Percent(40)), s.MaxWidth(160), s.Shrink(0)).Children(func() { w.CompactCover(c, 0) })
					ui.Column().Style(s.MinWidth(0), s.Grow(1), s.Width(0), s.Gap(5), s.Padding(6, 8, 6, 0)).Children(videoDetails)
				})
			}
		})
	}

	if !inset {
		return panel.Style(full, s.Overflow(s.Clip), s.Background(p.Surface), s.Radius(theme.RadiusLG), s.BorderWidth(1), s.BorderColor(p.Hairline), theme.CardShadow).Children(func() {
			// Segment 1: Header + optional caption
			ui.Column().Style(full, s.Padding(12, 16, 10), s.Gap(8)).Children(func() {
				authorHeader()
				dynamicParagraph(post.Text, p, false)
			})
			// Segment 2: Full-bleed media or a quoted post.
			if room != nil && !forwardedRoom {
				roomLink(true)
			} else if post.Video != nil && !reference {
				videoLink(ui.Column()).Style(s.Background(p.Bg), s.BorderWidth(1, 0, 0, 0), s.BorderColor(p.Hairline)).Children(func() {
					w.CoverFlush(c)
					ui.Column().Style(full, s.Padding(10, 16, 11), s.Gap(4)).Children(videoDetails)
				})
			}
			if hasQuote || len(post.Images) > 0 {
				ui.Column().Style(full, s.Padding(0, 16, 12), s.Gap(10)).Children(func() {
					quoteBlock()
					a.renderGallery(post.Images)
				})
			}
			// Segment 3: Footer action bar
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.Hairline))
			footerBar(s.Padding(5, 10, 6))
		})
	}

	return panel.Style(full, s.Overflow(s.Clip), s.Padding(14, 16, 10), s.Gap(10), s.Background(p.Surface), s.Radius(theme.RadiusLG), s.BorderWidth(1), s.BorderColor(p.Hairline), theme.CardShadow).Children(func() {
		authorHeader()
		dynamicParagraph(post.Text, p, false)
		if room != nil && !forwardedRoom {
			roomLink(false)
		} else if post.Video != nil && !reference {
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
		a.renderGallery(post.Images)
		ui.Box().Style(s.Height(1), s.Background(p.Hairline))
		footerBar(s.Padding(0))
	})
}

func (a *App) renderGallery(images []string) {
	w.PhotoGrid(len(images), false, func(i int) { a.openLightbox(images, i) }, func(i, side int) {
		w.RemoteImage(images[i], side).Label(fmt.Sprintf("动态配图 %d", i+1))
	})
}
