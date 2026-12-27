// Package bundle shares the Windows single-file format between the release
// builder, the first-run bootstrap and the in-app updater.
package bundle

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/andybalholm/brotli"
)

// The staged app requests in-place expansion after a GUI or CLI portable choice.
const PortableExit = 42
const marker = "PiliFlow"
const trailerSize = 8 + len(marker)

// Write appends the compressed application to the launcher. The trailer
// locates the payload without depending on PE section layout.
func Write(dst io.Writer, launcher, app io.Reader) error {
	offset, err := io.Copy(dst, launcher)
	if err != nil {
		return err
	}
	w := brotli.NewWriterOptions(dst, brotli.WriterOptions{Quality: 11, LGWin: 24})
	if _, err := io.Copy(w, app); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	var trailer [trailerSize]byte
	binary.LittleEndian.PutUint64(trailer[:], uint64(offset))
	copy(trailer[8:], marker)
	_, err = dst.Write(trailer[:])
	return err
}

// Extract stages the application without running the downloaded launcher.
func Extract(src *os.File, dest string) error {
	info, err := src.Stat()
	if err != nil {
		return err
	}
	end := info.Size() - int64(trailerSize)
	var trailer [trailerSize]byte
	if _, err := src.ReadAt(trailer[:], end); err != nil {
		return err
	}
	offset := int64(binary.LittleEndian.Uint64(trailer[:]))
	if string(trailer[8:]) != marker || offset <= 0 || offset >= end {
		return errors.New("无法识别 PiliFlow 程序包")
	}
	r := brotli.NewReader(io.NewSectionReader(src, offset, end-offset))
	out, err := os.CreateTemp(filepath.Dir(dest), ".piliflow-*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	const limit = 256 << 20
	n, err := io.Copy(out, io.LimitReader(r, limit+1))
	if err := errors.Join(err, out.Close()); err != nil {
		return err
	}
	if n == 0 || n > limit {
		return errors.New("主程序大小异常")
	}
	if err := os.Chmod(out.Name(), 0755); err != nil {
		return err
	}
	return os.Rename(out.Name(), dest)
}
