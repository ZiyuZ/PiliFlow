package bundle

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
// RemoveBackup can remove the backup on the next start.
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

// RemoveBackup waits for Windows to release the previous executable.
func RemoveBackup(exePath string) {
	oldPath := exePath + ".old"
	for i := 0; i <= cleanupOldRetries; i++ {
		if err := os.Remove(oldPath); err == nil || errors.Is(err, os.ErrNotExist) {
			return
		}
		time.Sleep(cleanupOldInterval)
	}
}
