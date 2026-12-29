package app

import (
	"strconv"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) searchDiscovery(p theme.Palette, choose func(string)) {
	ui.OnCleanup(ui.Current().After(0, a.loadHotSearch))
	content := ui.Column().Style(s.Width(s.Fill), s.MaxWidth(920), s.AlignSelf(s.Center), s.Gap(22), s.PaddingTop(4))
	size := content.Size()
	content.Children(func() {
		a.searchHistoryView(p, choose)
		ui.Dynamic(func() {
			list := a.hot.Get()
			if len(list) > 0 {
				searchTrending(p, list, choose)
			}
			items := a.recentSearchVideos()
			recent := len(items) > 0
			title, icon := "最近观看", w.Clock
			if len(items) == 0 {
				title, icon = "推荐视频", w.Sparkles
				items = a.visibleHomeVideos(6)
			}
			if len(list) == 0 || len(items) == 0 {
				searchCategories(p, choose)
			}
			if len(items) == 0 {
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				searchHeading(p, icon, title)
				ui.Box().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(theme.CardGap), s.Columns(func() s.TrackList {
					if size.Get().Width < 680 {
						return s.Repeat(2, s.Fr(1))
					}
					return s.Repeat(3, s.Fr(1))
				})).Children(func() {
					for _, v := range items {
						if recent {
							a.recentVideoCard(p, v)
						} else {
							a.videoCard(p, v)
						}
					}
				})
			})
		})
	})
}

func searchHeading(p theme.Palette, icon *ui.SVG, label string) {
	ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Icon(icon).Style(s.Size(19), s.TextColor(p.AccentText))
		ui.Text(label).Style(theme.SectionTitle, s.TextColor(p.Text))
	})
}

func (a *App) searchHistoryView(p theme.Palette, choose func(string)) {
	expanded := ui.NewSignal(false)
	ui.Dynamic(func() {
		history := a.visibleQueries()
		if len(history) == 0 {
			return
		}
		showAll := expanded.Get()
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				searchHeading(p, w.RotateCcw, "搜索历史")
				ui.Spacer()
				if len(history) > 6 {
					label := "展开全部"
					if showAll {
						label = "收起"
					}
					ui.ButtonBase().Label(label).OnClick(func() { expanded.Set(!expanded.Peek()) }).Style(theme.TapMotion(), s.TextColor(p.TextMuted), s.Cursor(s.CursorPointer), s.Hover(s.TextColor(p.AccentText))).Children(func() {
						ui.Text(label).Style(s.FontSize(13))
					})
				}
				w.IconButton(w.Trash2, "清空搜索历史", w.ConfirmDialog(p, "清空搜索历史", "将清空本机保存的搜索词，观看历史不受影响。", a.clearQueries), s.Size(28), s.TextColor(p.TextMuted), s.Hover(s.TextColor(p.Danger)))
			})
			if !showAll {
				history = history[:min(6, len(history))]
			}
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8)).Children(func() {
				for _, q := range history {
					w.RemovableChip(p, q, "删除搜索词 "+q, func() { choose(q) }, func() { a.forgetQuery(q) })
				}
			})
		})
	})
}

func searchTrending(p theme.Palette, list []string, choose func(string)) {
	list = list[:min(10, len(list))]
	ui.Column().Style(s.Width(s.Fill), s.Background(p.Surface), s.Radius(18), s.BorderWidth(1), s.BorderColor(p.Hairline), s.Padding(16, 16, 12), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(7), s.PaddingLeft(5)).Children(func() {
			ui.Icon(w.Flame).Style(s.Size(21), s.TextColor(s.Hex("#FF6941")))
			ui.Text("全站热搜").Style(theme.SectionTitle, s.TextColor(p.Text))
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(18)).Children(func() {
			mid := (len(list) + 1) / 2
			for start := 0; start < len(list); start += mid {
				if start > 0 {
					ui.Box().Style(s.Width(1), s.AlignSelf(s.Stretch), s.Background(p.Hairline), s.Margin(6, 0))
				}
				ui.Column().Style(s.Width(0), s.Grow(1)).Children(func() {
					for i := start; i < min(start+mid, len(list)); i++ {
						searchRank(p, i, list[i], choose)
					}
				})
			}
		})
	})
}

func searchRank(p theme.Palette, i int, q string, choose func(string)) {
	colors := []s.Color{s.Hex("#F14962"), s.Hex("#F57438"), s.Hex("#EBA12A")}
	ink, bg := p.TextMuted, p.Surface
	if i < len(colors) {
		bg, ink = colors[i], s.Hex("#FFFFFF")
	}
	ui.ButtonBase().Group().Label(q).OnClick(func() { choose(q) }).Style(theme.HoverMotion(), s.Width(s.Fill), s.Height(36), s.Cursor(s.CursorPointer), s.Radius(theme.RadiusSM), s.Hover(s.Background(p.SurfaceHover))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Padding(0, 7), s.Gap(12)).Children(func() {
			ui.Box().Style(s.Size(21), s.Radius(6), s.Background(bg), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text(strconv.Itoa(i+1)).Style(theme.Tabular, s.FontSize(13), s.FontWeight(700), s.TextColor(ink))
			})
			ui.Text(q).TooltipTruncated().Style(s.FontSize(14), s.TextColor(p.Text), s.MaxLines(1), s.MinWidth(0), s.Grow(1))
			ui.Icon(w.ChevronRight).Style(theme.HoverMotion(), s.Size(15), s.TextColor(p.TextMuted), s.Opacity(0), s.GroupHover(s.Opacity(1)))
		})
	})
}

func searchCategories(p theme.Palette, choose func(string)) {
	options := []struct {
		name  string
		icon  *ui.SVG
		color string
	}{
		{"番剧", w.Monitor, "#EC5983"}, {"国创", w.Sparkles, "#F28642"}, {"科技", w.Zap, "#4084EB"}, {"知识", w.Bookmark, "#19AC91"},
		{"游戏", w.Gamepad, "#8067E8"}, {"动画", w.Play, "#EA5C65"}, {"音乐", w.Headphones, "#159AC9"}, {"影视", w.Camera, "#BC63CC"},
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		searchHeading(p, w.Compass, "发现视频")
		ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(4, s.Fr(1))), s.Gap(12)).Children(func() {
			for _, opt := range options {
				c := s.Hex(opt.color)
				ui.ButtonBase().Label(opt.name).OnClick(func() { choose(opt.name) }).Style(theme.TapMotion(), s.Width(s.Fill), s.Padding(14), s.Background(p.Surface), s.Radius(theme.RadiusMD), s.Cursor(s.CursorPointer), s.Hover(s.Background(c.Alpha(.12)))).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
						ui.Box().Style(s.Size(38), s.Radius(12), s.Background(c.Alpha(.13)), s.Align(s.Center), s.Justify(s.Center)).Children(func() { ui.Icon(opt.icon).Style(s.Size(21), s.TextColor(c)) })
						ui.Text(opt.name).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(p.Text))
					})
				})
			}
		})
	})
}
