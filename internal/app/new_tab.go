package app

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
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

func (a *App) recentVideoCard(p theme.Palette, v tabs.VideoSnapshot) {
	c := card(v)
	c.Progress = a.historyBar(v, 0, 0)
	if v.PositionSec >= v.DurationSec && v.DurationSec > 0 {
		v.PositionSec = 0
	}
	a.renderVideoCard(p, v, c)
}

func (a *App) renderSectionCard(p theme.Palette, v tabs.VideoSnapshot, c w.Card, sec tabs.BrowseSection) {
	if v.AuthorMID > 0 {
		c.OnAuthor = func() { a.openUser(v.AuthorMID, v.Author, "") }
	}
	action := a.bindCard(&c, v)
	card := w.ContextMenu(w.VideoCard(p, c, action.click), action.menu(sec))
	if sec == tabs.SectionHistory || sec == tabs.SectionFavorites {
		card.Style(libraryMove())
	}
}

// A search lives for the lifetime of its tab. Suggestions belong to the
// mounted editor and stop when the user navigates away.
type searchTab struct {
	*feed
	input        *ui.Signal[string]
	scroll       *ui.ScrollState
	restoreQuery string
}

func (a *App) searchTab(id tabs.TabID) *searchTab {
	if a.searches[id] == nil {
		a.searches[id] = &searchTab{feed: newFeed(), input: ui.NewSignal(""), scroll: ui.NewScrollState()}
	}
	return a.searches[id]
}

func (a *App) newTabView(p theme.Palette, id tabs.TabID) {
	tab := a.searchTab(id)
	input, scroll := tab.input, tab.scroll
	compact := ui.NewSignal(a.bili != nil && (tab.state.Peek() != nil || tab.restoreQuery != ""))
	var results *feed
	more := func() { a.moreSearch(results) }
	if a.bili != nil {
		results = tab.feed
		if q := tab.restoreQuery; q != "" {
			ui.OnCleanup(ui.Current().After(0, func() {
				tab.restoreQuery = ""
				if input.Peek() == q && results.state.Peek() == nil {
					a.request(results, feedData{query: q}, a.searchPage, nil)
				}
			}))
		}
		watchScrollBottom(scroll, results, more)
		ui.OnCleanup(func() {
			// A link may open a player. Never do that after leaving this tab.
			if d := results.state.Peek(); results.cancel != nil && d != nil && !keyword(d.query) {
				results.reset()
			}
		})
	}
	stopSuggest, suggestions, suggest := a.autocomplete()
	ui.OnCleanup(stopSuggest)
	selected := ui.NewSignal(-1)
	dismiss := func() {
		stopSuggest()
		selected.Set(-1)
		suggestions.Set(nil)
	}
	ui.Watch(input.Get, func(q, _ string) {
		q = strings.TrimSpace(q)
		dismiss()
		scroll.ScrollTo(0, 0)
		if q == "" {
			compact.Set(false)
		}
		if results != nil {
			if q != "" && tab.restoreQuery == q {
				return
			}
			if d := results.state.Peek(); d != nil {
				if d.query == q {
					return
				}
				results.reset()
			}
			suggest(q)
		}
	})
	choose := func(q string) {
		dismiss()
		q = strings.TrimSpace(q)
		if q == "" {
			return
		}
		input.Set(q)
		scroll.ScrollTo(0, 0)
		a.search(id, results, q)
		compact.Set(results != nil && results.state.Peek() != nil)
	}
	submit := func() {
		list := suggestions.Peek()
		if i := selected.Peek(); i >= 0 && i < len(list) {
			choose(list[i])
			return
		}
		choose(input.Peek())
	}

	page := ui.Column().Style(theme.PaneMotion(), s.Size(s.Fill))
	size := page.Size()
	// The first layout may clamp the old offset before the responsive grid
	// has measured its rows. Restore once the viewport has a size.
	if y := ui.Untrack(scroll.Y); y > 0 && tab.state.Peek() != nil {
		ui.Watch(func() bool { return size.Get().Width > 0 }, func(ready, _ bool) {
			if ready && y > 0 {
				scroll.ScrollTo(0, y)
				y = 0
			}
		})
	}
	width := func() float32 { return a.effectiveContentWidth(size.Get().Width - 2*theme.PagePadX) }
	page.Children(func() {
		var openFile func()
		if dev.Enabled() {
			openFile = a.openFile
		}
		w.SearchBar(p, input, compact, suggestions, selected, submit, dismiss, openFile, keyword)
		hasResults := ui.NewMemo(func() bool { return results != nil && results.state.Get() != nil })
		ui.DynamicOn(hasResults.Get, func(active bool) {
			var body ui.Element
			if active {
				body = ui.Column()
			} else {
				body = ui.ScrollView().TrackScroll(scroll)
			}
			body.Style(theme.PaneMotion(), s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.PaddingBottom(12)).Children(func() {
				content := a.feedContent()
				if active {
					content = s.Size(s.Fill)
				}
				ui.Column().Style(content).Children(func() {
					ui.Dynamic(func() {
						list := suggestions.Get()
						if len(list) != 0 {
							if active {
								ui.Column().Style(a.feedContent()).Children(func() { w.SearchSuggestions(p, list, selected, choose) })
							} else {
								w.SearchSuggestions(p, list, selected, choose)
							}
						}
					})
					if results == nil {
						ui.DynamicOn(input.Get, func(q string) {
							if strings.TrimSpace(q) == "" {
								a.searchDiscovery(p, choose)
							} else {
								a.previewSearch(p, q, width)
							}
						})
						return
					}
					type phase struct {
						query string
						users bool
						opts  bili.SearchOptions
						empty *feedData
					}
					ui.DynamicOn(func() phase {
						d := results.state.Get()
						if d == nil || d.loading || !d.hasItems() {
							return phase{empty: d}
						}
						return phase{query: d.query, users: d.userTab, opts: d.options}
					}, func(_ phase) {
						d := results.state.Peek()
						if d == nil {
							a.searchDiscovery(p, choose)
							return
						}
						if keyword(d.query) {
							a.resultView(p, results, d, width, scroll)
						} else if d.loading {
							ui.Text("正在解析链接…").Style(theme.Body, s.TextColor(p.TextMuted), s.AlignSelf(s.Center), s.MarginTop(24))
						} else {
							a.feedGrid(p, filter.ScopeSearch, "", results.state.Get, width, submit, a.feedLayout(p, scroll, results, more))
						}
					})
				})
			})
		})
	})
}

func (a *App) recentSearchVideos() []tabs.VideoSnapshot {
	_ = a.historyVersion.Get()
	if a.auth.Get().Account.UID != a.historyUID || a.cfg.Get().Player.Incognito {
		return nil
	}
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

var targetPrefix = regexp.MustCompile(`(?i)^(?:(?:https?:)?//)?(?:(?:www\.|m\.|space\.|live\.)?bilibili\.com|b23\.tv|bili2233\.cn)/|^(?:bv1[0-9a-z]{9}|(?:av|ep|ss|cv)[0-9]+)$`)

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
	if t, ok := bili.ParseLink(strings.Trim(strings.TrimSpace(q), "\"")); ok && a.openSpecial(t) {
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
	var target bili.LinkTarget
	client := a.bili
	a.request(f, feedData{query: q}, func(ctx context.Context, d *feedData) error {
		if isWebLink(input) && !supportedLink(input) {
			return errUnsupportedLink
		}
		if isWebLink(input) || targetPrefix.MatchString(input) {
			dest, ok := client.ResolveLink(ctx, input)
			if !ok {
				return errResolveLink
			}
			target = dest
			return nil
		}
		return a.searchPage(ctx, d)
	}, func(_ *feedData) {
		if target != (bili.LinkTarget{}) && a.tabs.ActiveID.Peek() == id {
			f.reset()
			a.openTarget(target)
		}
	})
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
func (a *App) moreSearch(f *feed) {
	d := f.state.Peek()
	if !canAppend(d) {
		return
	}
	next := *d
	next.loadingMore = true
	a.request(f, next, a.searchPage, nil)
}
