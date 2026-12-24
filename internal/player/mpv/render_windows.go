//go:build windows && (amd64 || arm64)

package mpv

import (
	"errors"
	"log"
	"runtime"
	"time"
	"unsafe"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"
)

func (b *Backend) createRenderer(api string) error {
	name := append([]byte(api), 0)
	params := []param{{apiType, unsafe.Pointer(&name[0])}, {}, {}}
	path := "sw-bgra"
	if api == "d3d11" {
		// mpv_d3d11_init_params contains one ID3D11Device*.
		params[1] = param{d3dInit, unsafe.Pointer(&b.gpu.dev)}
		path = "d3d11-shared"
	}
	var ctx uintptr
	code := b.lib.createRender(&ctx, b.handle, &params[0])
	runtime.KeepAlive(&ctx)
	runtime.KeepAlive(params)
	runtime.KeepAlive(name)
	runtime.KeepAlive(b.gpu)
	if err := b.lib.check("create "+api, code); err != nil {
		return err
	}
	b.render = ctx
	b.mu.Lock()
	b.diag.RenderPath = path
	b.mu.Unlock()
	b.lib.callback(ctx, updateCallback, b.id)
	return nil
}

func (b *Backend) freeRenderer() {
	if b.render != 0 {
		b.lib.callback(b.render, 0, 0)
		b.lib.freeRender(b.render)
		b.render = 0
	}
}

func (b *Backend) fallback(cause error) error {
	log.Printf("mpv: switching to software BGRA: %v", cause)
	disableErr := b.property("vid", "no")
	b.picture = ui.VideoPicture{}
	b.mu.Lock()
	b.hasFrame = false
	b.diag.RenderPath = ""
	b.mu.Unlock()
	b.freeRenderer()
	if b.gpu != nil {
		b.gpu.close()
		b.gpu = nil
	}
	if disableErr != nil {
		return disableErr
	}
	if err := b.createRenderer("sw"); err != nil {
		return err
	}
	if err := b.property("hwdec", "no"); err != nil {
		return err
	}
	return b.property("vid", "auto")
}

func dimensions(w, h int) (int, int) {
	if w <= 0 || h <= 0 {
		return 0, 0
	}
	scale := max(1, float64(w)/3840, float64(h)/2160)
	return max(1, int(float64(w)/scale)), max(1, int(float64(h)/scale))
}

func (b *Backend) Frame(time.Time) (ui.VideoPicture, bool, bool) {
	if !b.enter() {
		return ui.VideoPicture{}, false, false
	}
	b.mu.Lock()
	observer := b.onFrame
	b.mu.Unlock()
	// An observer may itself close the player. Release both locks first.
	if observer != nil {
		defer observer()
	}
	defer b.opMu.RUnlock()
	b.frameMu.Lock()
	defer b.frameMu.Unlock()
	b.mu.Lock()
	hasFrame := b.hasFrame
	ready := b.active && b.loaded && !b.diag.AudioOnly && b.failure == nil
	w, h := dimensions(b.diag.Width, b.diag.Height)
	b.mu.Unlock()
	if !ready || w == 0 || b.render == 0 {
		return ui.VideoPicture{}, false, false
	}
	if b.lib.update(b.render)&1 == 0 {
		return b.picture, false, hasFrame
	}
	var pic ui.VideoPicture
	var err error
	if b.gpu != nil {
		pic, err = b.gpu.draw(b, w, h)
		if err != nil {
			if errors.Is(err, errAcquireTimeout) {
				b.acquireTimeouts++
				if b.acquireTimeouts < 5 {
					return b.picture, false, hasFrame
				}
			}
			b.fail(b.fallback(err))
			return ui.VideoPicture{}, false, false
		}
	} else {
		pic, err = b.drawSoftware(w, h)
		if err != nil {
			b.fail(err)
			return ui.VideoPicture{}, false, false
		}
	}
	b.lib.swap(b.render)
	b.acquireTimeouts = 0
	b.picture = pic
	b.mu.Lock()
	b.hasFrame = true
	b.mu.Unlock()
	return pic, true, true
}

func (b *Backend) drawSoftware(w, h int) (ui.VideoPicture, error) {
	// Align both pointer and stride for libswscale's SIMD paths.
	stride := uintptr((4*w + 63) &^ 63)
	n := int(stride) * h
	if len(b.pixels) < n+63 {
		b.pixels = make([]byte, n+63)
	}
	offset := int(-uintptr(unsafe.Pointer(&b.pixels[0])) & 63)
	pix := b.pixels[offset : offset+n]
	size := [2]int32{int32(w), int32(h)}
	format := [5]byte{'b', 'g', 'r', '0', 0}
	var block int32
	params := []param{
		{swSize, unsafe.Pointer(&size)}, {swFormat, unsafe.Pointer(&format)},
		{swStride, unsafe.Pointer(&stride)}, {swPointer, unsafe.Pointer(&pix[0])},
		{blockForTarget, unsafe.Pointer(&block)}, {},
	}
	code := b.lib.render(b.render, &params[0])
	runtime.KeepAlive(params)
	runtime.KeepAlive(pix)
	runtime.KeepAlive(b.pixels)
	runtime.KeepAlive(&size)
	runtime.KeepAlive(&format)
	runtime.KeepAlive(&stride)
	runtime.KeepAlive(&block)
	if err := b.lib.check("render sw", code); err != nil {
		return ui.VideoPicture{}, err
	}
	// bgr0's padding byte is unspecified. MyGo expects opaque BGRA.
	for i := 3; i < len(pix); i += 4 {
		pix[i] = 255
	}
	return video.PictureBGRA(pix, int(stride), w, h), nil
}
