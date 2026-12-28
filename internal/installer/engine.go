package installer

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
)

// Stage identifies a phase of the install or uninstall workflow.
type Stage = string

const (
	// StagePrepare covers validating the installation paths.
	StagePrepare Stage = "prepare"
	// StageCopy covers copying the application executable.
	StageCopy Stage = "copy"
	// StageLibMPV covers downloading or installing the libmpv runtime component.
	StageLibMPV Stage = "libmpv"
	// StageShortcuts covers creating or removing Start Menu and Desktop shortcuts.
	StageShortcuts Stage = "shortcuts"
	// StageRegister covers writing Windows uninstall registration data.
	StageRegister Stage = "register"
	// StageUnregister covers removing Windows uninstall registration data.
	StageUnregister Stage = "unregister"
	// StageRemoveFiles covers deleting installed program files.
	StageRemoveFiles Stage = "remove_files"
	// StageCleanup covers removing optional user data and the install directory.
	StageCleanup Stage = "cleanup"
	// StageDone marks the end of a successful workflow.
	StageDone Stage = "done"
)

// Progress describes the current installer or uninstaller progress.
type Progress struct {
	Stage  string
	Detail string
	Done   int64
	Total  int64
}

// InstallMeta is the metadata written to (and read from) the Windows uninstall
// registry key under HKCU.
type InstallMeta struct {
	Dir         string
	Version     string
	EstimatedKB uint32
}

// InstallOptions configures a single-binary installation.
type InstallOptions struct {
	ExePath               string
	InstallDir            string
	Version               string
	LicenseText           string
	CreateDesktopShortcut bool
	// SkipLibMPV disables the libmpv setup step (useful for tests or custom
	// offline flows).
	SkipLibMPV bool
	// LocalLibMPVPath installs a user-provided libmpv-2.dll instead of
	// downloading one.
	LocalLibMPVPath string
	// MPVSource overrides the libmpv download source when non-zero.
	MPVSource MPVSource
}

// UninstallOptions configures uninstallation.
type UninstallOptions struct {
	SelfExePath     string
	DeferSelfDelete bool // GUI schedules cleanup after its completion window closes.
	InstallDir      string
	RemoveUserData  bool
}

func emitProgress(onProgress func(Progress), p Progress) {
	if onProgress != nil {
		onProgress(p)
	}
}

var ErrChecksumMismatch = errors.New("installer: libmpv checksum mismatch")

// DownloadLibMPV also supports explicit replacement. Keep the existing DLL
// usable until the new archive has passed checksum verification.
func DownloadLibMPV(ctx context.Context, dir string, src MPVSource, report func(int64, int64)) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if !HasLibMPV(dir) {
		return EnsureLibMPV(ctx, dir, src, report)
	}
	stage, err := os.MkdirTemp(dir, ".mpv-update-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err := EnsureLibMPV(ctx, stage, src, report); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// A locked DLL must not leave the old engine with the new build revision.
	for _, name := range []string{mpvDLLName, "license.lgpl", "libmpv.license"} {
		err := os.Rename(filepath.Join(stage, name), filepath.Join(dir, name))
		if err != nil && (name == mpvDLLName || !errors.Is(err, os.ErrNotExist)) {
			return err
		}
	}
	return nil
}

const errFileLockedMessage = "请先关闭正在运行的 PiliFlow 后重试"

func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	x, e1 := filepath.Abs(a)
	y, e2 := filepath.Abs(b)
	if e1 != nil || e2 != nil {
		return false
	}
	if x == y || runtime.GOOS == "windows" && strings.EqualFold(x, y) {
		return true
	}
	i, e1 := os.Stat(x)
	j, e2 := os.Stat(y)
	return e1 == nil && e2 == nil && os.SameFile(i, j)
}

type copyProgress struct {
	ctx      context.Context
	file     *os.File
	progress Progress
	report   func(Progress)
}

func (r *copyProgress) Read(buf []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.file.Read(buf)
	if n > 0 {
		r.progress.Done += int64(n)
		emitProgress(r.report, r.progress)
	}
	return n, err
}

func installFiles(ctx context.Context, opts InstallOptions, report func(Progress)) (int64, error) {
	emitProgress(report, Progress{Stage: StagePrepare, Detail: "正在检查安装目录"})
	info, err := os.Stat(opts.ExePath)
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() {
		return 0, errors.New("安装源必须是普通文件")
	}
	if err := os.MkdirAll(opts.InstallDir, 0o755); err != nil {
		return 0, err
	}
	dest := filepath.Join(opts.InstallDir, "PiliFlow.exe")
	if !samePath(opts.ExePath, dest) {
		src, err := os.Open(opts.ExePath)
		if err != nil {
			return 0, err
		}
		defer src.Close()
		r := &copyProgress{ctx, src, Progress{Stage: StageCopy, Detail: "正在复制 PiliFlow.exe", Total: info.Size()}, report}
		if err := writeFileAtomic(dest, r, 0o755); err != nil {
			var link *os.LinkError
			if errors.As(err, &link) && link.Op == "rename" && (errors.Is(err, os.ErrPermission) || runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(32))) {
				return 0, fmt.Errorf("%s: %w", errFileLockedMessage, err)
			}
			return 0, err
		}
	}
	if opts.LicenseText != "" {
		_ = writeFileAtomic(filepath.Join(opts.InstallDir, "LICENSE"), strings.NewReader(opts.LicenseText), 0o644)
	}
	return info.Size(), nil
}

// Install copies the running app and registers its shortcuts and uninstall command.
func Install(ctx context.Context, opts InstallOptions, onProgress func(Progress)) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if opts.ExePath == "" {
		return errors.New("installer: setup executable path is empty")
	}
	if opts.InstallDir == "" {
		opts.InstallDir = DefaultInstallDir()
	}
	if opts.InstallDir == "" {
		return errors.New("installer: install directory is empty")
	}

	var err error
	opts.InstallDir, err = filepath.Abs(opts.InstallDir)
	if err != nil {
		return err
	}
	size, err := installFiles(ctx, opts, onProgress)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	if !opts.SkipLibMPV {
		if err := installLibMPVStep(ctx, opts, onProgress); err != nil {
			return err
		}
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	emitProgress(onProgress, Progress{
		Stage:  StageShortcuts,
		Detail: "正在创建快捷方式",
	})
	appPath := filepath.Join(opts.InstallDir, "PiliFlow.exe")
	startMenuPath := StartMenuShortcutPath()
	if startMenuPath != "" {
		if err := CreateShortcut(startMenuPath, appPath, opts.InstallDir, "PiliFlow", appPath); err != nil {
			return fmt.Errorf("installer: create Start Menu shortcut: %w", err)
		}
	}
	if opts.CreateDesktopShortcut {
		if desktopPath := DesktopShortcutPath(); desktopPath != "" {
			if err := CreateShortcut(desktopPath, appPath, opts.InstallDir, "PiliFlow", appPath); err != nil {
				return fmt.Errorf("installer: create Desktop shortcut: %w", err)
			}
		}
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	emitProgress(onProgress, Progress{
		Stage:  StageRegister,
		Detail: "正在注册卸载信息",
	})
	meta := InstallMeta{
		Dir:         opts.InstallDir,
		Version:     opts.Version,
		EstimatedKB: estimateInstallKB(size, opts),
	}
	if err := RegisterUninstall(meta); err != nil {
		return fmt.Errorf("installer: register uninstall information: %w", err)
	}

	emitProgress(onProgress, Progress{
		Stage:  StageDone,
		Detail: "安装完成",
	})
	return nil
}

func installLibMPVStep(ctx context.Context, opts InstallOptions, onProgress func(Progress)) error {
	if opts.LocalLibMPVPath != "" {
		emitProgress(onProgress, Progress{Stage: StageLibMPV, Detail: "正在安装本地 libmpv 组件"})
		if err := InstallLocalLibMPV(opts.LocalLibMPVPath, opts.InstallDir); err != nil {
			return fmt.Errorf("installer: install local libmpv: %w", err)
		}
		emitProgress(onProgress, Progress{
			Stage:  StageLibMPV,
			Detail: "libmpv 组件安装完成",
		})
		return nil
	}
	if HasLibMPV(opts.InstallDir) {
		return nil
	}
	emitProgress(onProgress, Progress{Stage: StageLibMPV, Detail: "正在下载 libmpv 组件"})
	src := opts.MPVSource
	if src.ArchiveURL == "" && src.ChecksumURL == "" && src.ExpectedSHA256 == "" && src.HTTP == nil {
		src = DefaultMPVSource()
	}
	if err := EnsureLibMPV(ctx, opts.InstallDir, src, func(done, total int64) {
		emitProgress(onProgress, Progress{
			Stage:  StageLibMPV,
			Detail: "正在下载 libmpv 组件",
			Done:   done,
			Total:  total,
		})
	}); err != nil {
		return fmt.Errorf("installer: install libmpv: %w", err)
	}
	emitProgress(onProgress, Progress{
		Stage:  StageLibMPV,
		Detail: "libmpv 组件安装完成",
	})
	return nil
}

func estimateInstallKB(total int64, opts InstallOptions) uint32 {
	if opts.SkipLibMPV {
		total += 30 << 20
	} else if info, err := os.Stat(filepath.Join(opts.InstallDir, mpvDLLName)); err == nil {
		total += info.Size()
	}
	if total <= 0 {
		return 1
	}
	kb := (total + 1023) / 1024
	if kb < 1 {
		kb = 1
	}
	if kb > math.MaxUint32 {
		return math.MaxUint32
	}
	return uint32(kb)
}

// installedFileNames lists the program files owned by the installer. User data
// and unknown extra files are left untouched (except optional RemoveUserData).
var installedFileNames = []string{
	"uninstall.exe",
	"PiliFlow.exe",
	"PiliFlow.exe.old",
	"PiliFlow.exe.new",
	"libmpv-2.dll",
	"LICENSE",
	"libmpv.LICENSE",
	"LICENSE.LGPL",
}

func removeInstalledFiles(ctx context.Context, opts UninstallOptions, onProgress func(Progress)) error {
	var firstErr error
	for i, name := range installedFileNames {
		if err := ctx.Err(); err != nil {
			return err
		}
		path := filepath.Join(opts.InstallDir, name)
		emitProgress(onProgress, Progress{
			Stage:  StageRemoveFiles,
			Detail: name,
			Done:   int64(i + 1),
			Total:  int64(len(installedFileNames)),
		})
		if samePath(path, opts.SelfExePath) {
			continue
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) && firstErr == nil {
			if filepath.Ext(name) == ".exe" || filepath.Ext(name) == ".dll" {
				firstErr = fmt.Errorf("%s: %s: %w", errFileLockedMessage, path, err)
			} else {
				firstErr = fmt.Errorf("installer: remove %s: %w", path, err)
			}
		}
	}
	return firstErr
}

// Uninstall removes shortcuts, registry registration, installed files,
// optional user data, and finally the uninstaller itself / install directory.
func Uninstall(ctx context.Context, opts UninstallOptions, onProgress func(Progress)) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	var firstErr error
	recordErr := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}

	emitProgress(onProgress, Progress{Stage: StageShortcuts, Detail: "正在移除快捷方式"})
	if err := RemoveShortcut(StartMenuShortcutPath()); err != nil {
		recordErr(fmt.Errorf("installer: remove Start Menu shortcut: %w", err))
	}
	if err := RemoveShortcut(DesktopShortcutPath()); err != nil {
		recordErr(fmt.Errorf("installer: remove Desktop shortcut: %w", err))
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	emitProgress(onProgress, Progress{Stage: StageUnregister, Detail: "正在移除卸载信息"})
	if err := UnregisterUninstall(); err != nil {
		recordErr(fmt.Errorf("installer: unregister uninstall information: %w", err))
	}

	if opts.InstallDir != "" {
		emitProgress(onProgress, Progress{Stage: StageRemoveFiles, Detail: "正在删除安装文件"})
		recordErr(removeInstalledFiles(ctx, opts, onProgress))
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	if opts.RemoveUserData {
		emitProgress(onProgress, Progress{Stage: StageCleanup, Detail: "正在清理用户数据"})
		if err := bili.ClearAuth(); err != nil {
			recordErr(fmt.Errorf("installer: clear stored login: %w", err))
		}
		if opts.InstallDir != "" {
			recordErr(removeUserData(opts.InstallDir))
		}
	}

	emitProgress(onProgress, Progress{Stage: StageCleanup, Detail: "正在完成卸载"})
	if opts.SelfExePath != "" && pathWithinDir(opts.SelfExePath, opts.InstallDir) {
		if !opts.DeferSelfDelete && firstErr == nil {
			if err := ScheduleSelfDelete(opts.SelfExePath, opts.InstallDir); err != nil {
				recordErr(fmt.Errorf("installer: schedule uninstaller cleanup: %w", err))
			}
		}
	} else if opts.InstallDir != "" {
		if err := os.Remove(opts.InstallDir); err != nil && !errors.Is(err, os.ErrNotExist) {
			// The directory may still contain files the uninstaller does not own;
			// leave it in place in that case.
			if !isDirNotEmptyError(err) {
				recordErr(fmt.Errorf("installer: remove install directory %s: %w", opts.InstallDir, err))
			}
		}
	}

	if firstErr != nil {
		return firstErr
	}

	emitProgress(onProgress, Progress{Stage: StageDone, Detail: "卸载完成"})
	return nil
}

// The user may have selected an existing directory. Leave unrelated files
// under generic names like data and cache alone.
func removeUserData(root string) error {
	data, cache := filepath.Join(root, "data"), filepath.Join(root, "cache")
	remove := func(path string) error {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) || isDirNotEmptyError(err) {
			return nil
		}
		return err
	}
	entries, err := os.ReadDir(data)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		backup := strings.HasSuffix(name, ".bak") && (strings.HasPrefix(name, "config.toml.") || strings.HasPrefix(name, "session.json."))
		if !entry.IsDir() && (name == "config.toml" || name == "session.json" || name == "window-state.json" || backup) {
			if err := remove(filepath.Join(data, name)); err != nil {
				return err
			}
		}
	}
	logs := filepath.Join(data, "logs")
	return errors.Join(remove(filepath.Join(logs, "crash.log")), remove(logs), remove(data),
		os.RemoveAll(filepath.Join(cache, "mygo-netimage")), remove(cache))
}

func isDirNotEmptyError(err error) bool {
	if err == nil {
		return false
	}
	if runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(145)) {
		return true
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "not empty") || strings.Contains(lower, "directory is not empty") || strings.Contains(lower, "dir not empty")
}

// pathWithinDir reports whether filePath is located inside dir.
func pathWithinDir(filePath, dir string) bool {
	if filePath == "" || dir == "" {
		return false
	}
	absFile, err := filepath.Abs(filePath)
	if err != nil {
		return false
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(absDir, absFile)
	if err != nil {
		return false
	}
	if rel == "." || rel == ".." || filepath.IsAbs(rel) || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}
