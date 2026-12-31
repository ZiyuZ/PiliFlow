//go:build windows && (amd64 || arm64)

package mpv

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"
	"golang.org/x/sys/windows"
)

var (
	errAcquireTimeout = errors.New("D3D11 keyed mutex unavailable")
	createDevice      = windows.NewLazySystemDLL("d3d11.dll").NewProc("D3D11CreateDevice")
	iidMultithread    = windows.GUID{Data1: 0x9b7e4e00, Data2: 0x342c, Data3: 0x4106, Data4: [8]byte{0xa1, 0x9f, 0x4f, 0x27, 4, 0xf6, 0x89, 0xf0}}
	iidMutex          = windows.GUID{Data1: 0x9d8e1289, Data2: 0xd7b3, Data3: 0x465f, Data4: [8]byte{0x81, 0x26, 0x25, 0x0e, 0x34, 0x9a, 0xf8, 0x5d}}
	iidResource       = windows.GUID{Data1: 0x30961379, Data2: 0x4609, Data3: 0x4a41, Data4: [8]byte{0x99, 0x8e, 0x54, 0xfe, 0x56, 0x7e, 0xe0, 0xc1}}
)

type comObject struct{ vtable *[112]uintptr }

//go:uintptrescapes
func (o *comObject) call(slot int, args ...uintptr) uint32 {
	a := make([]uintptr, 1, len(args)+1)
	a[0] = uintptr(unsafe.Pointer(o))
	hr, _, _ := syscall.SyscallN(o.vtable[slot], append(a, args...)...)
	runtime.KeepAlive(o)
	runtime.KeepAlive(args)
	return uint32(hr)
}

func (o *comObject) release() {
	if o != nil {
		o.call(2)
	}
}

func (o *comObject) query(id *windows.GUID) (*comObject, error) {
	var out *comObject
	hr := o.call(0, uintptr(unsafe.Pointer(id)), uintptr(unsafe.Pointer(&out)))
	runtime.KeepAlive(id)
	runtime.KeepAlive(&out)
	return out, hresult("QueryInterface", hr)
}

func hresult(op string, hr uint32) error {
	if hr != 0 {
		return fmt.Errorf("%s: HRESULT %#x", op, hr)
	}
	return nil
}

// The renderer still publishes just one completed picture. Extra slots
// let the worker rotate away from textures held by the compositor.
const textureSlots = 4

type device struct {
	dev, ctx *comObject
	ring     [textureSlots]slot
	drawn    *slot
	retired  [textureSlots]slot
	next     int
}

type slot struct {
	texture, mutex *comObject
	handle         windows.Handle
	shared         *video.SharedTexture
	w, h           int
}

func newDevice() (*device, error) {
	if err := createDevice.Find(); err != nil {
		return nil, err
	}
	d := new(device)
	const hardware, bgraSupport, sdk = 1, 0x20, 7
	hr, _, _ := createDevice.Call(0, hardware, 0, bgraSupport, 0, 0, sdk, uintptr(unsafe.Pointer(&d.dev)), 0, uintptr(unsafe.Pointer(&d.ctx)))
	runtime.KeepAlive(&d.dev)
	runtime.KeepAlive(&d.ctx)
	if err := hresult("D3D11CreateDevice", uint32(hr)); err != nil {
		d.close()
		return nil, err
	}
	mt, err := d.dev.query(&iidMultithread)
	if err != nil {
		d.close()
		return nil, err
	}
	mt.call(5, 1) // ID3D10Multithread::SetMultithreadProtected
	mt.release()
	return d, nil
}

// A shared texture that is still sampled by the compositor must survive
// until its keyed mutex is returned. A lost device needs no further wait.
func (s *slot) releaseIdle() {
	if s.mutex != nil {
		hr := s.mutex.call(8, 0, 16)
		if hr == 0x102 {
			time.AfterFunc(100*time.Millisecond, s.releaseIdle)
			return
		}
		if hr == 0 {
			_ = s.mutex.call(9, 0)
		}
	}
	s.close()
}
func (s *slot) close() {
	s.mutex.release()
	s.texture.release()
	if s.handle != 0 {
		windows.CloseHandle(s.handle)
	}
	*s = slot{}
}

func (d *device) close() {
	for i := range d.ring {
		d.ring[i].close()
		d.retired[i].close()
	}
	d.ctx.release()
	d.dev.release()
	*d = device{}
}

type textureDesc struct {
	width, height, mips, array, format, samples, quality, usage, bind, cpu, misc uint32
}

// Replace only the next slot. The last picture stays valid during allocation.
func (d *device) target(w, h int) (*slot, error) {
	s := &d.ring[d.next]
	if s.w == w && s.h == h {
		return s, nil
	}
	// Probe the previous generation before allocating its replacement.
	// During resize a busy retired slot should cost only one poll.
	old := &d.retired[d.next]
	if old.mutex != nil {
		if hr := old.mutex.call(8, 0, 0); hr != 0 {
			if hr == 0x102 {
				return nil, errAcquireTimeout
			}
			return nil, hresult("retire texture", hr)
		}
		_ = old.mutex.call(9, 0)
		old.close()
	}
	var next slot
	const (
		bgra8          = 87
		shaderResource = 8
		renderTarget   = 0x20
		keyedMutex     = 0x100
		ntHandle       = 0x800
		sharedRead     = 0x80000000
		sharedWrite    = 1
	)
	desc := textureDesc{width: uint32(w), height: uint32(h), mips: 1, array: 1, format: bgra8, samples: 1, bind: shaderResource | renderTarget, misc: keyedMutex | ntHandle}
	hr := d.dev.call(5, uintptr(unsafe.Pointer(&desc)), 0, uintptr(unsafe.Pointer(&next.texture)))
	runtime.KeepAlive(&desc)
	runtime.KeepAlive(&next.texture)
	if err := hresult("CreateTexture2D", hr); err != nil {
		next.close()
		return nil, err
	}
	var err error
	next.mutex, err = next.texture.query(&iidMutex)
	if err != nil {
		next.close()
		return nil, err
	}
	res, err := next.texture.query(&iidResource)
	if err != nil {
		next.close()
		return nil, err
	}
	defer res.release()
	hr = res.call(13, 0, sharedRead|sharedWrite, 0, uintptr(unsafe.Pointer(&next.handle)))
	runtime.KeepAlive(&next.handle)
	if err := hresult("CreateSharedHandle", hr); err != nil {
		next.close()
		return nil, err
	}
	next.shared = video.ShareTexture(uintptr(next.handle))
	next.w, next.h = w, h
	if s.texture != nil {
		// Keep the previous generation alive for another ring cycle.
		*old = *s
	}
	*s = next
	return s, nil
}

func (d *device) draw(b *Backend, w, h int, presented, pending *slot, timer *player.FrameTimer) (ui.VideoPicture, error) {
	for range d.ring {
		if target := &d.ring[d.next]; target == presented || target == pending {
			d.next = (d.next + 1) % len(d.ring)
			continue
		}
		s, err := d.target(w, h)
		d.next = (d.next + 1) % len(d.ring)
		if errors.Is(err, errAcquireTimeout) {
			continue
		}
		if err != nil {
			return ui.VideoPicture{}, err
		}
		pic, err := d.drawSlot(b, s, w, h, timer)
		if err == nil {
			d.drawn = s
		}
		if !errors.Is(err, errAcquireTimeout) {
			return pic, err
		}
		timer.BusyTexture()
	}
	if err := hresult("GetDeviceRemovedReason", d.dev.call(39)); err != nil {
		return ui.VideoPicture{}, err
	}
	return ui.VideoPicture{}, errAcquireTimeout
}

func (d *device) drawSlot(b *Backend, s *slot, w, h int, timer *player.FrameTimer) (ui.VideoPicture, error) {
	// mpv_d3d11_fbo contains one ID3D11Texture2D*.
	var block int32
	params := []param{{d3dFBO, unsafe.Pointer(&s.texture)}, {blockForTarget, unsafe.Pointer(&block)}, {}}
	// Poll once. A busy surface must not delay trying the next one.
	timer.BeginAcquire()
	acquire := s.mutex.call(8, 0, 0)
	timer.EndAcquire()
	if acquire == 0x102 { // WAIT_TIMEOUT. WAIT_ABANDONED is a real failure.
		return ui.VideoPicture{}, errAcquireTimeout
	}
	if err := hresult("AcquireSync", acquire); err != nil {
		return ui.VideoPicture{}, err
	}
	timer.BeginRender()
	code := b.lib.render(b.render, &params[0])
	timer.EndRender()
	runtime.KeepAlive(params)
	runtime.KeepAlive(&block)
	runtime.KeepAlive(&s.texture)
	d.ctx.call(111) // Flush
	hr := s.mutex.call(9, 0)
	if err := hresult("ReleaseSync", hr); err != nil {
		return ui.VideoPicture{}, err
	}
	if err := hresult("GetDeviceRemovedReason", d.dev.call(39)); err != nil {
		return ui.VideoPicture{}, err
	}
	if err := b.lib.check("render d3d11", code); err != nil {
		return ui.VideoPicture{}, err
	}
	return video.PictureD3D11(s.shared, w, h, nil), nil
}
