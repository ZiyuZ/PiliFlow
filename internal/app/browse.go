package app

import (
	"cmp"
	"fmt"
	"github.com/ZiyuZ/PiliFlow/internal/dev"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"slices"
	"strconv"
	"strings"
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
				w.SegmentedAuto(p, a.category, categories).Label("首页分类").OnChange(func() { scroll.ScrollTo(0, 0) })
				ui.Spacer()
				ui.Button("").Label("批量后台打开 15 个视频").Tooltip("批量后台打开 15 个视频").OnClick(func() {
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
			} else if sec == tabs.SectionWatchLater {
				ui.Text("稍后再看 · 待细化专属交互").Style(theme.Caption, s.TextColor(p.TextMuted))
				ui.Spacer()
				ui.PrimaryButton("全部连播").OnClick(func() {
					videos := savedVideos()
					if len(videos) > 0 {
						a.setQueue("稍后再看", videos)
						a.playQueued(videos[0], true)
					}
				})
			} else if sec == tabs.SectionHot {
				ui.Text("按播放量排序").Style(theme.Caption, s.TextColor(p.TextMuted))
			} else if sec != tabs.SectionSettings {
				ui.Text(map[tabs.BrowseSection]string{tabs.SectionFavorites: "我的收藏", tabs.SectionHistory: "最近观看", tabs.SectionDevPreview: "控件与动效"}[sec]).Style(theme.Caption)
			}
		})
		ui.ScrollView().TrackScroll(scroll).Style(s.Size(s.Fill), s.Padding(6, theme.PagePadX, 24)).Children(func() {
			if sec == tabs.SectionSettings {
				a.settings(p)
				return
			}
			if sec == tabs.SectionWatchLater || sec == tabs.SectionHot {
				a.videoList(p, sec)
				return
			}
			ui.Box().Style(s.Columns(func() s.TrackList {
				return s.Repeat(max(2, int((size.Get().Width-2*theme.PagePadX+theme.CardGap)/246)), s.Fr(1))
			}), s.Gap(theme.CardGap), s.Align(s.Start), s.Width(s.Fill)).Children(func() {
				ui.DynamicOn(a.category.Get, func(category int) {
					show := func(v tabs.VideoSnapshot) { a.videoCard(p, v) }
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
func (a *App) videoList(p theme.Palette, sec tabs.BrowseSection) {
	videos := savedVideos()
	if sec == tabs.SectionHot {
		videos = nil
		for _, f := range rankedFilms() {
			videos = append(videos, f.snapshot())
		}
	}
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(940), s.AlignSelf(s.Center), s.Gap(10)).Children(func() {
		for i, v := range videos {
			c := card(v)
			ui.ButtonBase().Label(v.Title).OnClick(func() { a.openPreferred(v) }).OnPointer(func(e ui.PointerEvent) {
				if e.Kind == ui.PointerRelease && e.Button == 2 {
					a.open(v, false)
				}
			}).Style(s.Width(s.Fill), s.Padding(12), s.Background(p.Surface), s.Radius(theme.RadiusMD), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.TabHoverBg)), ui.Animate(ui.Untrack(theme.TransitionHover))).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
					if sec == tabs.SectionHot {
						color := p.TextMuted
						if i < 3 {
							color = p.AccentText
						}
						ui.Text(fmt.Sprintf("#%d", i+1)).Style(theme.SectionTitle, s.TextColor(color), s.Width(42), s.AlignSelf(s.Center))
					}
					ui.Column().Style(s.Width(152)).Children(func() { w.Cover(c) })
					ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.AlignSelf(s.Center)).Children(func() {
						ui.Text(v.Title).Style(theme.CardTitle, s.TextColor(p.Text))
						ui.Text(v.Author+"  ·  "+c.Views+"播放").Style(theme.Caption, s.TextColor(p.TextMuted))
					})
				})
			})
		}
	})
}
