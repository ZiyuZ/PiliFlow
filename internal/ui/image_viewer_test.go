package ui

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"math"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func viewerTestImage(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func waitViewer(t *testing.T, view *ui.Tester, text string) ui.Rect {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		view.Frame()
		if r, ok := view.Find(text); ok {
			return r
		}
		if time.Now().After(deadline) {
			t.Fatal("missing", text, view.Texts())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestViewerInteractions(t *testing.T) {
	data := viewerTestImage(t, 1600, 900)
	open := ui.NewSignal(true)
	copied, saved := false, false
	view := ui.NewTester(func() {
		ImageViewer(open, func() ImageViewerOptions {
			return ImageViewerOptions{
				Images: []string{"example"},
				Load:   func(context.Context, string) ([]byte, error) { return data, nil },
				Save:   func(url string, b []byte) { saved = url == "example" && bytes.Equal(b, data) },
				Copy:   func(b []byte) { copied = bytes.Equal(b, data) },
			}
		})
	}, 920, 650)
	defer view.Close()
	r := waitViewer(t, view, "预览图像")
	bar := waitViewer(t, view, "图片工具栏")
	if math.Abs(float64(bar.Center().X-460)) > 1 || bar.Y < r.Y+r.H {
		t.Fatal(bar, r)
	}
	view.Key(ui.Ctrl, ui.KeyC)
	view.Key(ui.Ctrl, ui.KeyS)
	if !copied || !saved {
		t.Fatal("actions lost original bytes")
	}
	center := r.Center()
	view.Scroll(center, 0, -40)
	view.Frame()
	if !view.HasExactText("67%") {
		t.Fatal("wheel did not zoom", view.Texts())
	}
	view.PressButton(center, 0, 2)
	view.ReleaseButton(center, 0)
	if !view.HasExactText("100%") {
		t.Fatal("double click", view.Texts())
	}
	before := imageBounds(t, view)
	view.Drag(center, ui.Point{X: center.X + 68, Y: center.Y + 40})
	after := imageBounds(t, view)
	if after.X-before.X != 68 || after.Y-before.Y != 40 {
		t.Fatal("drag", before, after)
	}
	if err := view.Click("适应窗口"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if got := imageBounds(t, view); got != r {
		t.Fatal("reset", r, got)
	}
	view.Key(ui.Ctrl, ui.KeyEqual)
	if !view.HasExactText("67%") {
		t.Fatal("zoom shortcut", view.Texts())
	}
	view.Key(ui.Ctrl, ui.Key0)
	if got := imageBounds(t, view); got != r {
		t.Fatal("keyboard reset", got)
	}
	view.MoveTo(center)
	view.Advance(3 * time.Second)
	if _, ok := view.Find("图片工具栏"); ok {
		t.Fatal("idle controls")
	}
	view.MoveTo(ui.Point{X: center.X + 2, Y: center.Y})
	waitViewer(t, view, "图片工具栏")
	view.ClickAt(ui.Point{X: 4, Y: 4})
	if open.Peek() {
		t.Fatal("blank margin did not dismiss")
	}
	if len(view.Untracked())+len(view.OwnedWrites())+len(view.StaticEffects()) != 0 {
		t.Fatal(view.Untracked(), view.OwnedWrites(), view.StaticEffects())
	}
}

func imageBounds(t *testing.T, view *ui.Tester) ui.Rect {
	t.Helper()
	for _, node := range view.AccessAll() {
		if node.Name == "预览图像" {
			return node.UnclippedBounds
		}
	}
	t.Fatal("no bitmap", view.Texts())
	return ui.Rect{}
}

func TestViewerLongImageAndNavigation(t *testing.T) {
	data := viewerTestImage(t, 160, 960)
	open := ui.NewSignal(true)
	var calls atomic.Int32
	index := 0
	view := ui.NewTester(func() {
		ImageViewer(open, func() ImageViewerOptions {
			return ImageViewerOptions{Images: []string{"mock:first", "mock:second", "mock:third"},
				Load:    func(context.Context, string) ([]byte, error) { calls.Add(1); return data, nil },
				OnIndex: func(i int) { index = i },
			}
		})
	}, 920, 650)
	defer view.Close()
	r := waitViewer(t, view, "预览图像")
	view.ClickAt(r.Center())
	expanded := imageBounds(t, view)
	if expanded.W < 880 || expanded.Y != r.Y || expanded.H < 5000 {
		t.Fatal("reading mode", r, expanded)
	}
	view.Scroll(r.Center(), 0, 96)
	view.Frame()
	if got := imageBounds(t, view); got.Y != expanded.Y-96 || got.W != expanded.W {
		t.Fatal("scroll changed zoom", got)
	}
	if err := view.Click("查看第 3 张"); err != nil {
		t.Fatal(err)
	}
	waitViewer(t, view, "预览图像")
	if index != 2 || imageBounds(t, view).H > 550 {
		t.Fatal("thumbnail did not reset zoom", index)
	}
	view.Key(0, ui.KeyRight)
	waitViewer(t, view, "预览图像")
	if index != 0 || calls.Load() != 3 {
		t.Fatal("prefetch not reused", index, calls.Load())
	}
	view.ClickAt(ui.Point{X: 100, Y: 180})
	if open.Peek() {
		t.Fatal("letterbox did not dismiss")
	}
}

func TestViewerRetryAndCancellation(t *testing.T) {
	data := viewerTestImage(t, 240, 120)
	open := ui.NewSignal(true)
	var requests atomic.Int32
	canceled := make(chan struct{})
	view := ui.NewTester(func() {
		ImageViewer(open, func() ImageViewerOptions {
			return ImageViewerOptions{Images: []string{"mock:slow", "mock:retry"},
				Load: func(ctx context.Context, url string) ([]byte, error) {
					if url == "mock:slow" {
						<-ctx.Done()
						close(canceled)
						return nil, ctx.Err()
					}
					if requests.Add(1) == 1 {
						return nil, errors.New("offline")
					}
					return data, nil
				},
			}
		})
	}, 920, 650)
	defer view.Close()
	view.Frame()
	view.Key(0, ui.KeyRight)
	waitViewer(t, view, "重新加载")
	if err := view.Click("重新加载"); err != nil {
		t.Fatal(err)
	}
	waitViewer(t, view, "预览图像")
	view.Key(0, ui.KeyEscape)
	view.Advance(time.Second)
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("download outlived dialog")
	}
}

func TestImageZoomAnchorAndBounds(t *testing.T) {
	f := imageFrame{800, 500, 1600, 1000}
	z := f.zoom(imageTransform{}, 200, 100, 1)
	r := f.rect(z)
	if r.X != -200 || r.Y != -100 {
		t.Fatal("zoom lost anchor", r)
	}
	z.x, z.y = 9000, -9000
	r = f.rect(z)
	if r.X != 0 || r.Y+r.H != 500 {
		t.Fatal("drag beyond edge", r)
	}
}
