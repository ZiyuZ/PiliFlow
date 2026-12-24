package app

import (
	"github.com/ZiyuZ/PiliFlow/internal/dev"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) browse(p theme.Palette, sec tabs.BrowseSection) {
	if sec == tabs.SectionDevPreview && dev.Enabled() {
		dev.PreviewView(func() theme.Palette { return p })
		return
	}
	if a.scroll[sec] == nil {
		a.scroll[sec] = ui.NewScrollState()
	}
	scroll := a.scroll[sec]
	if sec == tabs.SectionDynamic {
		a.dynamicFeed(p, scroll)
		return
	}
	page := ui.Column().Style(s.Size(s.Fill), s.PaddingTop(theme.PagePadY), s.Gap(18))
	size := page.Size()
	page.Children(func() {
		ui.Row().Style(s.Padding(0, theme.PagePadX), s.Gap(14)).Children(func() {
			ui.Text(sections[sec].title).Style(theme.PageTitle, s.TextColor(p.Text))
			if sec == tabs.SectionHome {
				for i, name := range categories {
					ui.Box().Label(name).OnClick(func() { a.category.Set(i); scroll.ScrollTo(0, 0) }).Style(s.Padding(7, 12), s.Cursor(s.CursorPointer),
						s.Radius(theme.RadiusSM),
						s.Background(p.Surface),
						s.Hover(s.Background(p.SurfaceActive)),
						s.When(func() bool { return a.category.Get() == i },
							s.Background(p.Text)),
						ui.Animate(ui.Untrack(theme.TransitionTab))).Children(func() {
						ui.Text(name).Style(theme.Body, s.FontWeight(500), s.TextColor(p.TextSecondary), s.When(func() bool { return a.category.Get() == i }, s.TextColor(p.Bg)))
					})
				}
				ui.Spacer()
				ui.Row().Label("批量后台打开 15 个视频").Tooltip("批量后台打开 15 个视频").OnClick(func() {
					for _, f := range catalog[:15] {
						a.open(f.snapshot(), false)
					}
				}).Style(s.Gap(6),
					s.Padding(7, 10),
					s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer),
					s.Hover(s.Background(p.AccentSoft)),
					ui.Animate(ui.Untrack(theme.TransitionHover))).Children(func() {
					ui.Icon(w.ListVideo).Style(s.Size(16), s.TextColor(p.AccentText))
					ui.Text("批量后台打开 15 个视频").Style(theme.Caption, s.TextColor(p.TextSecondary))
				})
			} else if sec != tabs.SectionSettings {
				ui.Text(map[tabs.BrowseSection]string{tabs.SectionFavorites: "稍后再看", tabs.SectionHistory: "最近观看", tabs.SectionDevPreview: "控件与动效"}[sec]).Style(theme.Caption)
			}
		})
		ui.ScrollView().TrackScroll(scroll).Style(s.Size(s.Fill), s.Padding(6, theme.PagePadX, 24)).Children(func() {
			if sec == tabs.SectionSettings {
				a.settings(p)
				return
			}
			ui.Box().Style(s.Columns(func() s.TrackList {
				return s.Repeat(max(2, int((size.Get().Width-2*theme.PagePadX+theme.CardGap)/246)), s.Fr(1))
			}), s.Gap(theme.CardGap), s.Align(s.Start), s.Width(s.Fill)).Children(func() {
				ui.DynamicOn(a.category.Get, func(category int) {
					show := func(v tabs.VideoSnapshot) {
						w.VideoCard(p, card(v), func(bg bool) {
							if bg {
								a.open(v, false)
							} else {
								a.openPreferred(v)
							}
						})
					}
					if sec == tabs.SectionHistory {
						for _, v := range a.history {
							show(v)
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
}

func (a *App) openPreferred(v tabs.VideoSnapshot) {
	a.open(v, !a.cfg.Peek().Navigation.ClickOpensInBackground)
}
