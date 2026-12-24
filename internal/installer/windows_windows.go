//go:build windows

package installer

import (
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	uninstallRegistryPath = `Software\Microsoft\Windows\CurrentVersion\Uninstall\PiliFlow`
	publisherName         = "ZiyuZ"
	projectURL            = "https://github.com/ZiyuZ/PiliFlow"

	// CoInitializeEx / CoCreateInstance constants.
	coinitApartmentThreaded = 0x2
	rpcEChangedMode         = 0x80010106
	sFalse                  = 1
	clsctxInprocServer      = 0x1

	// COM vtable indices.
	comQueryInterface = 0
	comVtableRelease  = 2

	ishellLinkSetDescription      = 7
	ishellLinkSetWorkingDirectory = 9
	ishellLinkSetIconLocation     = 17
	ishellLinkSetPath             = 20

	ipersistFileSave = 6
)

var (
	ole32                = windows.NewLazySystemDLL("ole32.dll")
	procCoInitializeEx   = ole32.NewProc("CoInitializeEx")
	procCoCreateInstance = ole32.NewProc("CoCreateInstance")
	clsidShellLink       = windows.GUID{Data1: 0x00021401, Data2: 0x0000, Data3: 0x0000, Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	iidIShellLinkW       = windows.GUID{Data1: 0x000214F9, Data2: 0x0000, Data3: 0x0000, Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	iidIPersistFile      = windows.GUID{Data1: 0x0000010B, Data2: 0x0000, Data3: 0x0000, Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
)

// DefaultInstallDir returns the per-user installation directory
// (%LOCALAPPDATA%\PiliFlow) with sensible fallbacks.
func DefaultInstallDir() string {
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		return filepath.Join(local, "PiliFlow")
	}
	if dir, err := os.UserCacheDir(); err == nil && dir != "" {
		return filepath.Join(dir, "PiliFlow")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, "AppData", "Local", "PiliFlow")
	}
	return filepath.Join(".", "PiliFlow")
}

// StartMenuShortcutPath returns the per-user Start Menu shortcut path.
func StartMenuShortcutPath() string {
	base := os.Getenv("APPDATA")
	if base == "" {
		if dir, err := os.UserConfigDir(); err == nil {
			base = dir
		}
	}
	if base == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			base = filepath.Join(home, "AppData", "Roaming")
		}
	}
	if base == "" {
		return ""
	}
	return filepath.Join(base, "Microsoft", "Windows", "Start Menu", "Programs", "PiliFlow.lnk")
}

// DesktopShortcutPath returns the current user's Desktop shortcut path.
func DesktopShortcutPath() string {
	if desktop, err := windows.KnownFolderPath(windows.FOLDERID_Desktop, 0); err == nil && desktop != "" {
		return filepath.Join(desktop, "PiliFlow.lnk")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, "Desktop", "PiliFlow.lnk")
	}
	return ""
}

func comInitialize() (needsUninitialize bool, err error) {
	r1, _, _ := procCoInitializeEx.Call(0, uintptr(windows.COINIT_APARTMENTTHREADED))
	hr := uint32(r1)
	switch hr {
	case 0, sFalse: // S_OK or S_FALSE
		return true, nil
	case rpcEChangedMode:
		// COM is already initialized with a different threading model; we can
		// still use it, but must not call CoUninitialize.
		return false, nil
	default:
		return false, fmt.Errorf("installer: CoInitializeEx failed: HRESULT 0x%08X", hr)
	}
}

func comRelease(obj unsafe.Pointer) {
	if obj == nil {
		return
	}
	_, _ = comCall(obj, comVtableRelease)
}

func comCall(obj unsafe.Pointer, index int, args ...uintptr) (uintptr, error) {
	if obj == nil {
		return 0, errors.New("installer: COM object is nil")
	}
	vtbl := *(*unsafe.Pointer)(obj)
	if vtbl == nil {
		return 0, errors.New("installer: COM vtable is nil")
	}
	fn := *(*uintptr)(unsafe.Add(vtbl, uintptr(index)*unsafe.Sizeof(uintptr(0))))
	if fn == 0 {
		return 0, fmt.Errorf("installer: COM vtable entry %d is nil", index)
	}
	callArgs := make([]uintptr, 0, len(args)+1)
	callArgs = append(callArgs, uintptr(obj))
	callArgs = append(callArgs, args...)
	r1, _, _ := syscall.SyscallN(fn, callArgs...)
	runtime.KeepAlive(obj)
	return r1, nil
}

func comMethod(obj unsafe.Pointer, index int, op string, args ...uintptr) error {
	r1, err := comCall(obj, index, args...)
	if err != nil {
		return fmt.Errorf("installer: %s: %w", op, err)
	}
	if hr := int32(uint32(r1)); hr < 0 {
		return fmt.Errorf("installer: %s failed: HRESULT 0x%08X", op, uint32(r1))
	}
	return nil
}

// CreateShortcut writes a Windows Shell Link (.lnk) using the COM
// IShellLinkW/IPersistFile interfaces. The target, working directory,
// description, and icon path are optional except for the target.
func CreateShortcut(lnkPath, targetPath, workingDir, description, iconPath string) error {
	if lnkPath == "" {
		return errors.New("installer: shortcut path is empty")
	}
	if targetPath == "" {
		return errors.New("installer: shortcut target is empty")
	}
	absLnk, err := filepath.Abs(lnkPath)
	if err != nil {
		return fmt.Errorf("installer: resolve shortcut path %s: %w", lnkPath, err)
	}
	if err := os.MkdirAll(filepath.Dir(absLnk), 0o755); err != nil {
		return fmt.Errorf("installer: create shortcut directory: %w", err)
	}

	// COM apartment state is per OS thread, so keep this goroutine pinned
	// until CoUninitialize runs.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	needsUninit, err := comInitialize()
	if err != nil {
		return err
	}
	if needsUninit {
		defer windows.CoUninitialize()
	}

	var shellLink unsafe.Pointer
	r1, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidShellLink)),
		0,
		uintptr(clsctxInprocServer),
		uintptr(unsafe.Pointer(&iidIShellLinkW)),
		uintptr(unsafe.Pointer(&shellLink)),
	)
	runtime.KeepAlive(&clsidShellLink)
	runtime.KeepAlive(&iidIShellLinkW)
	if hr := int32(uint32(r1)); hr < 0 || shellLink == nil {
		return fmt.Errorf("installer: CoCreateInstance(ShellLink) failed: HRESULT 0x%08X", uint32(r1))
	}
	defer comRelease(shellLink)

	targetPtr, err := windows.UTF16PtrFromString(targetPath)
	if err != nil {
		return fmt.Errorf("installer: encode shortcut target: %w", err)
	}
	if err := comMethod(shellLink, ishellLinkSetPath, "IShellLinkW.SetPath", uintptr(unsafe.Pointer(targetPtr))); err != nil {
		return err
	}
	runtime.KeepAlive(targetPtr)

	if description != "" {
		descPtr, err := windows.UTF16PtrFromString(description)
		if err != nil {
			return fmt.Errorf("installer: encode shortcut description: %w", err)
		}
		if err := comMethod(shellLink, ishellLinkSetDescription, "IShellLinkW.SetDescription", uintptr(unsafe.Pointer(descPtr))); err != nil {
			return err
		}
		runtime.KeepAlive(descPtr)
	}

	if workingDir != "" {
		wdPtr, err := windows.UTF16PtrFromString(workingDir)
		if err != nil {
			return fmt.Errorf("installer: encode shortcut working directory: %w", err)
		}
		if err := comMethod(shellLink, ishellLinkSetWorkingDirectory, "IShellLinkW.SetWorkingDirectory", uintptr(unsafe.Pointer(wdPtr))); err != nil {
			return err
		}
		runtime.KeepAlive(wdPtr)
	}

	if iconPath != "" {
		iconPtr, err := windows.UTF16PtrFromString(iconPath)
		if err != nil {
			return fmt.Errorf("installer: encode shortcut icon path: %w", err)
		}
		if err := comMethod(shellLink, ishellLinkSetIconLocation, "IShellLinkW.SetIconLocation", uintptr(unsafe.Pointer(iconPtr)), 0); err != nil {
			return err
		}
		runtime.KeepAlive(iconPtr)
	}

	var persistFile unsafe.Pointer
	if err := comMethod(
		shellLink,
		comQueryInterface,
		"IUnknown.QueryInterface(IPersistFile)",
		uintptr(unsafe.Pointer(&iidIPersistFile)),
		uintptr(unsafe.Pointer(&persistFile)),
	); err != nil {
		return err
	}
	runtime.KeepAlive(&iidIPersistFile)
	if persistFile == nil {
		return errors.New("installer: IPersistFile pointer is nil")
	}
	defer comRelease(persistFile)

	lnkPtr, err := windows.UTF16PtrFromString(absLnk)
	if err != nil {
		return fmt.Errorf("installer: encode shortcut path: %w", err)
	}
	if err := comMethod(persistFile, ipersistFileSave, "IPersistFile.Save", uintptr(unsafe.Pointer(lnkPtr)), 1); err != nil {
		return err
	}
	runtime.KeepAlive(lnkPtr)
	return nil
}

// RemoveShortcut deletes a shortcut file, ignoring a missing file.
func RemoveShortcut(lnkPath string) error {
	if lnkPath == "" {
		return nil
	}
	if err := os.Remove(lnkPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("installer: remove shortcut %s: %w", lnkPath, err)
	}
	return nil
}

func quoteCommandPath(path string) string {
	return `"` + path + `"`
}

// RegisterUninstall writes the per-user Windows "Apps & features" registration.
func RegisterUninstall(meta InstallMeta) error {
	return registerUninstallAt(meta, uninstallRegistryPath)
}
func registerUninstallAt(meta InstallMeta, keyPath string) error {
	if meta.Dir == "" {
		return errors.New("installer: install directory is empty")
	}
	key, _, err := registry.CreateKey(
		registry.CURRENT_USER,
		keyPath,
		registry.QUERY_VALUE|registry.SET_VALUE|registry.CREATE_SUB_KEY,
	)
	if err != nil {
		return fmt.Errorf("installer: create uninstall registry key: %w", err)
	}
	defer key.Close()

	appPath := filepath.Join(meta.Dir, "PiliFlow.exe")

	stringValues := []struct {
		name  string
		value string
	}{
		{"DisplayName", "PiliFlow"},
		{"DisplayVersion", meta.Version},
		{"Publisher", publisherName},
		{"InstallLocation", meta.Dir},
		{"DisplayIcon", appPath + ",0"},
		{"UninstallString", quoteCommandPath(appPath) + " --uninstall"},
		{"QuietUninstallString", quoteCommandPath(appPath) + " --uninstall --quiet"},
		{"URLInfoAbout", projectURL},
	}
	for _, v := range stringValues {
		if err := key.SetStringValue(v.name, v.value); err != nil {
			return fmt.Errorf("installer: set registry value %s: %w", v.name, err)
		}
	}
	if err := key.SetDWordValue("NoModify", 1); err != nil {
		return fmt.Errorf("installer: set registry value NoModify: %w", err)
	}
	if err := key.SetDWordValue("NoRepair", 1); err != nil {
		return fmt.Errorf("installer: set registry value NoRepair: %w", err)
	}
	if err := key.SetDWordValue("EstimatedSize", meta.EstimatedKB); err != nil {
		return fmt.Errorf("installer: set registry value EstimatedSize: %w", err)
	}
	return nil
}

// UnregisterUninstall removes the per-user Windows uninstall registration.
func UnregisterUninstall() error {
	if err := registry.DeleteKey(registry.CURRENT_USER, uninstallRegistryPath); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return fmt.Errorf("installer: delete uninstall registry key: %w", err)
	}
	return nil
}

// ReadInstalledInfo reads the per-user uninstall registration, if present.
func ReadInstalledInfo() (InstallMeta, bool) {
	key, err := registry.OpenKey(registry.CURRENT_USER, uninstallRegistryPath, registry.QUERY_VALUE)
	if err != nil {
		return InstallMeta{}, false
	}
	defer key.Close()

	dir, _, err := key.GetStringValue("InstallLocation")
	if err != nil || dir == "" {
		return InstallMeta{}, false
	}
	version, _, _ := key.GetStringValue("DisplayVersion")
	var estimatedKB uint32
	if value, _, err := key.GetIntegerValue("EstimatedSize"); err == nil {
		if value > math.MaxUint32 {
			estimatedKB = math.MaxUint32
		} else {
			estimatedKB = uint32(value)
		}
	}
	return InstallMeta{Dir: dir, Version: version, EstimatedKB: estimatedKB}, true
}

// LaunchDetached starts exePath in its own directory as a detached process.
func LaunchDetached(exePath string) error {
	if exePath == "" {
		return errors.New("installer: executable path is empty")
	}
	cmd := exec.Command(exePath)
	cmd.Dir = filepath.Dir(exePath)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS,
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("installer: launch %s: %w", exePath, err)
	}
	if err := cmd.Process.Release(); err != nil {
		return fmt.Errorf("installer: detach %s: %w", exePath, err)
	}
	return nil
}

// ScheduleSelfDelete launches a hidden detached cmd.exe that waits briefly,
// deletes the running uninstaller executable, and removes the install
// directory once it is empty.
func ScheduleSelfDelete(selfExePath, installDir string) error {
	if selfExePath == "" {
		return errors.New("installer: self executable path is empty")
	}
	if installDir == "" {
		return errors.New("installer: install directory is empty")
	}
	self := filepath.Clean(selfExePath)
	dir := filepath.Clean(installDir)
	if strings.ContainsAny(self, "\"\r\n") || strings.ContainsAny(dir, "\"\r\n") {
		return errors.New("installer: path contains unsupported characters")
	}
	script := `for /L %i in (1,1,6) do @(del /F /Q "%PILIFLOW_SELF%" >nul 2>&1 & rmdir "%PILIFLOW_DIR%" >nul 2>&1 & if not exist "%PILIFLOW_SELF%" exit /b 0 & ping 127.0.0.1 -n 2 >nul 2>&1)`
	cmd := exec.Command("cmd.exe")
	cmd.Env = append(os.Environ(), "PILIFLOW_SELF="+self, "PILIFLOW_DIR="+dir)
	// Run from outside the install directory so cmd.exe does not hold a
	// working-directory lock that would prevent rmdir from removing it.
	// Use CREATE_NO_WINDOW (not DETACHED_PROCESS) so Windows never allocates a
	// visible console window for cmd.exe or ping.exe.
	cmd.Dir = os.TempDir()
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine:       `cmd.exe /D /V:OFF /C ` + script,
		HideWindow:    true,
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW,
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("installer: schedule self-delete: %w", err)
	}
	if err := cmd.Process.Release(); err != nil {
		return fmt.Errorf("installer: detach self-delete helper: %w", err)
	}
	return nil
}
