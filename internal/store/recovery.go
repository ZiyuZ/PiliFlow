package store

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
)

// LoadForStartup runs before the UI loop. Disable writes only when the
// original could not be read or preserved. Keep earlier backups intact.
func LoadForStartup[T any](path string, load func(string) (T, error)) (T, string, string) {
	data, err := load(path)
	if err == nil || path == "" {
		return data, path, ""
	}
	log.Print(err)
	name := filepath.Base(path)
	var fileErr *os.PathError
	if errors.As(err, &fileErr) {
		return data, "", name + " 读取失败，本次运行暂停保存该文件"
	}
	backup, err := backupFile(path)
	if err != nil {
		log.Print(err)
		return data, "", name + " 备份失败，本次运行暂停保存该文件"
	}
	return data, path, name + " 损坏，已备份为 " + filepath.Base(backup) + " 并恢复默认值"
}

func backupFile(path string) (string, error) {
	in, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer in.Close()
	for i := 0; ; i++ {
		dest := path + ".bak"
		if i > 0 {
			dest = fmt.Sprintf("%s.%d.bak", path, i)
		}
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = io.Copy(out, in)
		if err == nil {
			err = out.Sync()
		}
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			_ = os.Remove(dest)
			return "", err
		}
		return dest, nil
	}
}
