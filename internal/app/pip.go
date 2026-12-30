package app

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) closePip() {
	if a.pip != nil {
		a.pip.Close()
	} else {
		a.pipOpen.Set(false)
	}
}

func (a *App) restorePip() {
	if id := a.tabs.PlayingID.Peek(); id != "" {
		a.saveBrowseScroll(true)
		a.tabs.Activate(id)
		a.closeReading()
		a.recordNav(navEntry{tabID: id})
		if b := a.live.Peek(); b != nil && b.isLive() {
			a.connectLiveChat(b)
		}
	}
	a.closePip()
	a.showWindow()
}

func (a *App) togglePip() {
	if a.pip != nil {
		a.restorePip()
		return
	}
	a.setAudio(false)
	a.pipOpen.Set(true)
	win := mygo.NewWindow(mygo.WindowOptions{Title: "PiliFlow · 画中画", AlwaysOnTop: true, TitleBarStyle: mygo.TitleBarHidden, HideWindowButtons: true, StateKey: "pip", Width: 480, Height: 270, MinWidth: 320, MinHeight: 180, Content: ui.View(a.pipView)})
	a.pip = win
	win.OnClosed(func() {
		a.pip = nil
		a.pipOpen.Set(false)
		if a.tabs.ActiveID.Peek() != a.tabs.PlayingID.Peek() && a.tabs.PlayingID.Peek() != "" {
			a.background()
		}
	})
}

func (a *App) pipView() {
	p := ui.Untrack(theme.ResolveCinema)
	ctx := ui.Current()
	a.bindZoom(ctx)
	over := ui.NewSignal(false)
	root := ui.Themed(ui.Untrack(p.Theme)).Style(s.Size(s.Fill), s.Background(p.CinemaBg)).OnHover(over.Set)
	size, scale, hidden := root.Size(), ctx.Scale(), ctx.WindowHidden()
	ui.Effect(func() {
		if !a.pipOpen.Get() {
			return
		}
		a.ctrl.SetVideoHidden(hidden.Get())
		sz := size.Get()
		sc := scale.Get() * ctx.Zoom()
		if sz.Width > 1 && sz.Height > 1 {
			a.ctrl.SetRenderViewport(int(math.Ceil(float64(sz.Width*sc))), int(math.Ceil(float64(sz.Height*sc))))
		}
	})
	a.bindShortcut("mute", a.ctrl.ToggleMute)
	a.bindShortcut("play_pause", a.togglePlaying)
	ui.Shortcut(0, ui.KeyEscape, a.restorePip)
	root.Children(func() {
		ui.Video(a.ctrl.VideoPlayer()).Fit(ui.Contain).Style(s.Size(s.Fill))
		ui.Box().Style(s.Position(s.Absolute), s.Insets(0)).OnClick(a.togglePlaying)
		ui.Show(func() bool { return over.Get() && !a.video(a.tabs.PlayingID.Get()).IsLive && a.ctrl.Duration.Get() > 0 }, func() {
			ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(3), s.Background(p.Hairline)).Children(func() {
				ui.Box().Style(s.Height(s.Fill), s.Width(func() s.Length {
					return s.Percent(min(100, max(0, 100*float32(a.ctrl.Progress.Get())/float32(max(1, a.ctrl.Duration.Get())))))
				}), s.Background(p.Accent))
			})
		})
		ui.Row().KeepFocus().Style(theme.HoverMotion(), s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(42), s.Padding(4), s.Background(p.OverlaySurface), s.When(func() bool { return !over.Get() }, s.Opacity(0))).MaterialFunc(theme.ControlMaterial).Children(func() {
			ui.Spacer().DragWindow().Style(s.Height(s.Fill))
			ui.DynamicOn(func() playControl { return a.playControl(a.tabs.PlayingID.Get()) }, func(control playControl) {
				w.IconButton(control.icon, control.label, func() { a.pressPlayButton(a.tabs.PlayingID.Peek()) }, theme.HintMotion())
			})
			ui.DynamicOn(a.ctrl.Muted.Get, func(muted bool) {
				if muted {
					w.IconButton(w.VolumeX, "取消静音", a.ctrl.ToggleMute)
				} else {
					w.IconButton(w.Volume2, "静音", a.ctrl.ToggleMute)
				}
			})
			w.IconButton(w.Maximize2, "回到主窗口", a.restorePip)
			w.IconButton(w.X, "关闭画中画", a.closePip)
		})
	})
}

func (a *App) screenshot() {
	capture := a.ctrl.PrepareScreenshot()
	id, source := a.tabs.PlayingID.Peek(), a.ctrl.Source.Peek()
	fetchPlayback(a, a.lifetime, func(context.Context) (string, error) {
		dir := os.TempDir()
		if home, err := os.UserHomeDir(); err == nil {
			d := filepath.Join(home, "Pictures", "PiliFlow")
			if os.MkdirAll(d, 0755) == nil {
				dir = d
			}
		}
		path := filepath.Join(dir, "piliflow-"+time.Now().Format("20060102-150405.000")+".png")
		return filepath.Base(path), capture(path)
	}, func(name string, err error) {
		if a.tabs.PlayingID.Peek() != id || a.ctrl.Source.Peek().PathOrURL != source.PathOrURL {
			return
		}
		if err != nil {
			a.toast("截图失败 · " + err.Error())
			return
		}
		a.toast("截图已保存 · " + name)
	})
}
