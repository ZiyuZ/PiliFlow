//go:build windows && (amd64 || arm64)

package mpv

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"
)

func TestWindowsPlayback(t *testing.T) {
	path, err := filepath.Abs(filepath.Join("..", "..", "..", ".local", "bin", dllName))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(path); os.IsNotExist(err) {
		t.Skip("local libmpv absent")
	}
	if unsafe.Sizeof(event{}) != 24 || unsafe.Sizeof(param{}) != 16 || unsafe.Sizeof(propertyEvent{}) != 24 || unsafe.Sizeof(textureDesc{}) != 44 {
		t.Fatal("unexpected ABI layout")
	}
	b, err := New(Config{LibraryPath: path})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	v := b.lib.version()
	t.Logf("%s mpv_client_api_version=%d.%d", path, v>>16, v&65535)
	if v>>16 != 2 || b.handle == 0 || b.render == 0 {
		t.Fatal("invalid libmpv initialization")
	}
	if b.gpu != nil {
		t.Log("d3d11 render context initialized")
	} else {
		t.Log("d3d11 unavailable, sw render context initialized")
		if d, err := newDevice(); err == nil {
			defer d.close()
			if _, err := d.target(64, 48); err != nil {
				t.Fatal(err)
			}
		} else {
			t.Logf("D3D11 device unavailable: %v", err)
		}
	}
	// A short planar YUV video, independent of network and external encoders.
	var data bytes.Buffer
	data.WriteString("YUV4MPEG2 W64 H48 F25:1 Ip A1:1 C420jpeg\n")
	for i := 0; i < 75; i++ {
		data.WriteString("FRAME\n")
		data.Write(bytes.Repeat([]byte{byte(140 + i)}, 64*48))
		data.Write(bytes.Repeat([]byte{128}, 64*48/2))
	}
	file := filepath.Join(t.TempDir(), "sample.y4m")
	if err = os.WriteFile(file, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	wake := make(chan struct{}, 1)
	b.SetWake(func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	})
	if err = b.Load(player.MediaSource{PathOrURL: file, Headers: map[string]string{"Cookie": "a=x,y"}}); err != nil {
		t.Fatal(err)
	}
	b.Play()
	wait := func(check func() bool) {
		t.Helper()
		timeout := time.After(8 * time.Second)
		for {
			select {
			case <-wake:
				_, _, ok := b.Frame(time.Now())
				if st, err := b.State(); st == ui.VideoFailed {
					t.Fatal(err)
				}
				if ok && check() {
					return
				}
			case <-timeout:
				t.Fatalf("frame timeout: %+v, position %v", b.Diagnostics(), b.Position())
			}
		}
	}
	if b.gpu != nil {
		d := b.gpu
		wait(func() bool { return d.ring[2].shared != nil && b.Position() > 0 })
		for _, s := range d.ring {
			if s.handle == 0 || s.mutex == nil || s.w != 64 || s.h != 48 {
				t.Fatal("invalid shared texture")
			}
			if s.mutex.call(8, 0, 100) != 0 || s.mutex.call(9, 0) != 0 {
				t.Fatal("keyed mutex still held")
			}
		}
		t.Logf("three shared NT textures rendered: %+v", b.Diagnostics())
		if err = b.fallback(errors.New("test device loss")); err != nil {
			t.Fatal(err)
		}
	}
	wait(func() bool {
		return len(b.pixels) > 0 && bytes.Count(b.pixels, []byte{255}) >= 64*48 && b.pixels[128] > 50
	})
	t.Logf("software frame rendered: %+v", b.Diagnostics())
	b.Pause()
	b.SetAudioOnly(true)
	if _, _, ok := b.Frame(time.Now()); ok || !b.Diagnostics().AudioOnly {
		t.Fatal("video still enabled")
	}
	b.SetAudioOnly(false)
	if err := b.Load(player.MediaSource{PathOrURL: file, StartAt: time.Second}); err != nil {
		t.Fatal(err)
	}
	wait(func() bool { return b.Position() >= time.Second && b.Diagnostics().Width == 64 })
	paused := b.lib.readString(b.handle, "pause")
	if paused == nil {
		t.Fatal("missing pause property")
	}
	pauseValue := windows.BytePtrToString(paused)
	b.lib.free(paused)
	runtime.KeepAlive(paused)
	if pauseValue != "yes" {
		t.Fatal("replacement media did not start paused")
	}
	if err = b.Close(); err != nil {
		t.Fatal(err)
	}
	if err = b.Close(); err != nil {
		t.Fatal(err)
	}
	if _, ok := callbacks.Load(b.id); ok || b.handle != 0 || b.render != 0 || b.gpu != nil {
		t.Fatal("native resources still attached")
	}
}

// Hold a screenshot inside the native call so Close must drain an in-flight
// operation, even on machines without libmpv or a GPU.
func TestConcurrentClose(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	terminated := make(chan struct{})
	var once sync.Once
	lib := &library{
		setString: func(uintptr, string, string) int32 { return 0 },
		command: func(uintptr, **byte) int32 {
			once.Do(func() { close(started) })
			<-release
			return 0
		},
		terminate: func(uintptr) { close(terminated) },
	}
	b := &Backend{lib: lib, handle: 1, gpu: &device{}, active: true}
	var wg sync.WaitGroup
	path := filepath.Join(t.TempDir(), "frame.png")
	for _, op := range []func() error{
		func() error { return b.SetHWDec("auto") },
		func() error { return b.SetRenderQuality("high") },
		func() error { return b.Screenshot(path) },
	} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 100 {
				if err := op(); err != nil && !errors.Is(err, errClosed) {
					t.Error(err)
					return
				}
			}
		}()
	}
	<-started
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := b.Close(); err != nil {
				t.Error(err)
			}
		}()
	}
	deadline := time.Now().Add(3 * time.Second)
	for !b.closing.Load() && time.Now().Before(deadline) {
		runtime.Gosched()
	}
	if !b.closing.Load() {
		t.Error("close never started")
	}
	select {
	case <-terminated:
		t.Error("terminated during screenshot")
	default:
	}
	close(release)
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("close deadlocked")
	}
	if !b.closed || b.handle != 0 || b.gpu != nil {
		t.Fatal("resources retained")
	}
	for range 3 {
		for _, err := range []error{b.SetHWDec("auto"), b.SetRenderQuality("lite"), b.Screenshot(path)} {
			if !errors.Is(err, errClosed) {
				t.Fatalf("after close: %v", err)
			}
		}
		if err := b.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAcquireTimeoutRecovery(t *testing.T) {
	d, err := newDevice()
	if err != nil {
		t.Skipf("D3D11 unavailable: %v", err)
	}
	defer d.close()
	// Use real shared textures and a deterministic render loop. Fail software
	// creation to check that no stale GPU frame survives a failed fallback.
	lib := &library{
		update:       func(uintptr) uint64 { return 1 },
		render:       func(uintptr, *param) int32 { return 0 },
		swap:         func(uintptr) {},
		setString:    func(uintptr, string, string) int32 { return 0 },
		callback:     func(uintptr, uintptr, uintptr) {},
		freeRender:   func(uintptr) {},
		createRender: func(*uintptr, uintptr, *param) int32 { return -1 },
		errorString:  func(int32) string { return "test error" },
	}
	b := &Backend{lib: lib, gpu: d, handle: 1, render: 2, active: true, loaded: true, diag: player.Diagnostics{Width: 64, Height: 48}}
	draw := func() {
		if _, changed, ok := b.Frame(time.Now()); !changed || !ok || b.acquireTimeouts != 0 {
			t.Fatal("successful draw did not reset timeout count")
		}
	}
	changeKey := func(from, to uintptr) {
		t.Helper()
		s, err := d.target(64, 48)
		if err != nil {
			t.Fatal(err)
		}
		if s.mutex.call(8, from, 100) != 0 || s.mutex.call(9, to) != 0 {
			t.Fatal("could not change mutex key")
		}
	}
	skip := func(n int) {
		t.Helper()
		for i := 1; i <= n; i++ {
			if _, changed, ok := b.Frame(time.Now()); changed || !ok || b.gpu == nil || b.acquireTimeouts != i {
				t.Fatalf("lost frame on timeout %d", i)
			}
		}
	}
	draw()
	changeKey(0, 1)
	skip(1)
	changeKey(1, 0)
	draw()
	changeKey(0, 1)
	skip(4)
	if _, changed, ok := b.Frame(time.Now()); changed || ok || b.hasFrame || b.gpu != nil || b.render != 0 || b.failure == nil {
		t.Fatal("failed fallback retained GPU state")
	}
}
