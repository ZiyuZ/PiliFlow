package app

import (
	"fmt"
	"slices"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var loopModes = []string{"off", "single", "list", "shuffle"}
var loopNames = []string{"顺序", "单曲循环", "列表循环", "随机"}
var aspectModes = []string{"auto", "cover", "fill", "16:9", "4:3"}
var aspectNames = []string{"自动", "裁切铺满", "拉伸", "16:9", "4:3"}

func (a *App) syncLoop() {
	on := !a.video(a.tabs.PlayingID.Peek()).IsLive && a.cfg.Peek().Player.LoopMode == "single" && a.sleepTimer.Peek() != -1
	if on != a.ctrl.Loop.Peek() {
		a.ctrl.SetLoop(on)
	}
}

func (a *App) cycleLoop() {
	a.change(func(c *store.Config) {
		c.Player.LoopMode = loopModes[(slices.Index(loopModes, c.Player.LoopMode)+1)%len(loopModes)]
	})
}

func (a *App) toggleAudio() { a.setAudio(!a.audioMode.Peek()) }

func (a *App) setAudio(on bool) {
	if on {
		a.closePip()
	} else {
		a.chapterLoop.Set(-1)
	}
	a.audioMode.Set(on)
	a.ctrl.SetAudioOnly(a.backgroundAudio())
}

func (a *App) chapters() []bili.VideoChapter {
	if b := a.live.Get(); b.isVOD() {
		return b.vod.chapters.Get()
	}
	return nil
}

func activeChapter(ch []bili.VideoChapter, pos float64) int {
	for i := len(ch) - 1; i >= 0; i-- {
		if pos >= ch[i].From {
			return i
		}
	}
	return -1
}

func (a *App) stepChapter(delta int) bool {
	ch := a.chapters()
	if !a.audioMode.Peek() || len(ch) < 2 {
		return false
	}
	i := activeChapter(ch, a.ctrl.Position.Peek().Seconds()) + delta
	if i < 0 || i >= len(ch) {
		return false
	}
	a.chapterLoop.Set(-1)
	a.seek(seconds(ch[i].From))
	return true
}

func (a *App) wrapChapter(pos time.Duration) {
	i := a.chapterLoop.Peek()
	if i < 0 {
		return
	}
	ch := a.chapters()
	if i < len(ch) && ch[i].To > ch[i].From+.15 && pos.Seconds() >= ch[i].To-.15 {
		a.seekWithinChapter(seconds(ch[i].From))
	}
}

type loopRange struct {
	from, to time.Duration
	set      bool
}

func (a *App) rangeMenu(m *w.Menu) {
	r := a.loopRange.Get()
	title := "设置起点 A"
	if r.set {
		title += " · " + stamp(r.from)
	}
	m.Item(title).OnClick(func() {
		a.chapterLoop.Set(-1)
		a.loopRange.Set(loopRange{from: a.ctrl.Position.Peek(), set: true})
		a.toast("起点已设置，请在终点设置 B")
	})
	title = "设置终点 B"
	if r.to > r.from {
		title += " · " + stamp(r.to)
	}
	m.Item(title).Disabled(!r.set).OnClick(func() {
		r.to = a.ctrl.Position.Peek()
		if r.to-r.from < time.Second {
			a.toast("终点应比起点至少晚一秒")
			return
		}
		a.loopRange.Set(r)
		a.seek(r.from)
	})
	m.Item("清除区间").Disabled(!r.set).OnClick(func() { a.picture.Set(pictureView{}); a.loopRange.Set(loopRange{}) })
}
func (a *App) watchModes() {
	hidden := ui.Current().WindowHidden()
	ui.Effect(func() {
		factor := 1.0
		if !a.pipOpen.Get() && (hidden.Get() || a.tabs.ActiveID.Get() != a.tabs.PlayingID.Get()) {
			factor = float64(a.cfg.Get().Player.BackgroundVolume) / 100
		}
		a.ctrl.SetVolumeFactor(factor)
	})
	type mediaPart struct {
		id  tabs.TabID
		cid int64
	}
	ui.Watch(func() mediaPart { id := a.tabs.PlayingID.Get(); return mediaPart{id, a.video(id).CID} }, func(_, _ mediaPart) { a.loopRange.Set(loopRange{}) })
	ui.Watch(func() bool {
		return a.cfg.Get().Player.AutoPlayNext == "queue" && a.cfg.Get().Player.LoopMode == "off" && !a.video(a.tabs.PlayingID.Get()).IsLive
	}, func(ok, _ bool) {
		if !ok && a.sleepTimer.Peek() == -2 {
			a.sleepTimer.Set(0)
		}
	})
	ui.Watch(func() bool {
		r := a.loopRange.Get()
		return r.set && r.to > r.from && a.ctrl.Status.Get() == player.Playing && a.ctrl.Position.Get() >= r.to
	}, func(hit, _ bool) {
		if hit {
			a.seek(a.loopRange.Peek().from)
		}
	})

	ctx := ui.Current()
	ui.Watch(func() time.Duration {
		if a.chapterLoop.Get() < 0 {
			return -1
		}
		return a.ctrl.Position.Get()
	}, func(pos, _ time.Duration) {
		if pos >= 0 {
			a.wrapChapter(pos)
		}
	})
	ui.Watch(a.ctrl.Status.Get, func(st, _ player.BackendStatus) {
		if st == player.Ended {
			id := a.tabs.PlayingID.Peek()
			v := a.video(id)
			if id != "" && a.cfg.Peek().Player.AutoRemoveLater && a.canRecordHistory() && a.auth.Peek().IsSignedIn() && a.startedTab == id && !v.IsLive && !v.IsPGC && queueIndex(a.watchLater.Peek(), v.ID) >= 0 {
				if b := a.live.Peek(); b.isVOD() && b.id == id && !b.isPreview() {
					if d := b.vod.detail.Peek(); d != nil && v.PartIndex+1 >= len(d.Pages) {
						a.removeLibraryItem(tabs.SectionWatchLater, v)
					}
				}
			}
			if a.sleepTimer.Peek() == -2 && id != "" && !v.IsLive && a.nextAt(id, 0) == (nextVideo{}) {
				a.sleepStop = true
				a.sleepTimer.Set(0)
				mygo.App.Quit()
				return
			}
		}
		if st == player.Ended && a.sleepTimer.Peek() == -1 {
			a.expireSleep()
		} else if st == player.Playing {
			a.sleepStop = false
		}
	})
	var deadline time.Time
	var expected int
	var cancel func()
	ui.Watch(a.sleepTimer.Get, func(n, _ int) {
		if cancel != nil {
			cancel()
			cancel = nil
		}
		if n > 0 {
			// Use elapsed time so stalled frames do not extend the timer.
			if n != expected || deadline.IsZero() {
				deadline = ctx.Now().Add(time.Duration(n) * time.Second)
			}
			cancel = ctx.After(time.Second, func() {
				remaining := deadline.Sub(ctx.Now())
				if remaining <= 0 {
					a.expireSleep()
				} else {
					expected = int((remaining + time.Second - 1) / time.Second)
					a.sleepTimer.Set(expected)
				}
			})
		} else {
			deadline = time.Time{}
			expected = 0
		}
	})
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
}

func (a *App) expireSleep() {
	a.sleepStop = true
	a.sleepTimer.Set(0)
	a.userPause()
	a.syncLoop()
	if a.toast != nil {
		a.toast("定时关闭已触发，已暂停播放")
	}
}

func (a *App) sleepMenu(m *w.Menu) {
	for i, n := range []int{0, -1, -2, 900, 1800, 3600} {
		m.Radio([]string{"关闭", "播完当前视频", "连播结束后退出应用", "15 分钟", "30 分钟", "60 分钟"}[i], a.sleepTimer.Get() == n).OnClick(func() {
			if n == -2 && (a.cfg.Peek().Player.AutoPlayNext == "off" || a.cfg.Peek().Player.LoopMode != "off" || a.cfg.Peek().Player.AutoPlayNext == "related" || a.video(a.tabs.PlayingID.Peek()).IsLive) {
				a.toast("请先开启顺序连播并关闭循环")
				return
			}
			if n < 0 {
				a.loopRange.Set(loopRange{})
				a.chapterLoop.Set(-1)
			}
			a.sleepTimer.Set(n)
			a.syncLoop()
		})
	}
}

func (a *App) timerLabel() string {
	n := a.sleepTimer.Get()
	if n == -2 {
		return "连播结束退出"
	}
	if n < 0 {
		return "播完停止"
	}
	if n == 0 {
		return "定时关闭"
	}
	return fmt.Sprintf("定时 %02d:%02d", n/60, n%60)
}

func (a *App) musicStage(id tabs.TabID, p theme.Palette) {
	ui.DynamicOn(func() tabs.VideoSnapshot { return a.video(id) }, func(v tabs.VideoSnapshot) { a.musicContent(v, p) })
}

func (a *App) musicContent(v tabs.VideoSnapshot, p theme.Palette) {
	current := ui.NewMemo(func() int { return activeChapter(a.chapters(), a.ctrl.Progress.Get().Seconds()) })
	ui.Show(func() bool { return !a.cfg.Get().Appearance.LiteMode && v.CoverURL != "" }, func() {
		w.RemoteImage(v.CoverURL, 512).Style(s.Position(s.Absolute), s.Size(s.Fill), s.Opacity(.48))
		ui.Box().Style(s.Position(s.Absolute), s.Size(s.Fill)).Material(theme.Frosted{})
	})
	ui.Row().Style(s.Position(s.Absolute), s.Left(32), s.Right(32), s.Top(12), s.Bottom(114), s.Align(s.Center), s.Justify(s.Center), s.Gap(36)).Children(func() {
		ui.Column().Style(s.Width(314), s.Align(s.Center), s.Gap(9)).Children(func() {
			ui.Box().Style(s.Size(220), s.Radius(18), s.Overflow(s.Clip), theme.OverlayShadow).Children(func() {
				if v.CoverURL != "" {
					w.RemoteImage(v.CoverURL, 512)
				} else {
					w.Cover(card(v))
				}
			})
			ui.Text(v.Title).Style(theme.HUDTitle, s.MaxLines(2), s.TextAlign(s.Center))
			ui.ButtonBase().Label("UP 主空间").OnClick(func() {
				if v.AuthorMID > 0 {
					a.openUser(v.AuthorMID, v.Author, "")
				}
			}).Children(func() { ui.Text(v.Author).Style(theme.Body, s.TextColor(p.Accent)) })
			ui.Text(func() string {
				ch := a.chapters()
				if i := current.Get(); i >= 0 && i < len(ch) {
					return "当前章节：" + ch[i].Content
				}
				return ""
			}).Style(theme.Caption, s.MaxLines(1))
			ui.Row().Style(s.Gap(6)).Children(func() {
				ui.Button("返回视频画面").OnClick(a.toggleAudio)
				if !v.IsLive {
					ui.ButtonBase().Label("播放模式").OnClick(a.cycleLoop).Children(func() {
						ui.Text(func() string { return loopNames[max(0, slices.Index(loopModes, a.cfg.Get().Player.LoopMode))] }).Style(theme.Caption, s.Padding(6))
					})
				}
				w.MenuButton(ui.ButtonBase().Label("定时关闭"), a.sleepMenu).Children(func() { ui.Text(a.timerLabel).Style(theme.Caption, s.TextColor(p.Accent)) })
			})
		})
		ui.Dynamic(func() {
			ch := a.chapters()
			if len(ch) == 0 {
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(408), s.Height(s.Fill), s.MaxHeight(440), s.Padding(16), s.Gap(10), s.Background(p.OverlaySurface), s.Radius(16)).MaterialFunc(func() ui.Material { return theme.PanelMaterial(true) }).Children(func() {
				ui.Text("章节曲目列表").Style(theme.HUDTitle)
				ui.ScrollView().Style(s.Size(s.Fill)).Children(func() {
					for i, c := range ch {
						active := func() bool { return current.Get() == i }
						loop := func() bool { return a.chapterLoop.Get() == i }
						ui.Row().Style(s.Width(s.Fill), s.Radius(8), s.When(active, s.Background(p.OverlayHover))).Children(func() {
							ui.ButtonBase().Label(c.Content).Style(s.Width(0), s.Grow(1), s.Padding(10), s.Gap(10), s.Cursor(s.CursorPointer)).OnClick(func() { a.chapterLoop.Set(-1); a.seek(seconds(c.From)) }).Children(func() {
								ui.Text(stamp(seconds(c.From))).Style(theme.Caption, theme.Tabular, s.TextColor(p.TextMuted))
								ui.Text(c.Content).Style(theme.Body, s.Width(0), s.Grow(1), s.MaxLines(1), s.When(active, s.TextColor(p.Accent)))
							})
							w.IconButton(w.Repeat1, "单段循环", func() {
								if loop() {
									a.chapterLoop.Set(-1)
								} else {
									a.chapterLoop.Set(i)
									a.seekWithinChapter(seconds(c.From))
								}
							}, s.When(loop, s.TextColor(p.Accent)))
						})
					}
				})
			})
		})
	})
}

func (a *App) audioQueue(sec tabs.BrowseSection) {
	var videos []tabs.VideoSnapshot
	if sec == tabs.SectionWatchLater {
		videos = sortedLater(a.watchLater.Peek(), a.watchOrder.Peek())
	} else if f := a.feeds[sec]; f != nil {
		if d := f.state.Peek(); d != nil {
			for _, item := range d.items {
				videos = append(videos, snapshot(item))
			}
		}
	}
	if len(videos) > 0 {
		a.setQueue(sections[sec].title, videos)
		a.setAudio(true)
		a.playQueued(videos[0], false)
	} else {
		a.toast("暂无可播放的视频")
	}
}
