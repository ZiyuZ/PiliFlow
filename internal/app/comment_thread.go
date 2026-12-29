package app

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/danmaku"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type commentThread struct {
	fold             func() bool
	openLink         func(string)
	videoURL         string
	threaded         func() bool
	seek             func(time.Duration)
	duration         float64
	state            *commentState
	compose          func(theme.Palette)
	openLightbox     func([]string, int)
	blockedComment   func(bili.Comment) bool
	openAuthor       func(bili.Comment)
	blockCommentUser func(int64, string)
	change           func(bili.Comment, int64, bool)
	expand           func(bili.Comment)
	requireLogin     func() bool
	owns             func(bili.Comment) bool
	load             func(commentList)
}

func (a *App) thread(b *commentState) commentThread {
	var base string
	var seek func(time.Duration)
	var duration float64
	v := a.live.Peek()
	if reading := a.reading.Peek(); reading.isVOD() && reading.vod.commentState == b {
		v = reading
	}
	if v.isVOD() && v.vod.commentState == b {
		seek = func(at time.Duration) { a.seekTab(v.id, at) }
		duration = a.tabDuration(v)
		item := ui.Untrack(func() tabs.VideoSnapshot { return a.video(v.id) })
		if item.BVID != "" && !item.IsPGC {
			base = videoLink(item, -1)
		}
	}
	return commentThread{fold: func() bool { return a.cfg.Get().Navigation.FoldFiltered }, videoURL: base, openLink: func(raw string) {
		if d := a.dynamicComments.Peek(); d != nil && d.state == b {
			a.closeDynamicComments()
		}
		a.openContentLink(raw)
	}, threaded: func() bool { return a.cfg.Get().Navigation.ThreadedReplies }, seek: seek, duration: duration,
		state:          b,
		compose:        func(p theme.Palette) { a.commentComposer(b, p) },
		openLightbox:   a.openLightbox,
		blockedComment: a.blockedComment,
		openAuthor: func(c bili.Comment) {
			if d := a.dynamicComments.Peek(); c.AuthorMID > 0 && d != nil && d.state == b && !a.cfg.Peek().Navigation.OpenUserInBackground {
				a.closeDynamicComments()
			}
			a.openUser(c.AuthorMID, c.Author, c.AuthorFace)
		},
		blockCommentUser: a.blockCommentUser,
		change:           func(c bili.Comment, root int64, remove bool) { a.changeComment(a.bili, b, c, root, remove) },
		expand:           func(c bili.Comment) { a.loadThread(a.bili, b, c) },
		requireLogin:     a.requireLogin,
		owns:             func(c bili.Comment) bool { return ownsComment(a.auth.Get(), c) },
		load:             func(list commentList) { a.loadComments(b, list) },
	}
}

func (a commentThread) render(p theme.Palette, scroll *ui.ScrollState) {
	divider := s.Of(s.BorderWidth(1, 0, 0, 0), s.BorderColor(p.Hairline))
	b := a.state
	modes := []string{"全部"}
	if b.upMID > 0 {
		modes = append(modes, "只看 UP 主")
	}
	if a.seek != nil {
		modes = append(modes, "带时间点")
	}
	toolbar := ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.NoShrink(true))
	size := toolbar.Size()
	compact := func() bool { return len(modes) > 1 && size.Get().Width < 412 }
	toolbar.Style(s.When(compact, s.Direction(s.Vertical))).Children(func() {
		ui.Row().Style(s.Width(0), s.Grow(1), s.Align(s.Center), s.Gap(4),
			s.When(compact, s.Width(s.Fill), s.Grow(0))).Children(func() {
			ui.TextInput(b.search).Label("搜索已加载的评论").Placeholder("搜索已加载的评论").Style(s.Width(0), s.Grow(1))
			ui.Show(func() bool { return b.search.Get() != "" }, func() {
				w.IconButton(w.X, "清除评论搜索", func() { b.search.Set("") }, s.Size(28))
			})
		})
		ui.Row().Style(s.Gap(6), s.NoShrink(true), s.When(compact, s.Width(s.Fill))).Children(func() {
			flex := s.When(compact, s.Width(0), s.Grow(1))
			w.Select(b.localOrder, []string{"默认顺序", "点赞最多", "回复最多", "最早发布"}).Label("对已加载的评论排序").Style(s.Width(106), flex)
			if len(modes) > 1 {
				w.Select(b.filter, modes).Label("评论筛选").Style(s.Width(114), flex)
			}
		})
	})
	if scroll == nil {
		scroll = b.scroll
		ui.Column().Style(s.Width(s.Fill), s.NoShrink(true)).Children(func() {
			ui.DynamicOn(b.comments.Get, func(list *commentList) {
				if list == nil {
					w.CommentSkeleton(p)
					return
				}
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
					ui.Text("评论").Style(theme.SectionTitle, s.TextColor(p.Text))
					ui.Text(fmt.Sprint(list.total)).Style(theme.Caption, theme.Tabular, s.TextColor(p.TextMuted))
					ui.Spacer()
					w.SegmentedChoice(p, []string{"最热", "最新"}, ui.NewSignal(list.order), func(i int) {
						if i != list.order {
							b.scroll.ScrollTo(0, 0)
							a.load(commentList{order: i, total: list.total})
						}
					}, 116).Label("评论排序")
				})
			})
		})
	}
	viewport := ui.ScrollView().TrackScroll(scroll).Style(divider, s.Width(s.Fill), s.Height(0), s.Grow(1), s.MinHeight(0))
	viewport.Children(func() {
		ui.Column().Style(s.Width(s.Fill), w.ViewportMinHeight(viewport)).Children(func() { a.commentRows(p) })
	})
	ui.Column().Style(divider, s.Width(s.Fill), s.NoShrink(true), s.PaddingTop(8), s.Gap(6)).Children(func() { a.compose(p) })
}

// Render emotes inline so a single selection can span text, links and images.
func (a commentThread) commentText(c bili.Comment, p theme.Palette, inline map[int]string) ui.Element {
	if inline == nil {
		return linkedText(c.Content, p, a.openLink)
	}
	return ui.RichText(func() {
		rest, pos := c.Content, 0
		for rest != "" {
			start, key := len(rest), ""
			for emote := range c.Emotes {
				if i := strings.Index(rest, emote); emote != "" && i >= 0 && i < start {
					start, key = i, emote
				}
			}
			if start > 0 {
				linkedText(rest[:start], p, a.openLink)
				pos += utf8.RuneCountInString(rest[:start])
			}
			if key == "" {
				break
			}
			inline[pos] = key
			pos++
			// MyGo aligns the bottom of an inline image to the baseline.
			// Center the 20 DIP emote on the surrounding 13.5 DIP CJK text.
			ui.Box().Label(key).Style(s.Size(20), s.BaselineShift(-5.5)).Children(func() { w.RemoteImage(c.Emotes[key], 64) })
			rest = rest[start+len(key):]
		}
	})
}

func (a commentThread) commentContent(c bili.Comment, p theme.Palette, menu func(*w.Menu)) {
	if c.Content != "" {
		var inline map[int]string
		if len(c.Emotes) > 0 {
			inline = make(map[int]string)
		}
		w.SelectionMenu(inline, menu).Children(func() {
			a.commentText(c, p, inline).Style(theme.Body, s.Width(s.Fill), s.LineHeight(1.5))
		})
	}
	timeLinks(c.Content, a.duration, a.seek, p)
	w.PhotoGrid(len(c.Pictures), true, func(i int) { a.openLightbox(c.Pictures, i) }, func(i, side int) { w.RemoteImageContain(fullImageURL(c.Pictures[i]), side) })
}

func (a commentThread) matchesThread(c bili.Comment) bool {
	if a.blockedComment(c) {
		return a.fold() && a.matches(c)
	}
	return a.matches(c) || slices.ContainsFunc(c.Replies, func(r bili.Comment) bool {
		return (a.fold() || !a.blockedComment(r)) && a.matches(r)
	})
}

func (a commentThread) visibleComment(c bili.Comment, root int64, depth int, p theme.Palette) {
	reveal := ui.NewSignal(false)
	ui.DynamicOn(func() bool { return !reveal.Get() && a.blockedComment(c) }, func(blocked bool) {
		if blocked {
			ui.ButtonBase().Label("展开已屏蔽评论").OnClick(func() { reveal.Set(true) }).Style(theme.TapMotion(), s.Padding(8, 4), s.Cursor(s.CursorPointer), s.TextColor(p.TextMuted)).Children(func() { ui.Text("已屏蔽一条评论 · 点击展开").Style(theme.Caption) })
			return
		}
		a.expandedComment(c, root, depth, p)
	})
}
func (a commentThread) expandedComment(c bili.Comment, root int64, depth int, p theme.Palette) {
	b := a.state
	row := s.Of(s.Padding(12, 0), s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.Hairline))
	if root != 0 {
		row = s.Of(s.Padding(4, 0))
		if depth > 0 {
			row = s.Of(row, s.MarginLeft(min(depth, 2)*10), s.PaddingLeft(8), s.BorderWidth(0, 0, 0, 1), s.BorderColor(p.HairlineStrong))
		}
	}
	author := func() { a.openAuthor(c) }
	el := ui.Row().Style(s.When(func() bool { return b.focus.Get() == c.RPID }, s.Background(p.AccentSoft)))
	ctx := ui.Current()
	ui.Effect(func() {
		if b.focus.Get() != c.RPID || c.RPID == 0 {
			return
		}
		ui.OnCleanup(ctx.After(30*time.Millisecond, func() { el.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Center}) }))
		ui.OnCleanup(ctx.After(1900*time.Millisecond, func() {
			if b.focus.Peek() == c.RPID {
				b.focus.Set(0)
			}
		}))
	})
	menu := func(m *w.Menu) {
		if c.Content != "" {
			m.CopyText("复制评论内容", c.Content)
		}
		if a.videoURL != "" && c.RPID > 0 {
			u := a.videoURL
			if root > 0 {
				sep := "?"
				if strings.Contains(u, "?") {
					sep = "&"
				}
				u += fmt.Sprintf("%sroot=%d", sep, root)
			}
			m.CopyText("复制评论链接", fmt.Sprintf("%s#reply%d", u, c.RPID))
		}
		if c.AuthorMID > 0 {
			if c.Content != "" || a.videoURL != "" && c.RPID > 0 {
				m.Separator()
			}
			m.Item("查看个人空间").OnClick(author)
			m.Item("屏蔽该用户的评论").OnClick(func() { a.blockCommentUser(c.AuthorMID, c.Author) })
		}
	}
	w.ContextMenu(el, menu).Style(s.Align(s.Start), s.Gap(10), row).Children(func() {
		ui.ButtonBase().Label("打开"+c.Author+"的个人空间").Style(s.Cursor(s.CursorPointer), s.Radius(theme.RadiusPill)).OnClick(author).Children(func() {
			size := s.Length(34)
			if root != 0 {
				size = 24
			}
			w.Avatar(p, c.AuthorFace, c.Author, size)
		})
		ui.Column().Style(s.Width(0), s.MinWidth(0), s.Grow(1), s.Gap(5)).Children(func() {
			ui.Row().Style(s.Gap(5), s.Wrap(true)).Children(func() {
				ui.Text(c.Author).Style(theme.HoverMotion(), theme.Body, s.FontWeight(600), s.Cursor(s.CursorPointer), s.Hover(s.TextColor(p.AccentText))).OnClick(author)
				badge := func(label string) {
					ui.Text(label).Style(theme.Micro, s.TextColor(p.AccentText), s.Background(p.AccentSoft), s.Padding(2, 5), s.Radius(8))
				}
				if c.AuthorMID > 0 && c.AuthorMID == b.upMID {
					badge("UP 主")
				}
				if c.Pinned {
					badge("置顶")
				}
				if c.UpLiked {
					badge("UP 主觉得很赞")
				}
			})
			ui.Text(time.Unix(c.TimeUnix, 0).Format("2006-01-02 15:04")).Style(theme.Micro, s.TextColor(p.TextMuted))
			a.commentContent(c, p, menu)
			ui.Row().Style(s.Align(s.Center), s.Gap(14), s.Wrap(true)).Children(func() {
				action := func(icon *ui.SVG, label string) ui.Element {
					return ui.ButtonBase().Label(label).Style(theme.HoverMotion(), theme.Caption,
						s.Height(26), s.Gap(5), s.Cursor(s.CursorPointer), s.TextColor(p.TextMuted),
						s.Hover(s.TextColor(p.AccentText))).Children(func() {
						if icon != nil {
							ui.Icon(icon).Style(s.Size(15))
						}
						ui.Text(label).Style(s.MaxLines(1))
					})
				}
				likeLabel := "点赞评论"
				if c.Liked {
					likeLabel = "取消评论点赞"
				}
				action(w.ThumbsUp, countLabel(c.Likes)).Label(likeLabel).Tooltip(likeLabel).Style(s.When(func() bool { return c.Liked }, s.TextColor(p.AccentText))).OnClick(func() { a.change(c, root, false) })
				action(nil, "回复").OnClick(func() {
					if a.requireLogin() {
						b.replyRoot = root
						if root == 0 {
							b.replyRoot = c.RPID
						}
						b.replying.Set(&c)
					}
				})
				ui.Show(func() bool { return a.owns(c) }, func() {
					action(nil, "删除").Style(s.TextColor(p.Danger)).OnClick(w.ConfirmDialog(p, "删除评论", "删除后无法恢复这条评论。", func() { a.change(c, root, true) }))
				})
			})
			if root != 0 {
				return
			}
			thread := b.threads[c.RPID]
			ui.Dynamic(func() {
				rows := c.Replies
				if thread != nil && !thread.expanded && b.search.Get() == "" && b.filter.Get() == "全部" {
					rows = rows[:min(len(rows), thread.preview)]
				}
				visible := make([]bili.Comment, 0, len(rows))
				for _, r := range rows {
					if (a.fold() || !a.blockedComment(r)) && a.matches(r) {
						visible = append(visible, r)
					}
				}
				if len(visible) == 0 {
					return
				}
				ui.Column().Style(s.Width(s.Fill), s.Padding(6, 10), s.Radius(theme.RadiusSM), s.Background(p.Bg), s.BorderWidth(0, 0, 0, 2), s.BorderColor(p.HairlineStrong)).Children(func() {
					if !a.threaded() || len(visible) == 1 {
						for _, reply := range visible {
							a.visibleComment(reply, c.RPID, 0, p)
						}
						return
					}
					walkReplies(visible, func(reply bili.Comment, depth int) { a.visibleComment(reply, c.RPID, depth, p) })
				})
			})
			link := func(label string, click func()) {
				ui.Text(label).Style(theme.Caption, s.TextColor(p.AccentText), s.Cursor(s.CursorPointer)).OnClick(click)
			}
			if thread != nil && thread.expanded {
				if thread.loading {
					ui.Text("正在加载回复…").Style(theme.Caption)
				} else if thread.more {
					link("加载更多回复", func() { a.expand(c) })
				}
				link("收起回复", func() { thread.expanded = false; next := *b.comments.Peek(); b.comments.Set(&next) })
			} else if c.ReplyCount > 0 {
				link(fmt.Sprintf("展开全部 %d 条回复", c.ReplyCount), func() {
					if thread != nil && thread.page > 0 {
						thread.expanded = true
						next := *b.comments.Peek()
						b.comments.Set(&next)
						return
					}
					a.expand(c)
				})
			}
		})
	})
}

// Group only loaded, visible replies. A filtered or unpaged parent must
// never hide its children. Keep server order among siblings.
func walkReplies(rows []bili.Comment, visit func(bili.Comment, int)) {
	children := make(map[int64][]int)
	for _, r := range rows {
		if r.RPID != 0 {
			children[r.RPID] = nil
		}
	}
	var roots []int
	for i, r := range rows {
		if _, ok := children[r.ParentID]; ok {
			children[r.ParentID] = append(children[r.ParentID], i)
		} else {
			roots = append(roots, i)
		}
	}
	seen := make([]bool, len(rows))
	var walk func(int, int)
	walk = func(i, depth int) {
		if seen[i] {
			return
		}
		seen[i] = true
		visit(rows[i], depth)
		for _, child := range children[rows[i].RPID] {
			walk(child, depth+1)
		}
	}
	for _, i := range roots {
		walk(i, 0)
	}
	for i := range rows {
		if !seen[i] {
			walk(i, 0)
		}
	}
}

// Replies are copy-on-write. A different backing slice means the parent
// needs to be rendered again even when its own counts did not change.
func sameComment(a, b bili.Comment) bool {
	return a.RPID == b.RPID && a.ParentID == b.ParentID &&
		a.Author == b.Author &&
		a.AuthorFace == b.AuthorFace &&
		a.AuthorMID == b.AuthorMID &&
		a.AuthorLevel == b.AuthorLevel &&
		a.TimeUnix == b.TimeUnix &&
		a.Content == b.Content &&
		a.Likes == b.Likes &&
		a.Liked == b.Liked &&
		a.UpLiked == b.UpLiked &&
		a.Pinned == b.Pinned &&
		a.ReplyCount == b.ReplyCount &&
		len(a.Replies) == len(b.Replies) && (len(a.Replies) == 0 || &a.Replies[0] == &b.Replies[0]) &&
		slices.Equal(a.Pictures, b.Pictures) && maps.Equal(a.Emotes, b.Emotes)
}

func (a commentThread) commentRows(p theme.Palette) {
	b := a.state
	// Thread expansion changes independently of the comment payload.
	type row struct {
		comment *bili.Comment
		thread  replyThread
	}
	var previous map[int64]*bili.Comment
	visible := ui.NewMemoFunc(func() []row {
		list := b.comments.Get()
		if list == nil {
			return nil
		}
		next := make(map[int64]*bili.Comment, len(list.items))
		rows := make([]row, 0, len(list.items))
		for _, c := range list.items {
			if !a.matchesThread(c) {
				continue
			}
			ptr := previous[c.RPID]
			if ptr == nil || !sameComment(*ptr, c) {
				ptr = &c
			}
			r := row{comment: ptr}
			next[c.RPID] = ptr
			if thread := b.threads[c.RPID]; thread != nil {
				r.thread = *thread
			}
			rows = append(rows, r)
		}
		previous = next
		if order := b.localOrder.Get(); order != "默认顺序" {
			slices.SortStableFunc(rows, func(x, y row) int {
				l, r := x.comment, y.comment
				if l.Pinned != r.Pinned {
					if l.Pinned {
						return -1
					}
					return 1
				}
				switch order {
				case "点赞最多":
					return cmp.Compare(r.Likes, l.Likes)
				case "回复最多":
					return cmp.Compare(r.ReplyCount, l.ReplyCount)
				}
				return cmp.Compare(l.TimeUnix, r.TimeUnix)
			})
		}
		return rows
	}, slices.Equal[[]row])
	ui.For(visible.Get, func(r row) int64 { return r.comment.RPID }, func(r row) {
		a.visibleComment(*r.comment, 0, 0, p)
	})
	ui.Dynamic(func() {
		list := b.comments.Get()
		if list == nil {
			return
		}
		if list.loading {
			w.CommentSkeleton(p)
			return
		}
		if list.err == nil && len(visible.Get()) == 0 {
			switch {
			case len(list.items) == 0:
				w.EmptyState(p, w.Comments, "暂无评论")
			case strings.TrimSpace(b.search.Get()) != "" || b.filter.Get() != "全部":
				w.EmptyState(p, w.Search, "没有匹配的评论")
			default:
				w.EmptyState(p, w.EyeOff, "评论已全部过滤")
			}
		}
		if list.err != nil || !list.next.Empty() {
			icon, label := w.ChevronDown, "加载更多"
			if list.err != nil {
				icon, label = w.RefreshCw, "评论加载失败，点击重试"
			}
			w.ActionButton(ui.ButtonBase(), icon, label).Style(s.AlignSelf(s.Center), s.Padding(7, 10), s.Cursor(s.CursorPointer), s.TextColor(p.AccentText)).OnClick(func() { a.load(*list) })
		}
	})
}

func (a commentThread) matches(c bili.Comment) bool {
	b := a.state
	switch b.filter.Get() {
	case "只看 UP 主":
		if c.AuthorMID != b.upMID {
			return false
		}
	case "带时间点":
		if len(danmaku.CommentTimes(c.Content, a.duration)) == 0 {
			return false
		}
	}
	q := strings.TrimSpace(b.search.Get())
	return q == "" || strings.Contains(strings.ToLower(c.Author+" "+c.Content), strings.ToLower(q))
}

func timeLinks(text string, duration float64, seek func(time.Duration), p theme.Palette) {
	if seek != nil {
		if times := danmaku.CommentTimes(text, duration); len(times) > 0 {
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
				for _, sec := range times {
					at := seconds(sec)
					w.ActionButton(ui.ButtonBase(), w.Play, stamp(at)).OnClick(func() { seek(at) }).Style(theme.TapMotion(), theme.Caption, theme.Tabular, s.Padding(3, 6), s.Background(p.AccentSoft), s.TextColor(p.AccentText), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer))
				}
			})
		}
	}
}
