package installer

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// Stage identifies a phase of the install or uninstall workflow.
type Stage = string

const (
	// StagePrepare covers reading and validating the SFX archive.
	StagePrepare Stage = "prepare"
	// StageExtract covers decompressing payload files and creating the uninstaller.
	StageExtract Stage = "extract"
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

// InstallOptions configures a self-extracting installation.
type InstallOptions struct {
	ExePath               string
	InstallDir            string
	Version               string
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
	SelfExePath    string
	InstallDir     string
	RemoveUserData bool
}

func emitProgress(onProgress func(Progress), p Progress) {
	if onProgress != nil {
		onProgress(p)
	}
}

// Install unpacks the SFX executable into opts.InstallDir, creates the
// uninstaller copy, shortcuts, and Windows uninstall registration.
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

	emitProgress(onProgress, Progress{Stage: StagePrepare, Detail: "正在读取安装包信息"})
	trailer, err := ReadTrailer(opts.ExePath)
	if err != nil {
		return fmt.Errorf("installer: read setup archive: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	if err := os.MkdirAll(opts.InstallDir, 0o755); err != nil {
		return fmt.Errorf("installer: create install directory %s: %w", opts.InstallDir, err)
	}

	emitProgress(onProgress, Progress{
		Stage:  StageExtract,
		Detail: "正在解压安装文件",
		Total:  trailer.UncompressedSize,
	})
	if err := ExtractPayload(ctx, opts.ExePath, trailer, opts.InstallDir, func(done, total int64, currentFile string) {
		emitProgress(onProgress, Progress{
			Stage:  StageExtract,
			Detail: currentFile,
			Done:   done,
			Total:  total,
		})
	}); err != nil {
		return fmt.Errorf("installer: extract payload: %w", err)
	}

	emitProgress(onProgress, Progress{
		Stage:  StageExtract,
		Detail: "正在创建卸载程序",
		Done:   trailer.UncompressedSize,
		Total:  trailer.UncompressedSize,
	})
	uninstallPath := filepath.Join(opts.InstallDir, "uninstall.exe")
	if err := CopyStub(opts.ExePath, trailer.PayloadOffset, uninstallPath); err != nil {
		return fmt.Errorf("installer: create uninstaller: %w", err)
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	if !opts.SkipLibMPV {
		if err := installLibMPVStep(ctx, opts, trailer, onProgress); err != nil {
			return err
		}
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	emitProgress(onProgress, Progress{
		Stage:  StageShortcuts,
		Detail: "正在创建快捷方式",
		Done:   trailer.UncompressedSize,
		Total:  trailer.UncompressedSize,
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
		Done:   trailer.UncompressedSize,
		Total:  trailer.UncompressedSize,
	})
	meta := InstallMeta{
		Dir:         opts.InstallDir,
		Version:     opts.Version,
		EstimatedKB: estimateInstallKB(trailer),
	}
	if err := RegisterUninstall(meta); err != nil {
		return fmt.Errorf("installer: register uninstall information: %w", err)
	}

	emitProgress(onProgress, Progress{
		Stage:  StageDone,
		Detail: "安装完成",
		Done:   trailer.UncompressedSize,
		Total:  trailer.UncompressedSize,
	})
	return nil
}

func installLibMPVStep(ctx context.Context, opts InstallOptions, trailer Trailer, onProgress func(Progress)) error {
	if opts.LocalLibMPVPath != "" {
		emitProgress(onProgress, Progress{Stage: StageLibMPV, Detail: "正在安装本地 libmpv 组件"})
		if err := InstallLocalLibMPV(opts.LocalLibMPVPath, opts.InstallDir); err != nil {
			return fmt.Errorf("installer: install local libmpv: %w", err)
		}
		emitProgress(onProgress, Progress{
			Stage:  StageLibMPV,
			Detail: "libmpv 组件安装完成",
			Done:   trailer.UncompressedSize,
			Total:  trailer.UncompressedSize,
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
		Done:   trailer.UncompressedSize,
		Total:  trailer.UncompressedSize,
	})
	return nil
}

func estimateInstallKB(t Trailer) uint32 {
	total := t.PayloadOffset + t.UncompressedSize + t.PayloadOffset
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
	"PiliFlow.exe",
	"PiliFlow.exe.old",
	"PiliFlow.exe.new",
	"libmpv-2.dll",
	"LICENSE",
	"libmpv.LICENSE",
	"LICENSE.LGPL",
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
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				if isExecutableOrDLL(name) {
					recordErr(fmt.Errorf("%s: %s: %w", errFileLockedMessage, path, err))
				} else {
					recordErr(fmt.Errorf("installer: remove %s: %w", path, err))
				}
			}
		}
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	if opts.RemoveUserData {
		emitProgress(onProgress, Progress{Stage: StageCleanup, Detail: "正在清理用户数据"})
		var userDirs []string
		if configDir, err := os.UserConfigDir(); err == nil && configDir != "" {
			userDirs = append(userDirs, filepath.Join(configDir, "PiliFlow"))
		}
		if cacheDir, err := os.UserCacheDir(); err == nil && cacheDir != "" {
			userDirs = append(userDirs, filepath.Join(cacheDir, "mygo-netimage"))
		}
		for _, dir := range userDirs {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := os.RemoveAll(dir); err != nil {
				recordErr(fmt.Errorf("installer: remove user data %s: %w", dir, err))
			}
		}
	}

	emitProgress(onProgress, Progress{Stage: StageCleanup, Detail: "正在完成卸载"})
	if opts.SelfExePath != "" && pathWithinDir(opts.SelfExePath, opts.InstallDir) {
		if err := ScheduleSelfDelete(opts.SelfExePath, opts.InstallDir); err != nil {
			recordErr(fmt.Errorf("installer: schedule uninstaller cleanup: %w", err))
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

func isDirNotEmptyError(err error) bool {
	if err == nil {
		return false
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
