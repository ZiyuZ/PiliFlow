//go:build windows && (amd64 || arm64)

package mpv

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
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
	paused := b.lib.getString(b.handle, "pause")
	if paused == nil {
		t.Fatal("missing pause property")
	}
	pauseValue := windows.BytePtrToString(paused)
	b.lib.free(paused)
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
