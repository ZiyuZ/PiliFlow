package app

import (
	"log"
	"math"
	"path/filepath"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) openFile() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "打开本地视频", Parent: a.win, Filters: []mygo.FileFilter{{Name: "视频文件", Extensions: []string{"mp4", "mkv", "webm"}}}})
	if err != nil {
		log.Print(err)
		return
	}
	if len(paths) > 0 {
		path := paths[0]
		a.open(tabs.VideoSnapshot{ID: path, Title: filepath.Base(path), LocalPath: path, Author: "本地视频"}, true)
	}
}

const tabGap = 4

// When the strip overflows, fit whole tabs and exactly half of the next.
func tabWidth(width float32, count int) float32 {
	const normal = 176
	if width <= 0 || float32(count)*(normal+tabGap)-tabGap <= width {
		return normal
	}
	full := max(1, int((width+tabGap)/(normal+tabGap)))
	return min(theme.TabMaxWidth, max(theme.TabMinWidth, (width-float32(full)*tabGap)/(float32(full)+.5)))
}

func (a *App) titlebar(p theme.Palette, hidden func() bool) {
	m := a.tabs
	ui.Row().OnHover(a.top.Set).Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(theme.TitleBarHeight), s.PaddingLeft(8),
		s.Gap(4),
		s.Background(p.TitleBarBg),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.Hairline),
		s.When(func() bool { return hidden() && !a.top.Get() }, s.Y(-theme.TitleBarHeight+12),
			s.Opacity(0)), chromeMotion()).Children(func() {
		navButton := func(icon *ui.SVG, label string, enabled func() bool, click func()) {
			disabled := func() bool { return !enabled() }
			w.IconButton(icon, label, click, s.Size(26), s.Shrink(0), s.TextColor(p.TextSecondary), s.Radius(theme.RadiusSM), s.When(disabled, s.Opacity(.35))).Disabled(disabled)
		}
		navButton(w.ChevronLeft, "后退 (Alt+←)", a.canGoBack, a.goBack)
		navButton(w.ChevronRight, "前进 (Alt+→)", a.canGoForward, a.goForward)
		pill := s.Of(s.Height(30), s.Padding(0, 8), s.Gap(7), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.TabHoverBg)), ui.Animate(ui.Untrack(theme.TransitionTab)))
		selected := s.Of(s.Background(p.TabActiveBg), theme.CardShadow)
		ui.ButtonBase().Label("返回浏览").OnClick(func() { a.jump(m.BrowseSec.Peek()) }).Style(pill,
			s.Padding(0, 10), s.Gap(6), s.NoShrink(true),
			s.Justify(s.Center),
			s.When(func() bool { return m.ActiveID.Get() == tabs.BrowseTabID }, selected)).Children(func() {
			ui.DynamicOn(m.BrowseSec.Get, func(sec tabs.BrowseSection) {
				ui.Icon(sections[sec].icon).Style(s.Size(16), s.TextColor(p.AccentText))
				ui.Text(sections[sec].title).Style(theme.Body, s.FontWeight(600))
			})
		})
		activeIndex := func() int {
			id := m.ActiveID.Get()
			for i, t := range m.Tabs.Get()[1:] {
				if t.ID == id {
					return i
				}
			}
			return -1
		}
		selectedIdx := ui.NewSignal(ui.Untrack(activeIndex))
		ui.Watch(activeIndex, func(i, _ int) { selectedIdx.Set(i) })
		strip := ui.TabsBase(selectedIdx)
		size := strip.List.Size()
		width := func() float32 { return tabWidth(size.Get().Width, len(m.Tabs.Get())-1) }
		// Trackpads and scrollbar drags move freely, then settle at a tab edge.
		ctx := ui.Current()
		ui.Effect(func() {
			x, limit := a.strip.X(), a.strip.MaxX()
			if x <= 0 || x >= limit || a.strip.Scrolling() {
				return
			}
			step := width() + tabGap
			target := float32(math.Round(float64(x/step))) * step
			if limit-x < float32(math.Abs(float64(target-x))) {
				target = limit
			}
			if math.Abs(float64(target-x)) > 1 {
				ui.OnCleanup(ctx.After(150*time.Millisecond, func() {
					if theme.ReduceMotion.Peek() {
						a.strip.ScrollTo(target, 0)
					} else {
						a.strip.ScrollTo(target, 0, theme.AnimTab)
					}
				}))
			}
		})
		type stripLayout struct {
			width         float32
			count, active int
		}
		ui.Watch(func() stripLayout {
			return stripLayout{size.Get().Width, len(m.Tabs.Get()) - 1, activeIndex()}
		}, func(l, _ stripLayout) {
			if l.width <= 0 {
				return
			}
			step := tabWidth(l.width, l.count) + tabGap
			first := int(math.Round(float64(a.strip.X() / step)))
			full := max(1, int((l.width+tabGap)/step))
			if l.active >= 0 {
				first = max(l.active-full+1, min(first, l.active))
			}
			a.strip.ScrollTo(float32(first)*step, 0)
		})
		strip.Reorder(func(from, to int) {
			// MyGo reports an insertion gap. Move takes the final index after removal.
			if to > from {
				to--
			}
			m.Move(from+1, to+1)
		})
		strip.OnClose(func(i int) {
			if list := m.Tabs.Peek(); i >= 0 && i < len(list)-1 {
				a.closeTab(list[i+1].ID)
			}
		})
		strip.List.Label("视频标签").OnChange(func() {
			i, list := selectedIdx.Peek(), m.Tabs.Peek()
			if i >= 0 && i+1 < len(list) && list[i+1].ID != m.ActiveID.Peek() {
				a.activate(list[i+1].ID)
			}
		}).ScrollbarStyle(ui.ScrollbarStyle{TrackWidth: 3, ThumbWidth: 3}).TrackScroll(a.strip).OnScroll(func(ev ui.ScrollEvent) bool {
			if ev.DX != 0 || ev.DY == 0 || a.strip.MaxX() == 0 {
				return false
			}
			x := a.strip.X()
			if target, _, ok := a.strip.Target(); ok {
				x = target
			}
			if ev.Precise {
				x += ev.DY
			} else {
				step := ui.Untrack(width) + tabGap
				if ev.DY > 0 {
					x = (float32(math.Floor(float64(x/step+.001))) + 1) * step
				} else {
					x = (float32(math.Ceil(float64(x/step-.001))) - 1) * step
				}
			}
			x = min(a.strip.MaxX(), max(0, x))
			if ev.Precise || theme.ReduceMotion.Peek() {
				a.strip.ScrollTo(x, 0)
			} else {
				a.strip.ScrollTo(x, 0, theme.AnimTab)
			}
			return true
		}).Style(s.Height(s.Fill), s.NoShrink(false), s.Shrink(1), s.Overflow(s.ScrollX), s.Gap(tabGap)).Children(func() {
			type label struct {
				id    tabs.TabID
				title string
				user  bool
			}
			ui.For(func() []label {
				list := m.Tabs.Get()
				out := make([]label, 0, len(list))
				for _, t := range list[1:] {
					title := t.Title
					// Keep search terms out of the persisted session and link targets
					// out of the tab strip.
					if t.Kind == tabs.KindNewTab {
						if d := a.searchTab(t.ID).state.Get(); d != nil && keyword(d.query) {
							title = "搜索 · " + d.query
						}
					}
					out = append(out, label{t.ID, title, t.Kind == tabs.KindUser})
				}
				return out
			}, func(l label) tabs.TabID { return l.id }, func(l label) {
				active := func() bool { return m.ActiveID.Get() == l.id }
				el := strip.Tab().Group().Label("切换到"+l.title).Tooltip(l.title).PopoverMenu(a.tabMenu(l.id)).Style(pill,
					s.MinWidth(theme.TabMinWidth),
					s.MaxWidth(theme.TabMaxWidth),
					s.Width(width), s.Shrink(0), s.PaddingRight(4),
					s.Checked(selected),
					s.Enter(s.X(14), s.Scale(.94),
						s.Opacity(0)),
					s.Exit(s.Y(-7),
						s.Opacity(0)))
				el.Children(func() {
					ui.Show(func() bool { return m.PlayingID.Get() == l.id && !active() }, func() {
						w.IconButton(func() *ui.SVG {
							if a.ctrl.Muted.Get() {
								return w.VolumeX
							}
							return w.Volume2
						}, "切换后台静音", a.ctrl.ToggleMute, s.Size(22), s.TextColor(p.Accent))
					})
					if l.user {
						ui.Icon(w.User).Style(s.Size(14), s.TextColor(p.TextMuted))
					}
					ui.Text(l.title).Style(theme.Caption, s.TextColor(p.TextSecondary), s.Width(s.Fill), s.MaxLines(1))
					strip.CloseButton().Label("关闭"+l.title).Style(s.Size(22),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.Radius(theme.RadiusXS),
						s.Opacity(0), s.GroupHover(s.Opacity(1)),
						s.When(active,
							s.Opacity(1)),
						s.Hover(s.Background(p.TabHoverBg)),
						ui.Animate(ui.Untrack(theme.TransitionTab))).Children(func() {
						ui.Icon(w.X).Style(s.Size(13),
							s.TextColor(p.TextSecondary))
					})
				})
			})
		})
		w.IconButton(w.Plus, "新标签页 (Ctrl+T)", a.newTab, s.Size(28), s.TextColor(p.TextMuted), s.Hover(s.Background(p.TabHoverBg)))
		ui.Spacer().DragWindow().Style(s.MinWidth(38), s.Height(s.Fill))
		ui.Row().Style(s.Height(s.Fill)).Children(func() {
			button := func(icon *ui.SVG, title string, fn func(), danger bool) ui.Element {
				hover := s.Hover(s.Background(p.TabHoverBg))
				if danger {
					hover = s.Hover(s.Background(p.DangerHover), s.TextColor(p.OverlayText))
				}
				return ui.ButtonBase().Label(title).OnClick(fn).Style(s.Width(46), s.Height(s.Fill),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.TextColor(p.TextSecondary), hover,
					ui.Animate(ui.Untrack(theme.TransitionHover))).Children(func() { ui.Icon(icon).Style(s.Size(15)) })
			}
			button(w.Minus, "最小化", func() { a.win.Minimize() }, false)
			button(w.Square, "最大化或还原", func() {
				if a.win.IsMaximized() {
					a.win.Unmaximize()
				} else {
					a.win.Maximize()
				}
			}, false).MaximizeButton()
			button(w.X, "关闭窗口", func() { a.win.Close() }, true)
		})
	})
}
