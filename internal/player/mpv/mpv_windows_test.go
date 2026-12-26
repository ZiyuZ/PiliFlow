//go:build windows && (amd64 || arm64)

package mpv

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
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

func ebmlSize(n int) []byte {
	switch {
	case n < 0x7f:
		return []byte{byte(0x80 | n)}
	case n < 0x3fff:
		return []byte{byte(0x40 | (n >> 8)), byte(n)}
	case n < 0x1fffff:
		return []byte{byte(0x20 | (n >> 16)), byte(n >> 8), byte(n)}
	default:
		return []byte{byte(0x10 | (n >> 24)), byte(n >> 16), byte(n >> 8), byte(n)}
	}
}

func TestWindowsSeparateAudioStartup(t *testing.T) {
	path, err := filepath.Abs(filepath.Join("..", "..", "..", ".local", "bin", dllName))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(path); os.IsNotExist(err) {
		t.Skip("local libmpv absent")
	}
	b, err := New(Config{LibraryPath: path})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	// Exercise decoding, the audio clock and the switch back to video
	// without requiring an active Windows playback endpoint.
	if os.Getenv("PILIFLOW_TEST_AUDIO_DEVICE") != "1" {
		if err := b.property("ao", "null"); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	file, wav := filepath.Join(dir, "v.mkv"), filepath.Join(dir, "a.wav")
	if err = os.WriteFile(file, buildTestMKV(t), 0600); err != nil {
		t.Fatal(err)
	}
	// Three seconds of mono PCM silence.
	buf := make([]byte, 44+48000)
	copy(buf, "RIFF")
	binary.LittleEndian.PutUint32(buf[4:], uint32(len(buf)-8))
	copy(buf[8:], "WAVEfmt ")
	for i, v := range []uint32{16, 1<<16 | 1, 8000, 16000, 16<<16 | 2} {
		binary.LittleEndian.PutUint32(buf[16+i*4:], v)
	}
	copy(buf[36:], "data")
	binary.LittleEndian.PutUint32(buf[40:], 48000)
	if err = os.WriteFile(wav, buf, 0600); err != nil {
		t.Fatal(err)
	}
	b.SetAudioOnly(true)
	if err = b.Load(player.MediaSource{PathOrURL: file, AudioURL: wav, StartAt: time.Second}); err != nil {
		t.Fatal(err)
	}
	wait := func(video bool) {
		t.Helper()
		until := time.Now().Add(6 * time.Second)
		for time.Now().Before(until) {
			_, _, ok := b.Frame(time.Now())
			st, err := b.State()
			if err != nil {
				t.Fatal(err)
			}
			if st == ui.VideoReady && ok == video {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatal("not ready", video, b.Diagnostics())
	}
	wait(false)
	if b.Diagnostics().Width > 0 {
		t.Fatal("video opened during audio startup")
	}
	b.SetAudioOnly(false)
	wait(true)
	if b.Position() < 800*time.Millisecond || b.Position() > 1200*time.Millisecond {
		t.Fatal("position lost", b.Position())
	}
}

func ebmlElem(id []byte, payload []byte) []byte {
	out := make([]byte, 0, len(id)+4+len(payload))
	out = append(out, id...)
	out = append(out, ebmlSize(len(payload))...)
	out = append(out, payload...)
	return out
}

func ebmlUint(id []byte, v uint64) []byte {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], v)
	i := 0
	for i < 7 && buf[i] == 0 {
		i++
	}
	return ebmlElem(id, buf[i:])
}

// buildTestMKV builds a minimal 75-frame 25fps MJPEG Matroska video in pure Go
// so playback tests work with both full and slim libmpv builds.
func buildTestMKV(t *testing.T) []byte {
	t.Helper()
	ebmlHeader := ebmlElem([]byte{0x1A, 0x45, 0xDF, 0xA3}, bytes.Join([][]byte{
		ebmlElem([]byte{0x42, 0x82}, []byte("matroska")),
		ebmlUint([]byte{0x42, 0x87}, 2),
		ebmlUint([]byte{0x42, 0x85}, 2),
	}, nil))
	info := ebmlElem([]byte{0x15, 0x49, 0xA9, 0x66}, ebmlUint([]byte{0x2A, 0xD7, 0xB1}, 1_000_000))
	videoMeta := ebmlElem([]byte{0xE0}, bytes.Join([][]byte{
		ebmlUint([]byte{0xB0}, 64),
		ebmlUint([]byte{0xBA}, 48),
	}, nil))
	trackEntry := ebmlElem([]byte{0xAE}, bytes.Join([][]byte{
		ebmlUint([]byte{0xD7}, 1),
		ebmlUint([]byte{0x73, 0xC5}, 1),
		ebmlUint([]byte{0x83}, 1),
		ebmlElem([]byte{0x86}, []byte("V_MJPEG")),
		ebmlUint([]byte{0x23, 0xE3, 0x83}, 40_000_000),
		videoMeta,
	}, nil))
	tracks := ebmlElem([]byte{0x16, 0x54, 0xAE, 0x6B}, trackEntry)

	var clusterBody bytes.Buffer
	clusterBody.Write(ebmlUint([]byte{0xE7}, 0))
	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	var frameBuf bytes.Buffer
	for i := 0; i < 75; i++ {
		c := color.RGBA{R: byte(140 + i), G: byte(140 + i), B: byte(140 + i), A: 255}
		for y := 0; y < 48; y++ {
			for x := 0; x < 64; x++ {
				img.SetRGBA(x, y, c)
			}
		}
		frameBuf.Reset()
		if err := jpeg.Encode(&frameBuf, img, &jpeg.Options{Quality: 85}); err != nil {
			t.Fatal(err)
		}
		block := make([]byte, 4+frameBuf.Len())
		block[0] = 0x81 // track 1
		binary.BigEndian.PutUint16(block[1:3], uint16(i*40))
		block[3] = 0x80 // keyframe
		copy(block[4:], frameBuf.Bytes())
		clusterBody.Write(ebmlElem([]byte{0xA3}, block))
	}
	cluster := ebmlElem([]byte{0x1F, 0x43, 0xB6, 0x75}, clusterBody.Bytes())
	segment := ebmlElem([]byte{0x18, 0x53, 0x80, 0x67}, bytes.Join([][]byte{info, tracks, cluster}, nil))
	return append(ebmlHeader, segment...)
}

func TestBufferedToEnd(t *testing.T) {
	path, err := FindLibrary()
	if err != nil {
		t.Skip("local libmpv absent")
	}
	file := filepath.Join(t.TempDir(), "buffer.mkv")
	if err := os.WriteFile(file, buildTestMKV(t), 0600); err != nil {
		t.Fatal(err)
	}
	b, err := New(Config{LibraryPath: path})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if err := b.Load(player.MediaSource{PathOrURL: file}); err != nil {
		t.Fatal(err)
	}
	b.Play()
	timeout := time.After(4 * time.Second)
	tick := time.NewTicker(40 * time.Millisecond)
	defer tick.Stop()
	full := false
	for {
		select {
		case now := <-tick.C:
			b.Frame(now)
			d := b.Diagnostics()
			if full && !d.CacheEOF {
				t.Fatal("buffer retreated during playback", d.CacheEndSec)
			}
			full = d.CacheEOF
			if full && b.Position() >= 1200*time.Millisecond {
				b.Stop()
				if d := b.Diagnostics(); d.CacheEOF || d.CacheEndSec != 0 {
					t.Fatal("stale buffer after stop")
				}
				return
			}
		case <-timeout:
			t.Fatal("missing buffered end", b.Position(), b.Diagnostics().CacheEndSec, b.Diagnostics().CacheEOF)
		}
	}
}

func TestPreparedFirstFrame(t *testing.T) {
	path, err := FindLibrary()
	if err != nil {
		t.Skip("local libmpv absent")
	}
	file := filepath.Join(t.TempDir(), "next.mkv")
	if err := os.WriteFile(file, buildTestMKV(t), 0600); err != nil {
		t.Fatal(err)
	}
	pool := player.NewPoolBackend(2, func() player.Backend {
		return player.NewNativeBackend(func() (player.Backend, error) { return New(Config{LibraryPath: path}) })
	})
	c := player.NewController(pool)
	defer c.Close()
	source := player.MediaSource{ID: "next", PathOrURL: file, Duration: time.Second * 3}
	build := c.Preloader()
	ready := make(chan *player.Prepared, 1)
	go func() {
		m := build(source)
		if m != nil {
			timeout := time.After(4 * time.Second)
			for {
				select {
				case <-m.Wake():
					m.Frame()
					if m.Ready() {
						ready <- m
						return
					}
				case <-timeout:
					m.Close()
					ready <- nil
					return
				}
			}
		}
		ready <- nil
	}()
	m := <-ready
	if m == nil {
		t.Fatal("no paused first frame")
	}
	c.ActivateSlot(source.ID)
	if !c.PlayPrepared(source, m) {
		m.Close()
		t.Fatal("prepared slot rejected")
	}
	if _, changed, ok := pool.Engine().Frame(time.Now()); !ok || !changed || c.Position.Peek() > time.Second/2 {
		t.Fatal("handoff did not publish first frame", changed, ok, c.Position.Peek())
	}
}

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
	file := filepath.Join(t.TempDir(), "sample.mkv")
	if err = os.WriteFile(file, buildTestMKV(t), 0600); err != nil {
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

func TestWakeCoalescing(t *testing.T) {
	b := &Backend{handle: 1}
	n := 0
	b.SetWake(func() { n++ })
	for range 100 {
		b.notify()
	}
	if n != 1 {
		t.Fatal("duplicate wake", n)
	}
	b.Frame(time.Now())
	b.notify()
	if n != 2 {
		t.Fatal("lost wake after frame", n)
	}
}

func TestFrameCadence(t *testing.T) {
	b := new(Backend)
	now := time.Unix(1, 0)
	for i := range 51 {
		b.recordPicture(now.Add(time.Duration(i) * 20 * time.Millisecond))
	}
	if b.diag.RenderFPS != 50 || b.diag.MaxFrameGap != 20*time.Millisecond {
		t.Fatal(b.diag)
	}
	b.resetCadence()
	b.recordPicture(now.Add(time.Hour))
	if b.diag.RenderFPS != 0 || b.diag.MaxFrameGap != 0 {
		t.Fatal("included pause in interval")
	}
}

func TestWindowsFastPlayback(t *testing.T) {
	path, err := filepath.Abs(filepath.Join("..", "..", "..", ".local", "bin", dllName))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Skip("local libmpv absent")
	}
	b, err := New(Config{LibraryPath: path})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	file := filepath.Join(t.TempDir(), "fast.mkv")
	if err := os.WriteFile(file, buildTestMKV(t), 0600); err != nil {
		t.Fatal(err)
	}
	wake := make(chan struct{}, 1)
	b.SetWake(func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	})
	if err := b.Load(player.MediaSource{PathOrURL: file}); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(10 * time.Second)
	var start time.Time
	frames := 0
	for {
		select {
		case <-wake:
			_, changed, ok := b.Frame(time.Now())
			state, err := b.State()
			if err != nil {
				t.Fatal(err)
			}
			if ok && changed {
				frames++
				if start.IsZero() {
					b.SetRate(2.5)
					start = time.Now()
					b.Play()
				}
			}
			if state == ui.VideoEnded {
				d := b.Diagnostics()
				t.Logf("25fps @2.5x %s: %d pictures, elapsed %s, %.1f fps, max gap %s, drops %d/%d", d.RenderPath, frames, time.Since(start), d.RenderFPS, d.MaxFrameGap, d.DroppedFrames, d.DecoderDroppedFrames)
				if frames < 2 {
					t.Fatal("no video frames during playback")
				}
				return
			}
		case <-deadline:
			t.Fatalf("stalled at %v: %+v", b.Position(), b.Diagnostics())
		}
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
	locked := d.next
	changeKey(0, 1)
	draw() // one locked slot must not stall the ring
	for i := range d.ring {
		d.next = i
		if i != locked {
			changeKey(0, 1)
		}
	}
	skip(8)
	changeKey(1, 0)
	draw()
}

func TestWindowsAudioDeviceSwitch(t *testing.T) {
	reloads := 0
	b := Backend{handle: 1, active: true, started: true, loaded: true, paused: true, lib: &library{
		commandAsync: func(_ uintptr, _ uint64, args **byte) int32 {
			if name := windows.BytePtrToString(*args); name != "ao-reload" {
				t.Fatalf("unexpected command %q", name)
			}
			reloads++
			return 0
		},
		setString: func(_ uintptr, key, _ string) int32 {
			if key != "pause" {
				t.Fatalf("unexpected property change %q", key)
			}
			return 0
		},
	}}
	devices := &event{id: 22, user: 0}
	b.applyEvent(devices) // initial list
	b.Play()
	if reloads != 0 {
		t.Fatal("ordinary playback reopened audio")
	}
	b.Pause()
	b.applyEvent(devices) // disconnect
	b.applyEvent(devices) // reconnect
	if !b.paused || reloads != 0 {
		t.Fatal("device switch interrupted pause")
	}
	b.Play()
	b.Pause()
	b.Play()
	if reloads != 1 {
		t.Fatal("expected one reconnect on resume", reloads)
	}
	output, _ := windows.BytePtrFromString("null")
	b.changed("current-ao", unsafe.Pointer(&output))
	b.applyEvent(devices)
	if b.nextAudioRetry() <= 0 {
		t.Fatal("missing hotplug delay")
	}
	b.audioRoute.retryAt = time.Now()
	b.nextAudioRetry()
	b.nextAudioRetry()
	if reloads != 2 {
		t.Fatal("missing output should reopen once after device arrival", reloads)
	}
}

func TestEventsBoundToPlaylistEntry(t *testing.T) {
	b := Backend{active: true, entryID: 2}
	start := func(id int64) { b.applyEvent(&event{id: 6, data: unsafe.Pointer(&id)}) }
	end := func(id int64) { b.applyEvent(&event{id: 7, data: unsafe.Pointer(&endFile{playlistID: id})}) }
	v := int32(1)
	eof := &event{id: 22, user: 4, data: unsafe.Pointer(&propertyEvent{format: formatFlag, data: unsafe.Pointer(&v)})}
	start(1)
	b.applyEvent(&event{id: 8})
	end(1)
	start(2)
	b.applyEvent(eof)
	end(1)
	if b.ended || b.loaded || !b.started {
		t.Fatal("stale event changed playback")
	}
	b.applyEvent(&event{id: 8})
	end(2)
	if !b.ended || !b.loaded || b.started {
		t.Fatal("current events ignored")
	}
}

func TestDimensionsViewportCap(t *testing.T) {
	cases := []struct {
		name                     string
		srcW, srcH, viewW, viewH int
		wantW, wantH             int
	}{
		{"unset uses source", 1920, 1080, 0, 0, 1920, 1080},
		{"4K capped to 1080p viewport", 3840, 2160, 1920, 1080, 1920, 1080},
		{"4K capped to 1280x720 viewport", 3840, 2160, 1280, 720, 1280, 720},
		{"720p never upscaled on 4K", 1280, 720, 3840, 2160, 1280, 720},
		{"1x1 hidden sentinel ignored", 1920, 1080, 1, 1, 1920, 1080},
		{"8K capped at 4K", 7680, 4320, 0, 0, 3840, 2160},
		{"small test fixture exact", 64, 48, 32, 24, 32, 24},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, h := dimensions(tc.srcW, tc.srcH, tc.viewW, tc.viewH)
			if w != tc.wantW || h != tc.wantH {
				t.Fatalf("dimensions(%d,%d,%d,%d) = %dx%d, want %dx%d", tc.srcW, tc.srcH, tc.viewW, tc.viewH, w, h, tc.wantW, tc.wantH)
			}
		})
	}
}

func TestWindowsViewportAndHiddenSkip(t *testing.T) {
	path, err := filepath.Abs(filepath.Join("..", "..", "..", ".local", "bin", dllName))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(path); os.IsNotExist(err) {
		t.Skip("local libmpv absent")
	}
	b, err := New(Config{LibraryPath: path})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	for _, mode := range []string{"lite", "standard", "high"} {
		if err := b.SetRenderQuality(mode); err != nil {
			t.Fatalf("SetRenderQuality(%q): %v", mode, err)
		}
	}

	file := filepath.Join(t.TempDir(), "sample.mkv")
	if err = os.WriteFile(file, buildTestMKV(t), 0600); err != nil {
		t.Fatal(err)
	}
	b.SetRenderViewport(32, 24)
	if err = b.Load(player.MediaSource{PathOrURL: file}); err != nil {
		t.Fatal(err)
	}
	// Wait for the paused first frame before starting the three-second clip.
	// Initializing the first shared texture can otherwise consume the clip.
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		_, changed, ok := b.Frame(time.Now())
		if ok && changed {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	d := b.Diagnostics()
	if d.RenderWidth != 32 || d.RenderHeight != 24 {
		t.Fatalf("Render target = %dx%d, want 32x24 (src %dx%d)", d.RenderWidth, d.RenderHeight, d.Width, d.Height)
	}

	// Hide video: GPU drawing stops (changed == false) while playback position keeps advancing.
	b.Play()
	b.SetVideoHidden(true)
	startPos := b.Position()
	advanced := false
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		_, changed, _ := b.Frame(time.Now())
		if changed {
			t.Fatal("Frame drew a new texture while videoHidden=true")
		}
		if b.Position() > startPos+150*time.Millisecond {
			advanced = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !advanced {
		t.Fatalf("playback stalled while hidden: start=%v end=%v", startPos, b.Position())
	}
	if !b.Diagnostics().VideoHidden {
		t.Fatal("Diagnostics.VideoHidden = false while hidden")
	}

	b.trimHidden(b.hiddenGen)
	if b.Diagnostics().RenderWidth != 0 || b.hasFrame {
		t.Fatal("hidden targets not trimmed")
	}
	// Unhide video: next Frame immediately redraws without reloading.
	b.SetVideoHidden(false)
	resumed := false
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		_, changed, ok := b.Frame(time.Now())
		if ok && changed {
			resumed = true
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !resumed {
		t.Fatal("video did not redraw after SetVideoHidden(false)")
	}
}
