//go:build windows && (amd64 || arm64)

package mpv

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/windows"
)

const dllName = "libmpv-2.dll"

// FileVersion reads the version resource without loading or locking the DLL.
// The fixed numeric version is the libmpv ABI, not the mpv release.
func FileVersion(path string) string {
	n, err := windows.GetFileVersionInfoSize(path, nil)
	if err != nil || n == 0 {
		return ""
	}
	buf := make([]byte, n)
	data := unsafe.Pointer(&buf[0])
	if windows.GetFileVersionInfo(path, 0, n, data) != nil {
		return ""
	}
	var lang *[2]uint16
	var size uint32
	if windows.VerQueryValue(data, `\VarFileInfo\Translation`, unsafe.Pointer(&lang), &size) != nil || size < 4 {
		return ""
	}
	key := fmt.Sprintf(`\StringFileInfo\%04x%04x\FileVersion`, lang[0], lang[1])
	var text *uint16
	if windows.VerQueryValue(data, key, unsafe.Pointer(&text), &size) != nil || size == 0 {
		return ""
	}
	return windows.UTF16ToString(unsafe.Slice(text, size))
}

func FindLibrary() (string, error) {
	if p := os.Getenv("PILIFLOW_LIBMPV"); p != "" {
		return filepath.Abs(p)
	}
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), dllName)
		if regular(p) {
			return p, nil
		}
	}
	if dir, err := os.Getwd(); err == nil {
		for {
			p := filepath.Join(dir, ".local", "bin", dllName)
			if regular(p) {
				return p, nil
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return exec.LookPath(dllName)
}

func regular(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// client.h and render.h use 32-bit enums and native pointer alignment.
type event struct {
	id, code int32
	user     uint64
	data     unsafe.Pointer
}
type endFile struct {
	reason, code         int32
	playlistID, insertID int64
	inserted             int32
}
type param struct {
	kind int32
	data unsafe.Pointer
}

const (
	apiType        = 1
	blockForTarget = 12
	skipRendering  = 13
	swSize         = 17
	swFormat       = 18
	swStride       = 19
	swPointer      = 20
	d3dInit        = 21
	d3dFBO         = 22
)

type library struct {
	dll                windows.Handle
	version            func() uint32
	create             func() uintptr
	initialize         func(uintptr) int32
	terminate, destroy func(uintptr)
	option, setString  func(uintptr, string, string) int32
	set, get           func(uintptr, string, int32, unsafe.Pointer) int32
	getString          func(uintptr, string) *byte
	free               func(*byte)
	command            func(uintptr, **byte) int32
	addStream          func(uintptr, string, uintptr, uintptr) int32
	commandAsync       func(uintptr, uint64, **byte) int32
	observe            func(uintptr, uint64, string, int32) int32
	wait               func(uintptr, float64) *event
	wakeup             func(uintptr)
	errorString        func(int32) string
	createRender       func(*uintptr, uintptr, *param) int32
	freeRender, swap   func(uintptr)
	callback           func(uintptr, uintptr, uintptr)
	update             func(uintptr) uint64
	render             func(uintptr, *param) int32
}

func openLibrary(path string) (*library, error) {
	var err error
	if path == "" {
		path, err = FindLibrary()
	} else {
		path, err = filepath.Abs(path)
	}
	if err != nil {
		return nil, err
	}
	dll, err := windows.LoadLibraryEx(path, 0, windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|windows.LOAD_LIBRARY_SEARCH_DEFAULT_DIRS)
	if err != nil {
		return nil, fmt.Errorf("load %s: %w", path, err)
	}
	l := &library{dll: dll}
	for name, target := range map[string]any{
		"client_api_version": &l.version, "create": &l.create, "initialize": &l.initialize,
		"terminate_destroy": &l.terminate, "destroy": &l.destroy,
		"set_option_string": &l.option, "set_property_string": &l.setString, "set_property": &l.set,
		"get_property": &l.get, "get_property_string": &l.getString, "free": &l.free,
		"command": &l.command, "command_async": &l.commandAsync, "observe_property": &l.observe,
		"stream_cb_add_ro": &l.addStream,
		"wait_event":       &l.wait, "wakeup": &l.wakeup, "error_string": &l.errorString,
		"render_context_create": &l.createRender, "render_context_free": &l.freeRender,
		"render_context_set_update_callback": &l.callback, "render_context_update": &l.update,
		"render_context_render": &l.render, "render_context_report_swap": &l.swap,
	} {
		addr, err := windows.GetProcAddress(dll, "mpv_"+name)
		if err != nil {
			windows.FreeLibrary(dll)
			return nil, fmt.Errorf("mpv_%s: %w", name, err)
		}
		purego.RegisterFunc(target, addr)
		runtime.KeepAlive(target)
	}
	return l, nil
}

func (l *library) readString(handle uintptr, key string) *byte {
	p := l.getString(handle, key)
	runtime.KeepAlive(key)
	return p
}

func (l *library) check(op string, code int32) error {
	if code < 0 {
		return fmt.Errorf("mpv %s: %s (%d)", op, l.errorString(code), code)
	}
	return nil
}

func (b *Backend) command(args ...string) error {
	argv := make([]*byte, len(args)+1)
	for i, s := range args {
		p, err := windows.BytePtrFromString(s)
		if err != nil {
			return err
		}
		argv[i] = p
	}
	code := b.lib.command(b.handle, &argv[0])
	runtime.KeepAlive(argv)
	return b.lib.check(args[0], code)
}
