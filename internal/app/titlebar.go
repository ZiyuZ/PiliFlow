package app

import (
	"log"
	"math"
	"strconv"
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
		a.open(localVideo(paths[0]), true)
	}
}

const (
	tabGap            = 4
	verticalTabHeight = 38
	newTabSize        = 28
	dragSpace         = 56
)

// Size against the available lane, never the content-sized scroll view.
// Adding a tab must not resize its siblings, even at the overflow boundary.
func tabWidth(width float32) float32 {
	const normal = 176
	if width <= 0 {
		return normal
	}
	full := max(1, int((width+tabGap)/(normal+tabGap)))
	return min(theme.TabMaxWidth, max(theme.TabMinWidth, (width-float32(full)*tabGap)/(float32(full)+.5)))
}

func tabPill(p theme.Palette) s.Attr {
	return s.Of(s.Height(30), s.Padding(0, 8), s.Gap(7), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.TabHoverBg)), s.Focused(s.Background(p.AccentSoft)))
}

func (a *App) titlebar(p theme.Palette, hidden func() bool, rail tabRailLayout) {
	narrow := rail.narrow
	concealed := func() bool { return hidden() && !a.top.Get() }
	ui.Row().OnHover(a.top.Set).Style(s.ZIndex(2), s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(theme.TitleBarHeight), s.PaddingLeft(8),
		s.Gap(4),
		s.Background(p.TitleBarBg), s.TextColor(p.Text),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.Hairline),
		s.When(hidden, s.Shadow(s.BoxShadow{Y: 3, Blur: 10, Color: s.RGBA(0, 0, 0, .20)})),
		s.When(concealed, s.Y(-theme.TitleBarHeight+12),
			s.Opacity(0)), chromeMotion()).MaterialFunc(theme.FloatingChrome(p.Dark, hidden)).Children(func() {
		ui.Row().IgnoreInput(concealed).AccessHidden(concealed).Style(s.Size(s.Fill), s.Gap(4), s.Align(s.Center)).Children(func() {
			ui.Show(func() bool { return narrow() && a.verticalTabs() }, func() {
				ui.ButtonBase().Label("垂直标签列表").Tooltip("展开或收起标签列表").OnClick(func() { rail.open.Set(!rail.open.Peek()) }).Style(tabPill(p), s.NoShrink(true), s.When(rail.open.Get, s.Background(p.AccentSoft))).Children(func() {
					ui.Icon(w.PanelLeft).Style(s.Size(16))
					ui.Text(func() string { return strconv.Itoa(len(a.tabs.Tabs.Get()) - 1) }).Style(theme.Caption, theme.Tabular)
				})
			})
			w.NavButton(p, w.ChevronLeft, "后退（Alt+←）", a.canGoBack, a.goBack)
			w.NavButton(p, w.ChevronRight, "前进（Alt+→）", a.canGoForward, a.goForward)
			ui.DynamicOn(func() bool { return !narrow() && a.verticalTabs() }, func(vertical bool) {
				if vertical {
					a.topNavigation(p)
				} else {
					a.topTabs(p, hidden, rail)
				}
			})
			a.windowButtons(p)
		})
	})
}

func (a *App) browseTab(p theme.Palette, selected s.Attr) ui.Element {
	m := a.tabs
	return ui.ButtonBase().Label("返回浏览页").OnClick(func() { a.jump(m.BrowseSec.Peek()) }).Style(s.Height(30), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.TabHoverBg)), s.Focused(s.Background(p.AccentSoft)),
		ui.Animate(ui.Untrack(theme.TransitionHover)), s.Padding(0, 10), s.Gap(6), s.NoShrink(true),
		s.Justify(s.Center),
		s.When(func() bool { return m.ActiveID.Get() == tabs.BrowseTabID }, selected)).Children(func() {
		ui.DynamicOn(m.BrowseSec.Get, func(sec tabs.BrowseSection) {
			ui.Icon(sections[sec].icon).Style(s.Size(16), s.TextColor(p.TextSecondary), s.When(func() bool { return m.ActiveID.Get() == tabs.BrowseTabID }, s.TextColor(p.AccentText)))
			ui.Text(sections[sec].title).Style(theme.Caption, s.TextColor(p.TextSecondary), s.When(func() bool { return m.ActiveID.Get() == tabs.BrowseTabID }, s.FontWeight(600), s.TextColor(p.Text)))
		})
	})
}

func (a *App) topTabs(p theme.Palette, hidden func() bool, rail tabRailLayout) {
	narrow := rail.narrow
	pill := tabPill(p)
	selected := s.Of(s.Background(p.TabActiveBg), theme.CardShadow)
	ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Height(30), s.Radius(theme.RadiusSM),
		s.When(func() bool { return a.tabs.ActiveID.Get() == tabs.BrowseTabID }, selected)).Children(func() {
		const navWidth, arrowWidth = 120, 26
		a.browseTab(p, s.Of()).Style(s.When(narrow, s.Width(navWidth-arrowWidth-1), s.Padding(0, 6)))
		ui.Show(narrow, func() {
			ui.Box().Style(s.Size(1, 14), s.Background(p.HairlineStrong))
			pages := a.navigationPages()
			window := ui.Current().Size()
			w.PlacedMenuButton(ui.ButtonBase().Label("切换导航分区").Tooltip("切换导航分区"), ui.Placement{Align: s.End, Offset: 4}, func(menu *w.Menu) {
				for _, sec := range pages.Get() {
					hint := ""
					if n := a.badgeCount(sec); n > 99 {
						hint = "99+"
					} else if n > 0 {
						hint = strconv.Itoa(n)
					}
					menu.IconItem(sections[sec].icon, sections[sec].title, hint).Style(s.When(sec == a.tabs.BrowseSec.Get(), s.Background(p.AccentSoft), s.TextColor(p.AccentText))).OnClick(func() { a.selectPage(sec) })
				}
				menu.Separator()
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceAround), s.Align(s.Center)).Children(func() {
					menu.IconAction(w.User, "账号管理").OnClick(func() { a.loginOpen.Set(true) })
					icon, tip, change := a.themeAction(a.cfg.Get().Appearance.Theme)
					menu.IconAction(icon, tip).OnClick(change)
					menu.IconAction(w.Settings, "设置").OnClick(func() { a.selectPage(tabs.SectionSettings) })
				})
			}, s.MinWidth(navWidth), s.Width(navWidth), s.Padding(3), s.MaxHeight(func() float32 { return max(100, window.Get().Height-theme.TitleBarHeight-16) })).Style(s.Size(arrowWidth, 30), s.Cursor(s.CursorPointer), s.Radius(theme.RadiusSM), s.Hover(s.Background(p.TabHoverBg))).Children(func() {
				ui.Icon(w.ChevronDown).Style(s.Size(14), s.TextColor(p.Text))
				a.updateDot(p, 2, 2)
			})
		})
	})
	newTabButton := func() {
		w.IconButton(w.Plus, "新标签页（Ctrl+T）", a.newTab, s.Size(newTabSize), s.NoShrink(true), s.TextColor(p.TextSecondary), s.Hover(s.Background(p.TabHoverBg)))
	}
	ui.DynamicOn(a.verticalTabs, func(vertical bool) {
		if vertical {
			newTabButton()
			w.ContextMenu(ui.Row(), a.tabBarMenu).DragWindow().Style(s.Width(0), s.MinWidth(0), s.Grow(1), s.Height(s.Fill), s.Align(s.Center), s.Padding(0, 8)).Children(func() {
				ui.Text(func() string {
					t, ok := a.tabs.ActiveTab()
					if !ok || t.ID == tabs.BrowseTabID {
						return ""
					}
					return t.Title
				}).Style(s.MinWidth(0), s.Grow(1), s.MaxLines(1), theme.Caption, s.TextColor(p.TextMuted)).TooltipTruncated()
			})
			return
		}
		lane := w.ContextMenu(ui.Row(), a.tabBarMenu).Style(s.Width(0), s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Gap(tabGap))
		size := lane.Size()
		lane.Children(func() {
			available := func() float32 { return max(0, size.Get().Width-newTabSize-dragSpace-2*tabGap) }
			a.tabStrip(p, hidden, available, nil, pill, selected)
			newTabButton()
			ui.Spacer().DragWindow().Style(s.MinWidth(dragSpace), s.Height(s.Fill))
		})
	})
}

// Snap only the horizontal strip. Vertical tabs scroll freely like other lists.
func (a *App) horizontalStrip(strip *ui.TabsParts, activeIndex func() int, hidden func() bool, available func() float32) s.Attr {
	m := a.tabs
	width := func() float32 { return tabWidth(available()) }
	strip.List.Style(s.Width(func() float32 {
		n := len(m.Tabs.Get()) - 1
		return min(available(), max(0, float32(n)*(width()+tabGap)-tabGap))
	}))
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
		cue           *tabCue
	}
	ui.Watch(func() stripLayout {
		return stripLayout{available(), len(m.Tabs.Get()) - 1, activeIndex(), a.tabCue.Get()}
	}, func(l, prev stripLayout) {
		if l.width <= 0 {
			return
		}
		index := l.active
		background := l.cue != nil && l.cue != prev.cue && l.cue.origin == m.ActiveID.Peek()
		if background {
			if ui.Untrack(hidden) {
				return
			}
			for i, tab := range m.Tabs.Peek()[1:] {
				if tab.ID == l.cue.id {
					index = i
					break
				}
			}
		} else if l.width == prev.width && l.active == prev.active && l.count >= prev.count {
			// Appending a tab or expiring a cue must not snap the strip back.
			return
		}
		if index < 0 {
			return
		}
		step := tabWidth(l.width) + tabGap
		x := a.strip.X()
		if target, _, ok := a.strip.Target(); ok {
			x = target
		}
		left := float32(index) * step
		if left >= x-1 && left+step-tabGap <= x+l.width+1 {
			return
		}
		full := max(1, int((l.width+tabGap)/step))
		target := left
		if left > x {
			target = float32(max(0, index-full+1)) * step
		}
		if prev.width > 0 && !theme.ReduceMotion.Peek() {
			a.strip.ScrollTo(target, 0, ui.Animation{Duration: 145 * time.Millisecond, Ease: ui.EaseOut})
		} else {
			a.strip.ScrollTo(target, 0)
		}
	})

	strip.List.TrackScroll(a.strip).OnScroll(w.StripWheel(a.strip, func() float32 { return ui.Untrack(width) + tabGap })).Style(s.Height(s.Fill), s.NoShrink(false), s.Shrink(1), s.Overflow(s.ScrollX))
	return s.Of(s.MinWidth(theme.TabMinWidth), s.MaxWidth(theme.TabMaxWidth), s.Width(width), s.PaddingRight(4))
}

func (a *App) tabStrip(p theme.Palette, hidden func() bool, available func() float32, compact func() bool, pill, selected s.Attr) {
	m := a.tabs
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

	vertical := compact != nil
	thumbnails := ui.NewMemo(func() bool { return vertical && a.cfg.Get().Appearance.ShowTabThumbnails })
	var itemSize s.Attr
	if vertical {
		strip.List.TrackScroll(a.verticalStrip).Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Width(s.Fill), s.Height(0), s.Grow(1), s.MinHeight(0), s.NoShrink(false), s.Overflow(s.Scroll))
		itemSize = s.Of(s.Width(s.Fill), s.Height(verticalTabHeight), s.Padding(0, 4), s.When(func() bool { return !thumbnails.Get() && !compact() }, s.PaddingLeft(11)))
	} else {
		itemSize = a.horizontalStrip(strip, activeIndex, hidden, available)
	}
	view := strip.List.Size()
	showProgress := ui.NewMemo(func() bool { return a.cfg.Get().Appearance.ShowTabProgress })
	if !vertical {
		ui.Watch(showProgress.Get, func(show, _ bool) { strip.List.Scrollbars(!show) })
	}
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
	strip.List.Label("视频标签页").OnChange(func() {
		i, list := selectedIdx.Peek(), m.Tabs.Peek()
		if i >= 0 && i+1 < len(list) && list[i+1].ID != m.ActiveID.Peek() {
			a.activate(list[i+1].ID)
		}
	}).ScrollbarStyle(ui.ScrollbarStyle{TrackWidth: 3, ThumbWidth: 3}).Style(s.Gap(tabGap)).Children(func() {
		type label struct {
			id    tabs.TabID
			title string
			kind  tabs.TabKind
			cover string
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
				l := label{id: t.ID, title: title, kind: t.Kind}
				if vertical {
					if t.Video != nil {
						l.cover = t.Video.CoverURL
					}
					if t.User != nil {
						l.cover = t.User.Face
					}
				}
				out = append(out, l)
			}
			return out
		}, func(l label) tabs.TabID { return l.id }, func(l label) {
			active := func() bool { return m.ActiveID.Get() == l.id }
			highlight := func() bool {
				cue := a.tabCue.Get()
				return cue != nil && cue.id == l.id && m.ActiveID.Get() == cue.origin
			}
			closing := func() bool { _, ok := a.pendingTabClose.Get()[l.id]; return ok }
			el := w.ContextMenu(strip.Tab().Group().Label("切换到"+l.title), a.tabMenu(l.id)).Style(pill,
				itemSize, s.Shrink(0),
				s.When(highlight, s.Background(p.Accent.Alpha(.21))),
				s.Checked(selected),
				tabMotion(vertical))
			if vertical {
				ui.Effect(func() {
					if (active() || highlight() && !hidden()) && view.Get().Height > 0 {
						opts := ui.ScrollIntoViewOptions{NearestContainer: true}
						if !theme.ReduceMotion.Peek() {
							opts.Animation = &ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut}
						}
						el.ScrollIntoView(opts)
					}
				})
			}
			titleStyle := s.Of(s.TextColor(p.TextSecondary), s.When(active, s.TextColor(p.Text), s.FontWeight(600)), s.When(highlight, s.TextColor(p.AccentText)), s.Width(0), s.Grow(1), s.MinWidth(0), s.MaxLines(1))
			el.Children(func() {
				if l.kind == tabs.KindVideo {
					ui.Show(showProgress.Get, func() { a.tabProgress(p, l.id, closing) })
					a.tabCloseFeedback(p, l.id, compact)
				}
				if vertical {
					ui.Show(thumbnails.Get, func() { a.tabThumbnail(p, l.id, l.kind, l.cover, compact) })
					ui.Show(func() bool { return compact() && !thumbnails.Get() }, func() {
						ui.Text(l.title).Style(theme.Micro, titleStyle).TooltipTruncated()
					})
				}
				content := func() {
					ui.Show(func() bool { return m.PlayingID.Get() == l.id }, func() {
						ui.DynamicOn(a.ctrl.Muted.Get, func(muted bool) {
							if muted {
								w.IconButton(w.VolumeX, "取消静音", a.ctrl.ToggleMute, s.Size(22), s.TextColor(p.Accent))
								return
							}
							ui.Show(func() bool { return !active() }, func() {
								w.IconButton(w.Volume2, "将此标签页静音", a.ctrl.ToggleMute, s.Size(22), s.TextColor(p.Accent))
							})
						})
					})
					if !vertical && l.kind == tabs.KindUser {
						ui.Icon(w.User).Style(s.Size(14), s.TextColor(p.TextMuted))
					}
					ui.Text(l.title).Style(theme.Caption, titleStyle).TooltipTruncated()
					strip.CloseButton().Label("关闭"+l.title).Tooltip(func() string {
						if closing() {
							return "点击立即关闭，切回此页可取消自动关闭"
						}
						return ""
					}).Style(s.Size(22),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.Radius(theme.RadiusXS),
						s.Opacity(0), s.GroupHover(s.Opacity(1)), s.Focused(s.Opacity(1)),
						s.When(active,
							s.Opacity(1)),
						s.Hover(s.Background(p.TabHoverBg)),
						ui.Animate(ui.Untrack(theme.TransitionTab))).Children(func() {
						ui.Icon(w.X).Style(s.Size(13), s.TextColor(p.TextSecondary))
					})
				}
				if vertical {
					ui.Show(func() bool { return !compact() }, content)
				} else {
					content()
				}
			})
		})
	})
}

func tabMotion(vertical bool) s.Attr {
	t := ui.Untrack(theme.TransitionTabOpen)
	t.Position = t.Pose
	if t.Pose {
		t.Animation = ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut}
		t.ExitDuration = 120 * time.Millisecond
	}
	if vertical {
		return s.Of(ui.Animate(t), s.Enter(s.X(-9), s.Opacity(0)), s.Exit(s.X(-14), s.Opacity(0)))
	}
	return s.Of(ui.Animate(t), s.Enter(s.Y(5), s.Scale(.95), s.Opacity(.35)), s.Exit(s.Y(-7), s.Scale(.94), s.Opacity(0)))
}

func (a *App) windowButtons(p theme.Palette) {
	// A pointer click must not turn the next Space into another window command.
	ui.Row().KeepFocus().Style(s.Height(s.Fill)).Children(func() {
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
}
