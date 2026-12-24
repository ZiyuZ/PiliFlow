package app

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/dev"
	"github.com/ZiyuZ/PiliFlow/internal/filter"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) newTab() {
	origin := a.tabs.ActiveID.Peek()
	id := a.tabs.OpenNewTab()
	a.tabOrigin[id] = origin
	a.activate(id)
}

var videoLink = regexp.MustCompile(`(?i)^(?:(?:https?://)?(?:[a-z0-9-]+[.])*bilibili[.]com/video/)?(BV[a-z0-9]+|av[0-9]+)/?(?:[?#].*)?$`)
var shortLink = regexp.MustCompile(`(?i)^(?:https?://)?b23[.]tv/([a-z0-9_-]+)/?(?:[?#].*)?$`)

func parseVideo(input string) (tabs.VideoSnapshot, bool) {
	q := strings.Trim(strings.TrimSpace(input), "\"")
	if v, ok := parseVideoLink(q); ok {
		return v, true
	}
	if f, err := os.Stat(q); err == nil && f.Mode().IsRegular() {
		return tabs.VideoSnapshot{ID: q, Title: filepath.Base(q), LocalPath: q, Author: "本地视频"}, true
	}
	return tabs.VideoSnapshot{}, false
}

func parseVideoLink(q string) (tabs.VideoSnapshot, bool) {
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
	a.renderVideoCard(p, v, card(v))
}

func (a *App) renderVideoCard(p theme.Palette, v tabs.VideoSnapshot, c w.Card) {
	a.renderSectionCard(p, v, c, "")
}

func (a *App) renderSectionCard(p theme.Palette, v tabs.VideoSnapshot, c w.Card, sec tabs.BrowseSection) {
	if v.AuthorMID > 0 {
		c.OnAuthor = func() { a.openUser(v.AuthorMID, v.Author, "") }
	}
	w.VideoCard(p, c, func(bg bool) {
		if bg {
			a.open(v, false)
		} else {
			a.openPreferred(v)
		}
	}).PopoverMenu(a.sectionMenu(v, sec))
}

func (a *App) newTabView(p theme.Palette, id tabs.TabID) {
	placeholder := "搜索视频、UP 主，粘贴 B 站链接 / BV 号…"
	emptyHint := "没有匹配的视频。链接或视频编号可按回车打开。"
	if dev.Enabled() {
		placeholder = "搜索视频、UP 主，粘贴 B 站链接 / BV 号，或本地路径…"
		emptyHint = "没有匹配的视频。链接、视频编号或本地路径可按回车打开。"
	}
	input := ui.NewSignal(a.queries[id])
	var results *feed
	scroll := ui.NewScrollState()
	more := func() {
		d := results.state.Peek()
		if !canAppend(d) {
			return
		}
		next := *d
		next.loadingMore = true
		a.request(results, next, a.searchPage, nil)
	}
	if a.bili != nil {
		results = a.searches[id]
		if results == nil {
			results = newFeed()
			a.searches[id] = results
		}
		watchScrollBottom(scroll, results, more)
		ui.OnCleanup(func() {
			if results.cancel != nil && !results.state.Peek().loadingMore {
				results.reset()
			}
		})
	}
	stopSuggest, suggestions, suggest := a.autocomplete()
	ui.OnCleanup(stopSuggest)
	ui.Watch(input.Get, func(q, _ string) {
		a.queries[id] = q
		stopSuggest()
		if results != nil {
			if d := results.state.Peek(); d != nil && d.query != strings.TrimSpace(q) {
				results.reset()
			}
			if results.state.Peek() == nil {
				suggest(strings.TrimSpace(q))
			}
		}
	})
	submit := func() {
		stopSuggest()
		suggestions.Set(nil)
		q := strings.TrimSpace(input.Peek())
		if q == "" {
			return
		}
		scroll.ScrollTo(0, 0)
		a.search(id, results, q)
	}
	choose := func(q string) { input.Set(q); submit() }
	page := ui.ScrollView().TrackScroll(scroll).Style(s.Size(s.Fill), s.Padding(40, theme.PagePadX))
	size := page.Size()
	width := func() float32 { return min(840, size.Get().Width-2*theme.PagePadX) }
	page.Children(func() {
		ui.Column().Style(s.MaxWidth(840), s.Width(s.Fill), s.AlignSelf(s.Center), s.Gap(18)).Children(func() {
			ui.Text("PiliFlow").Style(theme.PageTitle, s.TextColor(p.Text))
			ui.Text("搜索感兴趣的内容，或直接打开视频").Style(theme.Body, s.TextColor(p.TextMuted))
			ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				ui.TextInput(input).Placeholder(placeholder).OnSubmit(submit).AutoFocus().Style(s.Grow(1), s.MinWidth(0))
				actionButton(ui.PrimaryButton(""), w.Search, "打开 / 搜索").OnClick(submit)
			})
			ui.Dynamic(func() {
				list := suggestions.Get()
				if len(list) > 0 {
					searchChips(list, choose, false)
				}
			})
			if dev.Enabled() {
				actionButton(ui.Button(""), w.FolderOpen, "打开本地视频…").OnClick(a.openFile)
			}
			if results != nil {
				ui.DynamicOn(results.state.Get, func(d *feedData) {
					if d == nil {
						a.searchDiscovery(p, choose)
						a.discovery(p)
						return
					}
					if keyword(d.query) {
						a.resultView(p, results, d, width, scroll)
					} else {
						a.liveGrid(p, filter.ScopeSearch, "", d, width, submit)
					}
					pageFooter(p, d, more)
				})
				return
			}
			ui.DynamicOn(input.Get, func(q string) {
				q = strings.ToLower(strings.TrimSpace(q))
				var items []tabs.VideoSnapshot
				title := "搜索结果"
				if q == "" {
					a.searchDiscovery(p, choose)
					title = "最近观看"
					items = a.recentSearchVideos()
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
					ui.Text(emptyHint).Style(theme.Caption, s.TextColor(p.TextMuted))
					return
				}
				ui.Text(title).Style(theme.SectionTitle, s.TextColor(p.Text))
				ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(3, s.Fr(1))), s.Gap(theme.CardGap), s.Align(s.Start)).Children(func() {
					for _, v := range items {
						ui.Show(func() bool {
							if q != "" {
								return !a.blockedIn(filter.ScopeSearch, v)
							}
							return title != "热门推荐" || !a.blocked(v)
						}, func() { a.videoCard(p, v) })
					}
				})
			})
		})
	})
}

func (a *App) recentSearchVideos() []tabs.VideoSnapshot {
	items := make([]tabs.VideoSnapshot, 0, 6)
	for _, v := range a.history {
		if v.LocalPath != "" && !dev.Enabled() {
			continue
		}
		items = append(items, v)
		if len(items) == 6 {
			break
		}
	}
	return items
}

func (a *App) discovery(p theme.Palette) {
	title := "最近观看"
	items := a.recentSearchVideos()
	if len(items) == 0 {
		title = "热门推荐"
		if home := a.feeds[tabs.SectionHome].state.Peek(); home != nil {
			for _, item := range home.items[:min(6, len(home.items))] {
				items = append(items, snapshot(item))
			}
		}
	}
	if len(items) == 0 {
		w.StateCard(p, w.Search, "发现视频", "点击热门分区开始探索，或粘贴 BV 号、av 号直达视频。", "", nil)
		return
	}
	ui.Text(title).Style(theme.SectionTitle, s.TextColor(p.Text))
	ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(3, s.Fr(1))), s.Gap(theme.CardGap), s.Align(s.Start)).Children(func() {
		for _, v := range items {
			ui.Show(func() bool { return title != "热门推荐" || !a.blocked(v) }, func() { a.videoCard(p, v) })
		}
	})
}

var (
	errUnsupportedLink = errors.New("暂不支持该网站链接，请输入 B 站视频链接、BV/av 号或搜索关键词")
	errResolveLink     = errors.New("无法解析视频链接，请检查地址或网络连接")
)

func isWebLink(q string) bool {
	q = strings.ToLower(strings.Trim(q, "\""))
	return strings.HasPrefix(q, "https://") || strings.HasPrefix(q, "http://")
}

func supportedLink(input string) bool {
	u, err := url.Parse(input)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, domain := range []string{"bilibili.com", "b23.tv", "bili2233.cn"} {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

var targetPrefix = regexp.MustCompile(`(?i)^(?:(?:https?:)?//)?(?:(?:www\.|m\.)?bilibili\.com|b23\.tv|bili2233\.cn)/|^(?:bv1[0-9a-z]{9}|av[0-9]+)$`)

func videoFileName(input string) bool {
	switch strings.ToLower(filepath.Ext(input)) {
	case ".mp4", ".mkv", ".webm", ".mov", ".avi", ".flv", ".m4v", ".ts", ".m2ts", ".wmv", ".mpeg", ".mpg", ".ogv", ".3gp":
		return true
	}
	return false
}

// Search and suggestions must agree before either can send text to Bilibili.
// Recognize paths even when they do not exist, without probing network shares.
func localSearchPath(input string) bool {
	if isWebLink(input) || targetPrefix.MatchString(input) {
		return false
	}
	return strings.HasPrefix(strings.ToLower(input), "file:") ||
		filepath.VolumeName(input) != "" || strings.Contains(input, "\\") ||
		strings.HasPrefix(input, "/") || strings.HasPrefix(input, "./") ||
		strings.HasPrefix(input, "../") || strings.HasPrefix(input, "~/") || videoFileName(input)
}

func (a *App) search(id tabs.TabID, f *feed, q string) {
	if a.openLiveTarget(q) {
		if f != nil {
			f.reset()
		}
		return
	}
	input := strings.Trim(strings.TrimSpace(q), "\"")
	if localSearchPath(input) {
		if f != nil {
			f.reset()
		}
		if !dev.Enabled() {
			a.toast("请输入 B 站视频链接、BV/av 号或搜索关键词")
		} else if v, ok := parseVideo(input); !ok {
			a.toast("找不到本地视频")
		} else if a.tabs.ActiveID.Peek() == id {
			a.open(v, true)
		}
		return
	}
	if keyword(q) {
		a.recordQuery(q)
	}
	if a.bili == nil {
		if v, ok := parseVideoLink(input); ok {
			a.open(v, true)
		}
		return
	}
	var target tabs.VideoSnapshot
	a.request(f, feedData{query: q}, func(ctx context.Context, d *feedData) error {
		if isWebLink(input) && !supportedLink(input) {
			return errUnsupportedLink
		}
		if isWebLink(input) || targetPrefix.MatchString(input) {
			bvid, aid, ok := a.bili.ResolveVideoTarget(ctx, input)
			if bvid == "" && aid > 0 && aid < 1<<51 {
				bvid = bvidForAID(aid)
			}
			if !ok || bvid == "" {
				return errResolveLink
			}
			target = tabs.VideoSnapshot{ID: bvid, BVID: bvid, AID: aid, Title: bvid, Author: "哔哩哔哩"}
			return nil
		}
		return a.searchPage(ctx, d)
	}, func(_ *feedData) {
		if target.ID != "" && a.tabs.ActiveID.Peek() == id {
			f.reset()
			a.open(target, true)
		}
	})
}

// Bilibili's public video ID format encodes the 51-bit aid in nine base58 digits.
func bvidForAID(aid int64) string {
	const alphabet = "FcwAPNKTMug3GV5Lj7EJnHpWsx4tb8haYeviqBz6rkCy12mUSDQX9RdoZf"
	id := []byte("BV1000000000")
	n := (1<<51 | aid) ^ 23442827791579
	for _, pos := range []int{11, 10, 3, 8, 4, 6, 5, 7, 9} {
		id[pos] = alphabet[n%58]
		n /= 58
	}
	return string(id)
}

func (a *App) searchPage(ctx context.Context, d *feedData) error {
	if d.userTab {
		users, more, err := a.bili.SearchUsers(ctx, d.query, d.page+1)
		if err == nil {
			d.users = append(d.users[:len(d.users):len(d.users)], users...)
			d.page++
			d.more = more
		}
		return err
	}
	opts := d.options
	opts.Keyword, opts.Page = d.query, d.page+1
	rows, more, err := a.bili.SearchVideosFiltered(ctx, opts)
	if err == nil {
		d.appendPage(rows)
		d.more = more
	}
	return err
}
