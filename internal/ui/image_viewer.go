package ui

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ImageViewerOptions describes one gallery. Load runs in the background.
// Action callbacks receive immutable original bytes, never the scaled preview.
type ImageViewerOptions struct {
	Origin        ui.Point
	Images        []string
	Index         int
	Load          func(context.Context, string) ([]byte, error)
	OnIndex       func(int)
	Save          func(string, []byte)
	SaveAll       func([]string, map[string][]byte)
	Copy          func([]byte)
	External      func(string)
	WindowButtons func()
}

type imageViewer struct {
	ImageViewerOptions
	session             viewerSession
	host                *ui.Context
	index               *ui.Signal[int]
	image               *ui.Signal[*viewerImage]
	original            *ui.Signal[[]byte]
	message             *ui.Signal[string]
	transform           *ui.Signal[imageTransform]
	visible             *ui.Signal[bool]
	stage               ui.Element
	hide, stopLoad      func()
	overTools, dragging bool
	close               func()
}

// ImageViewer is a window-wide modal. The options are read afresh on each open.
func ImageViewer(open *ui.Signal[bool], cache *ImageViewerCache, options func() ImageViewerOptions) {
	ui.DialogBase(open, func(back, panel ui.Element) {
		opts := options()
		if len(opts.Images) == 0 || opts.Load == nil {
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		v := &imageViewer{ImageViewerOptions: opts, host: ui.Current(),
			session: viewerSession{cache: cache, ctx: ctx, load: opts.Load, requests: make(map[string]*imageRequest), decoder: make(chan struct{}, 1)},
			index:   ui.NewSignal(max(0, min(opts.Index, len(opts.Images)-1))),
			image:   ui.NewSignal((*viewerImage)(nil)), message: ui.NewSignal(""),
			original:  ui.NewSignalFunc([]byte(nil), nil),
			transform: ui.NewSignal(imageTransform{}), visible: ui.NewSignal(true),
			close: func() { open.Set(false) },
		}
		back.Style(s.Background(s.Hex("#101116")))
		panel.Label("图片预览").Style(theme.FadeMotion(), s.Size(s.Fill), s.Overflow(s.Clip), s.TextColor(theme.OnDark.Text)).
			OnPointerMove(func(_, _ float32) { v.wake() }).OnClick(v.close)
		v.load()
		v.canvas()
		v.shortcuts()
		ui.Show(v.visible.Get, v.controls)
		ui.OnCleanup(func() {
			cancel()
			if v.stopLoad != nil {
				v.stopLoad()
			}
			if v.hide != nil {
				v.hide()
			}
			// Return the displayed picture last so it has eviction priority.
			v.session.keep(v.Images[v.index.Peek()])
			v.session.keep()
		})
	})
}

func (v *imageViewer) load() {
	if v.stopLoad != nil {
		v.stopLoad()
	}
	v.dragging = false
	v.transform.Set(imageTransform{})
	v.message.Set("")
	i, n := v.index.Peek(), len(v.Images)
	raw, prev, next := v.Images[i], v.Images[(i+n-1)%n], v.Images[(i+1)%n]
	r := v.session.request(raw)
	v.session.keep(raw, prev, next)
	show := func(img *viewerImage) {
		v.original.Set(r.data)
		v.image.Set(img)
		v.wake()
		for _, url := range []string{prev, next} {
			if url != "" && url != raw {
				v.session.request(url)
			}
		}
	}
	if r.preview != nil {
		show(r.preview)
		return
	}
	v.image.Set(nil)
	v.original.Set(nil)
	ctx, cancel := context.WithCancel(v.session.ctx)
	v.stopLoad = cancel
	v.wake()
	go func() {
		img, err := v.session.decode(ctx, r)
		if ctx.Err() != nil {
			return
		}
		v.host.Post(func() {
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				// Saving the source still works if the preview decoder cannot display it.
				v.original.Set(r.data)
				if len(r.data) > 0 {
					v.message.Set("无法预览此图片，可保存原图或在浏览器中打开")
				} else {
					v.message.Set("图片加载失败")
				}
				r.cancel()
				delete(v.session.requests, raw)
				return
			}
			r.preview = img
			show(img)
		})
	}()
}

func (v *imageViewer) pick(index int) {
	n := len(v.Images)
	index = (index + n) % n
	if index == v.index.Peek() {
		return
	}
	v.index.Set(index)
	if v.OnIndex != nil {
		v.OnIndex(index)
	}
	v.load()
}

func (v *imageViewer) wake() {
	v.visible.Set(true)
	if v.hide != nil {
		v.hide()
	}
	v.hide = v.host.After(2700*time.Millisecond, func() {
		if !v.overTools && !v.dragging && v.image.Peek() != nil {
			v.visible.Set(false)
		}
	})
}

func (v *imageViewer) hover(in bool) { v.overTools = in; v.wake() }

func (v *imageViewer) frame() imageFrame {
	r := v.stage.Bounds()
	img := v.image.Peek()
	if img == nil {
		return imageFrame{1, 1, 1, 1}
	}
	return imageFrame{max(1, r.W), max(1, r.H), img.width, img.height}
}

func (v *imageViewer) zoom(x, y, factor float32) {
	if v.image.Peek() == nil {
		return
	}
	f, t := v.frame(), v.transform.Peek()
	v.transform.Set(f.zoom(t, x, y, f.bounded(t).scale*factor))
	v.wake()
}

func (v *imageViewer) actual(x, y float32) {
	if v.image.Peek() == nil {
		return
	}
	f, t := v.frame(), v.transform.Peek()
	actual := 1 / (ui.Untrack(v.host.Scale().Get) * ui.Untrack(v.host.Zoom))
	if math.Abs(float64(f.bounded(t).scale-actual)) < .001 && t.scale != 0 {
		v.fit()
		return
	}
	v.transform.Set(f.zoom(t, x, y, actual))
	v.wake()
}

func (v *imageViewer) fit() { v.transform.Set(imageTransform{}); v.wake() }

func (v *imageViewer) read() {
	if v.transform.Peek().reading {
		v.fit()
		return
	}
	v.transform.Set(v.frame().read())
	v.wake()
}

func (v *imageViewer) canvas() {
	v.stage = ui.Box().Label("完整图片").Style(s.Position(s.Absolute), s.Insets(0), s.Overflow(s.Clip), center)
	if !theme.ReduceMotion.Peek() && v.Origin != (ui.Point{}) {
		win := v.host.Size().Peek()
		origin := s.Pose(s.Transform{X: v.Origin.X - win.Width/2, Y: v.Origin.Y - win.Height/2, ScaleX: .22, ScaleY: .22})
		v.stage.Style(s.Enter(origin, s.Opacity(.15)), s.Exit(origin, s.Opacity(0)), ui.Animate(ui.Untrack(theme.TransitionTabOpen)))
	}
	size := v.stage.Size()
	v.stage.Children(func() {
		ui.DynamicOn(v.image.Get, func(img *viewerImage) {
			if img == nil {
				ui.DynamicOn(v.message.Get, func(msg string) {
					if msg == "" {
						ui.Text("正在加载图片…").Style(theme.Body, s.TextColor(theme.OnDark.TextSecondary))
					} else {
						ui.Column().Style(center, s.Gap(12)).Children(func() {
							ui.Text(msg).Style(theme.Body, s.TextColor(theme.OnDark.Text))
							ui.Button("重新加载").OnClick(v.load)
						})
					}
				})
				return
			}
			ui.Image(img.bitmap).Fit(ui.Contain).Label("预览图像").Style(theme.ContentFade(), s.Position(s.Absolute), s.Dynamic(func() s.Attr {
				z := size.Get()
				f := imageFrame{max(1, z.Width), max(1, z.Height), img.width, img.height}
				r := f.rect(v.transform.Get())
				return s.Of(s.Left(s.Offset(r.X)), s.Top(s.Offset(r.Y)), s.Width(r.W), s.Height(r.H))
			}))
		})
	})
	v.stage.OnScroll(func(e ui.ScrollEvent) bool {
		if v.image.Peek() == nil || e.DY == 0 {
			return true
		}
		f, t := v.frame(), v.transform.Peek()
		if t.reading && e.Mods&ui.Ctrl == 0 {
			v.visible.Set(false)
			t.y -= e.DY
			v.transform.Set(f.bounded(t))
		} else {
			v.zoom(e.X, e.Y, float32(math.Pow(1.2, float64(max(-1, min(1, -e.DY/40))))))
		}
		return true
	})
	var start ui.Point
	var from imageTransform
	var pressed, inside bool
	var pending func()
	cancelRead := func() {
		if pending != nil {
			pending()
			pending = nil
		}
	}
	ui.OnCleanup(cancelRead)
	v.stage.OnPointer(func(e ui.PointerEvent) {
		if e.Button != 0 && e.Kind != ui.PointerCancel {
			return
		}
		f := v.frame()
		switch e.Kind {
		case ui.PointerPress:
			cancelRead()
			v.wake()
			pressed = true
			start = ui.Point{X: e.X, Y: e.Y}
			from = f.bounded(v.transform.Peek())
			r := f.rect(from)
			inside = v.image.Peek() != nil && e.X >= r.X && e.X <= r.X+r.W && e.Y >= r.Y && e.Y <= r.Y+r.H
			if inside && e.Clicks == 2 {
				pressed = false
				v.actual(e.X, e.Y)
			}
		case ui.PointerMove:
			if !pressed {
				return
			}
			dx, dy := e.X-start.X, e.Y-start.Y
			if !v.dragging && dx*dx+dy*dy < 16 {
				return
			}
			v.dragging = true
			if inside {
				t := from
				t.x += dx
				t.y += dy
				v.transform.Set(f.bounded(t))
			}
		case ui.PointerRelease:
			if pressed && !v.dragging {
				if !inside {
					v.close()
				} else if f.long() {
					image, current := v.image.Peek(), v.transform.Peek()
					pending = v.host.After(260*time.Millisecond, func() {
						pending = nil
						if image == v.image.Peek() && current == v.transform.Peek() {
							v.read()
						}
					})
				}
			}
			pressed, v.dragging = false, false
			v.wake()
		case ui.PointerCancel:
			pressed, v.dragging = false, false
		}
	})
}

func (v *imageViewer) save() {
	if data := v.original.Peek(); len(data) > 0 && v.Save != nil {
		v.Save(v.Images[v.index.Peek()], data)
	}
}

func (v *imageViewer) copy() {
	if v.image.Peek() != nil && v.Copy != nil {
		v.Copy(v.original.Peek())
	}
}

func (v *imageViewer) shortcuts() {
	ui.Shortcut(0, ui.KeyLeft, func() { v.pick(v.index.Peek() - 1) })
	ui.Shortcut(0, ui.KeyRight, func() { v.pick(v.index.Peek() + 1) })
	ui.Shortcut(ui.Ctrl, ui.KeyS, v.save)
	ui.Shortcut(ui.Ctrl, ui.KeyC, v.copy)
	ui.Shortcut(ui.Ctrl, ui.Key0, v.fit)
	ui.Shortcut(ui.Ctrl, ui.KeyEqual, v.zoomButton(1.2))
	ui.Shortcut(ui.Ctrl, ui.KeyMinus, v.zoomButton(1/1.2))
}

func (v *imageViewer) zoomButton(factor float32) func() {
	return func() {
		f := v.frame()
		v.zoom(f.w/2, f.h/2, factor)
	}
}

var (
	viewerSave  = glyph("M12 3v12m-5-5 5 5 5-5M4 15v4a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-4")
	viewerCopy  = glyph("M9 9h12v12H9zM15 6V3H3v12h3")
	viewerWidth = glyph("M3 4v16M21 4v16M6 12h12M9 9l-3 3 3 3M15 9l3 3-3 3")
)

func (v *imageViewer) controls() {
	p := theme.OnDark
	bg := s.RGBA(29, 31, 38, .94)
	border := s.RGBA(255, 255, 255, .15)
	highlight := s.Background(p.SurfaceActive)
	button := s.Of(theme.HoverMotion(), s.TextColor(p.Text), s.Radius(theme.RadiusPill), s.Hover(highlight), s.Focused(highlight))
	floating := s.Of(button, s.Position(s.Absolute), s.Size(40), s.Background(bg), s.BorderWidth(1), s.BorderColor(border))
	n := len(v.Images)
	ui.Row().Style(theme.FadeMotion(), s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Height(48), s.PaddingLeft(12), s.Align(s.Center), s.Gap(12)).OnHover(v.hover).Children(func() {
		IconButton(ChevronLeft, "关闭图片", v.close, button, s.Size(34), s.Background(p.BadgeBg))
		if n > 1 {
			ui.Text(func() string { return fmt.Sprintf("%d / %d", v.index.Get()+1, n) }).Style(theme.Body, theme.Tabular, s.TextColor(p.Text))
		}
		ui.Spacer().DragWindow().Style(s.Height(s.Fill))
		if v.WindowButtons != nil {
			v.WindowButtons()
		}
	})
	longImage := func() bool { img := v.image.Get(); return img != nil && img.height > 2*img.width }
	ui.Show(longImage, func() {
		passive := func(float32, float32, ui.Rect) bool { return false }
		ui.Row().HitTest(passive).Style(s.Position(s.Absolute), s.Top(15), s.Left(146), s.Right(146), center, s.Overflow(s.Clip)).Children(func() {
			ui.Text(func() string {
				if v.transform.Get().reading {
					return "滚轮上下阅读 · 单击还原"
				}
				return "单击长图按窗口宽度阅读"
			}).HitTest(passive).Style(theme.Caption, s.MaxLines(1), s.TextColor(p.TextSecondary))
		})
	})
	if n > 1 {

		IconButton(ChevronLeft, "上一张", func() { v.pick(v.index.Peek() - 1) }, floating, s.Left(18), s.Top(s.Percent(50)), s.Y(-20)).MaterialFunc(theme.ControlMaterial).OnHover(v.hover)
		IconButton(ChevronRight, "下一张", func() { v.pick(v.index.Peek() + 1) }, floating, s.Right(18), s.Top(s.Percent(50)), s.Y(-20)).MaterialFunc(theme.ControlMaterial).OnHover(v.hover)
	}
	ui.Column().Style(theme.FadeMotion(), s.Position(s.Absolute), s.Bottom(16), s.Left(0), s.Right(0), s.Align(s.Center), s.Gap(12)).Children(func() {
		if n > 1 {
			v.thumbnails()
		}
		ui.Row().Label("图片工具栏").MaterialFunc(theme.ControlMaterial).OnHover(v.hover).OnPointer(func(ui.PointerEvent) {}).Style(s.Gap(3), s.Padding(5, 9), s.Radius(theme.RadiusPill), s.Background(bg), s.BorderWidth(1), s.BorderColor(border), s.Align(s.Center)).Children(func() {
			sep := func() { ui.Box().Style(s.Size(1, 18), s.Margin(0, 5), s.Background(border)) }
			IconButton(Minus, "缩小", v.zoomButton(1/1.2), button)
			size := v.stage.Size()
			ui.ButtonBase().Label("原始大小").Tooltip("原始大小 / 适应窗口").OnClick(func() { f := v.frame(); v.actual(f.w/2, f.h/2) }).Style(button, center, s.Cursor(s.CursorPointer), s.Width(62), s.Height(32)).Children(func() {
				ui.Text(func() string {
					img := v.image.Get()
					if img == nil {
						return "—"
					}
					z := size.Get()
					f := imageFrame{max(1, z.Width), max(1, z.Height), img.width, img.height}
					return fmt.Sprintf("%.0f%%", 100*f.bounded(v.transform.Get()).scale*v.host.Scale().Get()*v.host.Zoom())
				}).Style(theme.Caption, theme.Tabular, s.TextColor(p.Text))
			})
			IconButton(Plus, "放大", v.zoomButton(1.2), button)
			IconButton(Maximize2, "适应窗口", v.fit, button)
			ui.Show(longImage, func() {
				IconButton(viewerWidth, "长图阅读", v.read, button, s.When(func() bool { return v.transform.Get().reading }, s.Background(s.Palette.Accent)))
			})
			if v.Copy != nil || v.Save != nil || v.External != nil {
				sep()
			}
			if v.Copy != nil {
				IconButton(viewerCopy, "复制图片", v.copy, button).Disabled(func() bool { return v.image.Get() == nil })
			}
			if v.Save != nil {
				IconButton(viewerSave, "保存原图", v.save, button).Disabled(func() bool { return len(v.original.Get()) == 0 })
			}
			if v.SaveAll != nil && len(v.Images) > 1 {
				IconButton(viewerSaveAll, "批量保存原图", func() {
					v.SaveAll(v.Images, v.session.originals(v.Images))
				}, button)
			}
			if v.External != nil {
				IconButton(ExternalLink, "浏览器打开原图", func() { v.External(v.Images[v.index.Peek()]) }, button)
			}
		})
	})
}

func (v *imageViewer) thumbnails() {
	n := len(v.Images)
	ui.DynamicOn(func() int { return max(0, min(v.index.Get()-3, n-7)) }, func(start int) {
		ui.Row().OnHover(v.hover).Style(s.Gap(7), s.Align(s.Center)).Children(func() {
			for i := start; i < min(n, start+7); i++ {
				active := func() bool { return v.index.Get() == i }
				ui.ButtonBase().Label(fmt.Sprintf("查看第 %d 张", i+1)).OnClick(func() { v.pick(i) }).Style(theme.TapMotion(),
					s.Size(46), s.Radius(9), s.BorderWidth(2), s.BorderColor(s.RGBA(255, 255, 255, .22)), s.Padding(2), s.Cursor(s.CursorPointer),
					s.Opacity(.67), s.Hover(s.Opacity(1)), s.When(active, s.BorderColor(s.Palette.Accent), s.Opacity(1)),
				).Children(func() {
					if raw := v.Images[i]; raw != "" {
						RemoteImage(raw, 180).Style(s.Radius(5), s.Overflow(s.Clip))
					}
				})
			}
		})
	})
}
