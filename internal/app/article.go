package app

import (
	"context"
	"fmt"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/netimage"
)

func (a *App) articleDialog(p theme.Palette) {
	open := ui.NewSignal(a.article.Peek().ReadingURL() != "")
	ui.Watch(a.article.Get, func(t, _ bili.LinkTarget) { open.Set(t.ReadingURL() != "") })
	ui.Watch(open.Get, func(on, _ bool) {
		if !on {
			a.article.Set(bili.LinkTarget{})
		}
	})
	ui.DialogBase(open, func(back, panel ui.Element) {
		back.Style(s.Background(p.Bg))
		panel.Label("专栏阅读").Style(theme.FadeMotion(), s.Size(s.Fill), s.Background(p.Bg), s.TextColor(p.Text)).Children(func() {
			ui.DynamicOn(a.article.Get, func(t bili.LinkTarget) {
				if t.ReadingURL() != "" {
					a.reader(p, t, func() { open.Set(false) })
				}
			})
		})
	})
}

func (a *App) reader(p theme.Palette, t bili.LinkTarget, closeReader func()) {
	article := ui.NewSignal((*bili.Article)(nil))
	problem := ui.NewSignal("")
	font := func() float32 { return float32(a.cfg.Get().Appearance.ArticleFontSize) }
	adjust := func(delta int) func() {
		return func() {
			a.change(func(c *store.Config) {
				c.Appearance.ArticleFontSize = max(14, min(26, c.Appearance.ArticleFontSize+delta))
			})
		}
	}
	scroll := ui.NewScrollState()
	var stop context.CancelFunc
	ui.OnCleanup(func() {
		if stop != nil {
			stop()
		}
	})
	load := func() {
		if stop != nil {
			stop()
		}
		client := a.bili
		if client == nil {
			problem.Set("暂时无法连接哔哩哔哩")
			return
		}
		ctx, cancel := context.WithCancel(a.session)
		stop = cancel
		problem.Set("")
		fetchPlayback(a, ctx, func(ctx context.Context) (bili.Article, error) { return client.FetchArticle(ctx, t) }, func(r bili.Article, err error) {
			defer cancel()
			if a.article.Peek() != t {
				return
			}
			if err != nil {
				problem.Set(friendlyError(err))
				return
			}
			article.Set(&r)
		})
	}
	ui.OnCleanup(ui.Current().After(0, load))
	web := func() {
		if err := mygo.Shell.OpenExternal(t.ReadingURL()); err != nil {
			a.toast("无法打开浏览器")
		}
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(48), s.NoShrink(true), s.Align(s.Center), s.Gap(6), s.PaddingLeft(12), s.Background(p.Surface)).Children(func() {
		w.IconButton(w.ChevronLeft, "退出阅读", closeReader)
		ui.Text("专栏阅读").Style(theme.Body, s.FontWeight(600))
		ui.Spacer().DragWindow().Style(s.Height(s.Fill))
		a.topButton(p, scroll)
		w.IconButton(w.Minus, "减小字号", adjust(-1), s.Size(28))
		ui.Text(func() string { return fmt.Sprintf("%.0f", font()) }).Style(theme.Caption, theme.Tabular, s.TextColor(p.TextSecondary))
		w.IconButton(w.Plus, "增大字号", adjust(1), s.Size(28))
		w.IconButton(w.ExternalLink, "在浏览器中查看原文", web, s.Margin(0, 12, 0, 4))
		a.windowButtons(p)
	})
	ui.Box().Style(s.Width(s.Fill), s.Height(2), s.NoShrink(true), s.Background(p.Hairline)).Children(func() {
		ui.Box().Style(s.Height(2), s.Width(func() s.Length { return s.Percent(100 * scroll.Y() / max(1, scroll.MaxY())) }), s.Background(p.Accent))
	})
	ui.DynamicOn(article.Get, func(doc *bili.Article) {
		if doc == nil {
			ui.Column().Style(s.Size(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(16)).Children(func() {
				ui.DynamicOn(problem.Get, func(msg string) {
					if msg != "" {
						w.StateCard(p, w.Dynamic, "正文加载失败", msg, "重试", load)
						ui.Button("在浏览器中查看原文").OnClick(web)
						return
					}
					ui.Text("正在加载正文…").Style(theme.Body, s.TextColor(p.TextSecondary))
					ui.ProgressBar(func() float64 { return -1 }).Style(s.Width(156), s.TextColor(p.Accent))
				})
			})
			return
		}
		ui.ScrollView().TrackScroll(scroll).Label("文章正文").Style(s.Size(s.Fill), s.Padding(22, 14, 46)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(810), s.AlignSelf(s.Center), s.Gap(18), s.Background(p.Surface), s.Radius(theme.RadiusLG), s.Padding(36, 34, 44)).Children(func() {
				w.CopyableText(doc.Title, nil).Style(s.Width(s.Fill), s.FontWeight(700), s.FontSize(27), s.LineHeight(1.35))
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
					ui.Text(doc.Author).Style(theme.Body, s.FontWeight(600), s.TextColor(p.TextSecondary), s.MaxLines(1), s.MinWidth(0))
					ui.Text(doc.Date).Style(theme.Caption, s.TextColor(p.TextMuted))
				})
				divider := func() { ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.Hairline)) }
				divider()
				for _, b := range doc.Blocks {
					switch b.Kind {
					case "line":
						divider()
					case "image":
						a.readerImage(p, doc, b)
					default:
						el := w.CopyableText(b.Text, nil).Style(s.Width(s.Fill), s.FontSize(font), s.LineHeight(1.78))
						switch b.Kind {
						case "heading":
							el.Style(s.MarginTop(12), s.FontSize(func() float32 { return font() + 4 }), s.FontWeight(650), s.LineHeight(1.4))
						case "quote":
							el.Style(s.TextColor(p.TextSecondary), s.BorderWidth(0, 0, 0, 3), s.BorderColor(p.Accent), s.Padding(6, 14))
						case "code":
							el.Style(theme.Mono, s.TextColor(p.TextSecondary), s.Background(p.Bg), s.Radius(theme.RadiusSM), s.Padding(14))
						case "list":
							el.Style(s.PaddingLeft(16))
						}
					}
				}
				divider()
				if doc.Partial {
					ui.Text("部分内容无法在此显示，请在浏览器中查看原文。").Style(theme.Caption, s.TextColor(p.TextMuted))
				}
				w.ActionButton(ui.Button(""), w.ExternalLink, "在浏览器中查看原文").OnClick(web).Style(s.AlignSelf(s.Center))
			})
		})
	})
}

func (a *App) readerImage(p theme.Palette, doc *bili.Article, b bili.ArticleBlock) {
	aspect := ui.NewSignal(float32(1.6))
	ratio := func() float32 {
		if b.Width > 0 && b.Height > 0 {
			return max(.32, float32(b.Width)/float32(b.Height))
		}
		return aspect.Get()
	}
	box := ui.ButtonBase().Label(fmt.Sprintf("查看文章配图 %d", b.Image+1)).OnClick(func() { a.openLightbox(doc.Images, b.Image) }).Style(s.Width(s.Fill), s.AspectRatio(ratio), s.Cursor(s.CursorPointer), s.Background(p.Bg), s.Radius(theme.RadiusSM), s.Overflow(s.Clip))
	near := box.InView(ui.InViewOptions{Margin: s.Pad(900, 0)})
	box.Children(func() {
		ui.Show(near.Get, func() {
			src := netimage.Load(doc.Images[b.Image], netimage.Options{MaxSide: 1600})
			if b.Width <= 0 || b.Height <= 0 {
				ui.Watch(src.Get, func(current, _ ui.ImageSource) {
					if width, height := ui.ImageSize(current); width > 0 && height > 0 {
						aspect.Set(max(.32, width/height))
					}
				})
			}
			ui.Show(func() bool { return src.Get() == nil }, func() {
				ui.Box().Style(s.Position(s.Absolute), s.Insets(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Text("正在加载配图…").Style(theme.Caption, s.TextColor(p.TextMuted))
				})
			})
			ui.Image(src.Get).Fit(ui.Contain).Style(s.Size(s.Fill))
		})
	})
	if b.Text != "" {
		ui.Text(b.Text).Style(theme.Caption, s.TextColor(p.TextMuted), s.AlignSelf(s.Center))
	}
}
