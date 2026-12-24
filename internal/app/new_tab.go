package app

import (
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func (a *App) newTab() { a.activate(a.tabs.OpenNewTab()) }

var videoLink = regexp.MustCompile(`(?i)^(?:(?:https?://)?(?:[a-z0-9-]+[.])*bilibili[.]com/video/)?(BV[a-z0-9]+|av[0-9]+)/?(?:[?#].*)?$`)
var shortLink = regexp.MustCompile(`(?i)^(?:https?://)?b23[.]tv/([a-z0-9_-]+)/?(?:[?#].*)?$`)

func parseVideo(input string) (tabs.VideoSnapshot, bool) {
	q := strings.Trim(strings.TrimSpace(input), "\"")
	if q == "" {
		return tabs.VideoSnapshot{}, false
	}
	if f, err := os.Stat(q); err == nil && f.Mode().IsRegular() {
		return tabs.VideoSnapshot{ID: q, Title: filepath.Base(q), LocalPath: q, Author: "本地视频"}, true
	}
	v := tabs.VideoSnapshot{Author: "哔哩哔哩"}
	if m := videoLink.FindStringSubmatch(q); m != nil {
		v.ID = "av" + m[1][2:]
		if strings.EqualFold(m[1][:2], "BV") {
			v.ID = "BV" + m[1][2:]
			v.BVID = v.ID
		}
	} else if m := shortLink.FindStringSubmatch(q); m != nil {
		// Keep the short code as its own identity until a resolver is available.
		v.ID = "b23.tv/" + m[1]
	} else {
		return tabs.VideoSnapshot{}, false
	}
	v.Title = v.ID
	return v, true
}

func (a *App) videoCard(p theme.Palette, v tabs.VideoSnapshot) {
	w.VideoCard(p, card(v), func(bg bool) {
		if bg {
			a.open(v, false)
		} else {
			a.openPreferred(v)
		}
	}).PopoverMenu(a.videoCardMenu(v))
}

func (a *App) newTabView(p theme.Palette, id tabs.TabID) {
	input := ui.NewSignal(a.queries[id])
	ui.Watch(input.Get, func(q, _ string) { a.queries[id] = q })
	submit := func() {
		if v, ok := parseVideo(input.Peek()); ok {
			a.open(v, true)
		}
	}
	ui.ScrollView().Style(s.Size(s.Fill), s.Padding(64, theme.PagePadX)).Children(func() {
		ui.Column().Style(s.MaxWidth(720), s.Width(s.Fill), s.AlignSelf(s.Center), s.Gap(18)).Children(func() {
			ui.Text("PiliFlow").Style(theme.PageTitle, s.TextColor(p.Text))
			ui.Text("搜索感兴趣的内容，或直接打开视频").Style(theme.Body, s.TextColor(p.TextMuted))
			ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				ui.TextInput(input).Placeholder("搜索视频、UP 主，粘贴 B 站链接 / BV 号，或本地路径…").OnSubmit(submit).AutoFocus().Style(s.Width(s.Fill))
				ui.PrimaryButton("打开 / 搜索").OnClick(submit)
			})
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Button("打开本地视频…").OnClick(a.openFile)
				ui.Spacer()
				ui.Text("热门").Style(theme.Caption, s.TextColor(p.TextMuted))
				for _, tag := range categories[1:5] {
					ui.Button(tag).OnClick(func() { input.Set(tag) }).Style(s.Radius(theme.RadiusPill))
				}
			})
			ui.DynamicOn(input.Get, func(q string) {
				q = strings.ToLower(strings.TrimSpace(q))
				var items []tabs.VideoSnapshot
				title := "搜索结果"
				if q == "" {
					title = "最近观看"
					items = a.history[:min(6, len(a.history))]
					if len(items) == 0 {
						title = "热门推荐"
						for _, f := range rankedFilms()[:3] {
							items = append(items, f.snapshot())
						}
					}
				} else {
					for _, f := range catalog {
						if strings.Contains(strings.ToLower(strings.Join([]string{f.title, f.author, f.caption, categories[f.category]}, " ")), q) {
							items = append(items, f.snapshot())
						}
					}
				}
				if len(items) == 0 {
					ui.Text("没有匹配的视频。链接、视频编号或本地路径可按回车打开。").Style(theme.Caption, s.TextColor(p.TextMuted))
					return
				}
				ui.Text(title).Style(theme.SectionTitle, s.TextColor(p.Text))
				ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(3, s.Fr(1))), s.Gap(theme.CardGap), s.Align(s.Start)).Children(func() {
					for _, v := range items {
						a.videoCard(p, v)
					}
				})
			})
		})
	})
}
