package updater

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

const (
	cleanupOldRetries  = 10
	cleanupOldInterval = 150 * time.Millisecond
)

// ApplyInPlace swaps the staged executable into targetExePath using only
// renames. The currently running executable is renamed to targetExePath+".old";
// if putting the staged file in its place fails, the original executable is
// restored. After a successful call the caller should relaunch the app, and
// CleanupOldBinary can remove the backup on the next start.
func ApplyInPlace(targetExePath, stagedExePath string) error {
	if strings.TrimSpace(targetExePath) == "" {
		return errors.New("目标程序路径为空")
	}
	if strings.TrimSpace(stagedExePath) == "" {
		return errors.New("新版本程序路径为空")
	}

	oldPath := targetExePath + ".old"
	if err := os.Remove(oldPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("清理旧版本备份失败: %w", err)
	}

	info, err := os.Stat(stagedExePath)
	if err != nil {
		return fmt.Errorf("新版本程序不存在: %w", err)
	}
	if !info.Mode().IsRegular() {
		return errors.New("新版本程序不是普通文件")
	}
	if info.Size() == 0 {
		return errors.New("新版本程序为空")
	}

	if err := os.Rename(targetExePath, oldPath); err != nil {
		return fmt.Errorf("备份当前程序失败: %w", err)
	}
	if err := os.Rename(stagedExePath, targetExePath); err != nil {
		if rollbackErr := os.Rename(oldPath, targetExePath); rollbackErr != nil {
			return fmt.Errorf("替换程序失败: %w；回滚失败: %v", err, rollbackErr)
		}
		return fmt.Errorf("替换程序失败，已回滚: %w", err)
	}
	return nil
}

// CleanupOldBinary removes stale update files next to the executable.
// targetExePath+".new" is removed immediately, while targetExePath+".old" is
// retried in the background for a short time because Windows may still hold
// the previous process's executable handle for a moment after relaunch.
func CleanupOldBinary(exePath string) {
	if strings.TrimSpace(exePath) == "" {
		p, err := os.Executable()
		if err != nil || p == "" {
			return
		}
		exePath = p
	}

	_ = os.Remove(exePath + ".new")

	oldPath := exePath + ".old"
	err := os.Remove(oldPath)
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return
	}
	go func() {
		for i := 0; i < cleanupOldRetries; i++ {
			time.Sleep(cleanupOldInterval)
			if err := os.Remove(oldPath); err == nil || errors.Is(err, os.ErrNotExist) {
				return
			}
		}
	}()
}
