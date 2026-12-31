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
	"github.com/ZiyuZ/PiliFlow/internal/filter"
	"github.com/ZiyuZ/PiliFlow/internal/media"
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

func localVideo(path string) media.Video {
	return media.Video{Identity: media.Local(path), Metadata: media.Metadata{Title: filepath.Base(path), Author: "本地视频"}}
}

// Desktop arguments and typed paths may refer to a slow network share.
func (a *App) openLocalPath(path string, current func() bool) {
	fetchPlayback(a, a.lifetime, func(context.Context) (os.FileInfo, error) {
		return os.Stat(path)
	}, func(info os.FileInfo, err error) {
		if current != nil && !current() {
			return
		}
		if err != nil || !info.Mode().IsRegular() {
			a.toast("找不到本地视频")
			return
		}
		a.open(localVideo(path), true)
	})
}

func (a *App) videoCard(p theme.Palette, v media.Video) {
	a.renderVideoCard(p, v, card(v))
}

func (a *App) renderVideoCard(p theme.Palette, v media.Video, c w.Card) {
	a.renderSectionCard(p, v, c, "")
}

func (a *App) recentVideoCard(p theme.Palette, v media.Video) {
	c := card(v)
	c.Progress = a.historyBar(v, 0, 0)
	if v.PositionSec >= v.DurationSec && v.DurationSec > 0 {
		v.PositionSec = 0
	}
	a.renderVideoCard(p, v, c)
}

func (a *App) renderSectionCard(p theme.Palette, v media.Video, c w.Card, sec tabs.BrowseSection) {
	if v.AuthorMID > 0 {
		c.OnAuthor = func() { a.openUser(v.AuthorMID, v.Author, "") }
	}
	action := a.bindCard(&c, v)
	if sec == tabs.SectionHome && !c.Poster {
		c.Preview = a.coverPreview(v, false, action)
		for _, field := range a.cfg.Peek().Navigation.HiddenCardFields {
			switch field {
			case "作者":
				c.Author = ""
			case "播放量":
				c.Views = ""
			case "发布日期":
				c.Date = ""
			case "时长":
				c.Duration = ""
			case "观看进度":
				c.Progress = nil
			}
		}
	}
	card := w.ContextMenu(w.VideoCard(p, c, action.click).OnHover(action.hover), action.menu(sec))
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
	compact := ui.NewSignal(tab.state.Peek() != nil || tab.restoreQuery != "")
	results := tab.feed
	more := func() { a.moreSearch(results) }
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
	stopSuggest, suggestions, suggest := a.autocomplete(results)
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
		if q == "" {
			scroll.ScrollTo(0, 0)
			compact.Set(false)
		}
		if q != "" && tab.restoreQuery == q {
			return
		}
		if d := results.state.Peek(); d != nil {
			if d.query == q {
				return
			}
			if q == "" || !keyword(d.query) {
				results.reset()
			}
		}
		suggest(q)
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
		compact.Set(results.state.Peek() != nil)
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
		bar := w.SearchBar(p, input, compact, func() int { return len(suggestions.Peek()) }, selected, submit, dismiss, keyword, func(focus func()) {
			ui.Show(a.developerMode, func() {
				w.IconButton(w.FolderOpen, "打开本地视频…", a.openFile, s.Size(30), s.TextColor(p.TextMuted))
			})
			guest := ui.NewSignal(results.guestSearch)
			w.IconButton(w.EyeOff, "游客搜索", func() {
				guest.Set(!guest.Peek())
				results.guestSearch = guest.Peek()
				dismiss()
				focus()
				if d := results.state.Peek(); d != nil && keyword(d.query) {
					scroll.ScrollTo(0, 0)
					opts := d.options
					opts.Guest = guest.Peek()
					a.filterSearch(results, d.query, d.searchKind, opts)
				} else {
					suggest(input.Peek())
				}
			}, s.Size(30), s.NoShrink(true), s.Radius(theme.RadiusSM), s.TextColor(p.TextMuted),
				s.Checked(s.Background(p.AccentSoft), s.TextColor(p.AccentText))).Role(ui.RoleSwitch).Checked(guest.Get).Tooltip(func() string {
				if guest.Get() {
					return "游客搜索已开启，点击关闭"
				}
				return "开启游客搜索，仅此标签页的搜索和联想词使用游客身份"
			})
		}, func() { dismiss(); a.quick.Set(true) })
		barSize := bar.Size()
		hasResults := ui.NewMemo(func() bool { return results.state.Get() != nil })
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
					type phase struct {
						query string
						kind  string
						opts  bili.SearchOptions
						empty *feedData
					}
					ui.DynamicOn(func() phase {
						d := results.state.Get()
						if d == nil || d.loading || !d.hasItems() {
							return phase{empty: d}
						}
						return phase{query: d.query, kind: d.searchKind, opts: d.options}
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
		ui.Show(func() bool { return len(suggestions.Get()) > 0 }, func() {
			ui.Box().Style(theme.PaneMotion(), s.Position(s.Absolute), s.Insets(0), s.Top(func() float32 { return barSize.Get().Height }), s.ZIndex(1)).OnClick(dismiss).Children(func() {
				ui.Dynamic(func() {
					list := suggestions.Get()
					ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(s.Percent(90)), s.Padding(0, theme.PagePadX)).Children(func() {
						w.SearchSuggestions(p, list, selected, choose)
					})
				})
			})
		})
	})
}

func (a *App) recentSearchVideos() []media.Video {
	_ = a.historyVersion.Get()
	if a.auth.Get().Account.UID != a.historyUID || a.cfg.Get().Player.Incognito {
		return nil
	}
	items := make([]media.Video, 0, 6)
	for _, v := range a.history {
		if v.LocalPath != "" && !a.developerMode() {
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
	errUnsupportedLink = errors.New("暂不支持此链接，请输入 B 站链接、视频编号或搜索关键词")
	errResolveLink     = errors.New("无法打开此链接，请检查地址和网络连接")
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
	input := strings.Trim(strings.TrimSpace(q), "\"")
	if target, ok := bili.ParseLink(input); ok {
		f.reset()
		a.openTarget(target)
		return
	}
	if localSearchPath(input) {
		f.reset()
		if !a.cfg.Peek().DeveloperMode {
			a.toast(errUnsupportedLink.Error())
			return
		}
		gen := f.gen
		a.openLocalPath(input, func() bool {
			tab := a.searches[id]
			return a.tabs.ActiveID.Peek() == id && f.gen == gen && tab != nil && strings.TrimSpace(tab.input.Peek()) == q
		})
		return
	}
	isQuery := keyword(q)
	if isQuery {
		a.recordQuery(q)
	}
	var target bili.LinkTarget
	client := a.bili
	opts := bili.SearchOptions{Guest: f.guestSearch}
	kind := ""
	if prev := f.state.Peek(); isQuery && prev != nil {
		kind = prev.searchKind
	}
	a.request(f, feedData{query: q, options: opts, searchKind: kind}, func(ctx context.Context, d *feedData) error {
		if strings.Contains(input, "://") && (!isWebLink(input) || !supportedLink(input)) {
			return errUnsupportedLink
		}
		if !isQuery {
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
	client := a.bili
	if d.options.Guest {
		client = a.guest
	}
	if d.searchKind != "" && d.searchKind != "bili_user" {
		rows, err := client.SearchTopics(ctx, d.searchKind, d.query, d.page+1)
		if err != nil {
			return err
		}
		switch d.searchKind {
		case "live_room":
			n := len(d.rooms)
			d.rooms = mergePage(d.rooms, rows.Rooms, func(v bili.LiveRoom) (int64, bool) { return v.RoomID, v.RoomID > 0 })
			d.more = rows.More && len(d.rooms) > n
			d.page++
		case "article":
			n := len(d.articles)
			d.articles = mergePage(d.articles, rows.Articles, func(v bili.ArticleHit) (int64, bool) { return v.ID, v.ID > 0 })
			d.more = rows.More && len(d.articles) > n
			d.page++
		default:
			d.appendSeasons(rows.Seasons, rows.More)
		}
		return nil
	}
	if d.searchKind == "bili_user" {
		users, more, err := client.SearchUsers(ctx, d.query, d.page+1)
		if err == nil {
			before := len(d.users)
			d.users = mergePage(d.users, users, func(u bili.SearchUserItem) (int64, bool) { return u.MID, u.MID > 0 })
			d.page++
			d.more = more && len(d.users) > before
		}
		return err
	}
	opts := d.options
	opts.Keyword, opts.Page = d.query, d.page+1
	rows, more, err := client.SearchVideosFiltered(ctx, opts)
	if err == nil {
		before := len(d.items)
		d.appendPage(rows)
		d.more = more && len(d.items) > before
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
