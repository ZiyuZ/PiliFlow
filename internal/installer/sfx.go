// Package installer implements PiliFlow's self-built Windows installer and
// uninstaller engine. It is pure Go (no CGO, no PowerShell, no NSIS): a
// Brotli-compressed tar payload is appended to a native stub executable with a
// fixed 68-byte little-endian trailer, and Windows shell/registry integration
// is done directly through the Win32 and COM APIs.
package installer

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/andybalholm/brotli"
)

const (
	trailerMagic    = "PLFWSTUP"
	formatVersion   = 1
	trailerSize     = 68
	defaultQuality  = 11
	minQuality      = 1
	maxQuality      = 11
	payloadChunkBuf = 64 * 1024
)

// ErrNoPayload is returned when an executable does not end with a valid SFX
// trailer (for example, when the bare stub executable is run without a packed
// payload).
var ErrNoPayload = errors.New("installer: executable has no embedded SFX payload")

// ErrChecksumMismatch is returned when the compressed payload bytes do not
// match the SHA-256 digest stored in the trailer.
var ErrChecksumMismatch = errors.New("installer: SFX payload checksum mismatch")

// errFileLockedMessage is shown to the user when a running PiliFlow instance
// keeps an .exe or .dll file open during extraction.
const errFileLockedMessage = "无法覆盖正在运行的文件，请先关闭 PiliFlow 后重试"

// Trailer is the fixed 68-byte footer appended to the end of the final setup
// executable. All integer fields are stored little-endian.
type Trailer struct {
	Magic            [8]byte
	FormatVersion    uint32
	PayloadOffset    int64
	PayloadSize      int64
	UncompressedSize int64
	PayloadSHA256    [32]byte
}

func trailerMagicBytes() [8]byte {
	var magic [8]byte
	copy(magic[:], trailerMagic)
	return magic
}

func (t Trailer) encode() []byte {
	buf := make([]byte, trailerSize)
	copy(buf[0:8], t.Magic[:])
	binary.LittleEndian.PutUint32(buf[8:12], t.FormatVersion)
	binary.LittleEndian.PutUint64(buf[12:20], uint64(t.PayloadOffset))
	binary.LittleEndian.PutUint64(buf[20:28], uint64(t.PayloadSize))
	binary.LittleEndian.PutUint64(buf[28:36], uint64(t.UncompressedSize))
	copy(buf[36:68], t.PayloadSHA256[:])
	return buf
}

func decodeTrailer(buf []byte) Trailer {
	var t Trailer
	copy(t.Magic[:], buf[0:8])
	t.FormatVersion = binary.LittleEndian.Uint32(buf[8:12])
	t.PayloadOffset = int64(binary.LittleEndian.Uint64(buf[12:20]))
	t.PayloadSize = int64(binary.LittleEndian.Uint64(buf[20:28]))
	t.UncompressedSize = int64(binary.LittleEndian.Uint64(buf[28:36]))
	copy(t.PayloadSHA256[:], buf[36:68])
	return t
}

func normalizeQuality(quality int) int {
	if quality <= 0 {
		return defaultQuality
	}
	if quality < minQuality {
		return minQuality
	}
	if quality > maxQuality {
		return maxQuality
	}
	return quality
}

type payloadFile struct {
	absPath string
	relPath string // forward-slash path relative to sourceDir
	size    int64
}

// PackSFX builds a self-extracting setup executable by copying stubPath and
// appending a Brotli-compressed tar stream of sourceDir followed by the
// 68-byte trailer. It writes to a temporary file next to outPath and atomically
// renames it into place on success.
func PackSFX(stubPath, sourceDir, outPath string, quality int) (Trailer, error) {
	var zero Trailer
	quality = normalizeQuality(quality)
	if stubPath == "" {
		return zero, errors.New("installer: stub path is empty")
	}
	if sourceDir == "" {
		return zero, errors.New("installer: source directory is empty")
	}
	if outPath == "" {
		return zero, errors.New("installer: output path is empty")
	}

	stubInfo, err := os.Stat(stubPath)
	if err != nil {
		return zero, fmt.Errorf("installer: stat stub %s: %w", stubPath, err)
	}
	if !stubInfo.Mode().IsRegular() {
		return zero, fmt.Errorf("installer: stub %s is not a regular file", stubPath)
	}
	srcInfo, err := os.Stat(sourceDir)
	if err != nil {
		return zero, fmt.Errorf("installer: stat source directory %s: %w", sourceDir, err)
	}
	if !srcInfo.IsDir() {
		return zero, fmt.Errorf("installer: source %s is not a directory", sourceDir)
	}

	files, err := collectPayloadFiles(sourceDir)
	if err != nil {
		return zero, err
	}

	outDir := filepath.Dir(outPath)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return zero, fmt.Errorf("installer: create output directory %s: %w", outDir, err)
	}

	tmp, err := os.CreateTemp(outDir, filepath.Base(outPath)+".*.tmp")
	if err != nil {
		return zero, fmt.Errorf("installer: create temporary output file: %w", err)
	}
	tmpPath := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			tmp.Close()
			os.Remove(tmpPath)
		}
	}()

	stub, err := os.Open(stubPath)
	if err != nil {
		return zero, fmt.Errorf("installer: open stub %s: %w", stubPath, err)
	}
	payloadOffset, copyErr := io.Copy(tmp, stub)
	closeErr := stub.Close()
	if copyErr != nil {
		return zero, fmt.Errorf("installer: copy stub %s: %w", stubPath, copyErr)
	}
	if closeErr != nil {
		return zero, fmt.Errorf("installer: close stub %s: %w", stubPath, closeErr)
	}

	payloadHasher := sha256.New()
	compressed := brotli.NewWriterLevel(io.MultiWriter(tmp, payloadHasher), quality)
	tw := tar.NewWriter(compressed)

	var uncompressed int64
	for _, pf := range files {
		hdr := &tar.Header{
			Name:     pf.relPath,
			Mode:     int64(payloadFileMode(pf.relPath)),
			Size:     pf.size,
			Typeflag: tar.TypeReg,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return zero, fmt.Errorf("installer: write tar header %s: %w", pf.relPath, err)
		}
		if pf.size > 0 {
			f, err := os.Open(pf.absPath)
			if err != nil {
				return zero, fmt.Errorf("installer: open payload file %s: %w", pf.absPath, err)
			}
			n, copyErr := io.Copy(tw, f)
			closeErr := f.Close()
			if copyErr != nil {
				return zero, fmt.Errorf("installer: add payload file %s: %w", pf.relPath, copyErr)
			}
			if closeErr != nil {
				return zero, fmt.Errorf("installer: close payload file %s: %w", pf.absPath, closeErr)
			}
			if n != pf.size {
				return zero, fmt.Errorf("installer: payload file %s changed while packing (read %d of %d bytes)", pf.relPath, n, pf.size)
			}
		}
		uncompressed += pf.size
	}
	if err := tw.Close(); err != nil {
		return zero, fmt.Errorf("installer: flush tar stream: %w", err)
	}
	if err := compressed.Close(); err != nil {
		return zero, fmt.Errorf("installer: flush brotli stream: %w", err)
	}

	endPos, err := tmp.Seek(0, io.SeekCurrent)
	if err != nil {
		return zero, fmt.Errorf("installer: determine payload size: %w", err)
	}
	payloadSize := endPos - payloadOffset

	var digest [32]byte
	copy(digest[:], payloadHasher.Sum(nil))
	trailer := Trailer{
		Magic:            trailerMagicBytes(),
		FormatVersion:    formatVersion,
		PayloadOffset:    payloadOffset,
		PayloadSize:      payloadSize,
		UncompressedSize: uncompressed,
		PayloadSHA256:    digest,
	}
	if _, err := tmp.Write(trailer.encode()); err != nil {
		return zero, fmt.Errorf("installer: write SFX trailer: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return zero, fmt.Errorf("installer: sync output file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return zero, fmt.Errorf("installer: close output file: %w", err)
	}
	if err := os.Rename(tmpPath, outPath); err != nil {
		return zero, fmt.Errorf("installer: move setup executable into place: %w", err)
	}
	committed = true
	return trailer, nil
}

func collectPayloadFiles(sourceDir string) ([]payloadFile, error) {
	absSource, err := filepath.Abs(sourceDir)
	if err != nil {
		return nil, fmt.Errorf("installer: resolve source directory %s: %w", sourceDir, err)
	}
	var files []payloadFile
	err = filepath.WalkDir(absSource, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == absSource {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(absSource, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if shouldSkipPayloadFile(rel) {
			return nil
		}
		files = append(files, payloadFile{
			absPath: p,
			relPath: rel,
			size:    info.Size(),
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("installer: scan source directory %s: %w", sourceDir, err)
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].relPath < files[j].relPath
	})
	return files, nil
}

// shouldSkipPayloadFile reports whether a file inside the source directory
// must not be packed: other setup executables, the uninstaller copy, update
// leftovers, and hidden/temporary files.
func shouldSkipPayloadFile(rel string) bool {
	base := path.Base(rel)
	lower := strings.ToLower(base)
	switch {
	case lower == "uninstall.exe":
		return true
	case strings.HasSuffix(lower, ".old"):
		return true
	case strings.HasSuffix(lower, ".new"):
		return true
	case strings.HasSuffix(lower, ".tmp"):
		return true
	case strings.HasPrefix(lower, "."):
		return true
	case strings.HasPrefix(lower, "~"):
		return true
	case strings.HasSuffix(lower, ".exe") && strings.Contains(lower, "-setup"):
		return true
	}
	return false
}

func payloadFileMode(rel string) os.FileMode {
	switch strings.ToLower(path.Ext(rel)) {
	case ".exe", ".dll":
		return 0o755
	default:
		return 0o644
	}
}

// ReadTrailer reads and validates the 68-byte trailer at the end of exePath.
func ReadTrailer(exePath string) (Trailer, error) {
	var zero Trailer
	f, err := os.Open(exePath)
	if err != nil {
		return zero, fmt.Errorf("installer: open %s: %w", exePath, err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return zero, fmt.Errorf("installer: stat %s: %w", exePath, err)
	}
	size := info.Size()
	if size < trailerSize {
		return zero, fmt.Errorf("%w: %s is too small (%d bytes)", ErrNoPayload, exePath, size)
	}
	buf := make([]byte, trailerSize)
	if _, err := f.ReadAt(buf, size-trailerSize); err != nil {
		return zero, fmt.Errorf("installer: read trailer from %s: %w", exePath, err)
	}
	t := decodeTrailer(buf)
	if string(t.Magic[:]) != trailerMagic {
		return zero, fmt.Errorf("%w: trailer magic not found in %s", ErrNoPayload, exePath)
	}
	if t.FormatVersion != formatVersion {
		return zero, fmt.Errorf("%w: unsupported trailer format version %d", ErrNoPayload, t.FormatVersion)
	}
	if t.PayloadOffset <= 0 || t.PayloadSize <= 0 {
		return zero, fmt.Errorf("%w: invalid payload range (offset=%d size=%d)", ErrNoPayload, t.PayloadOffset, t.PayloadSize)
	}
	payloadArea := size - trailerSize
	if t.PayloadOffset > payloadArea || t.PayloadSize > payloadArea-t.PayloadOffset || t.PayloadOffset+t.PayloadSize != payloadArea {
		return zero, fmt.Errorf("%w: payload range [%d, %d) does not match file size %d", ErrNoPayload, t.PayloadOffset, t.PayloadOffset+t.PayloadSize, size)
	}
	return t, nil
}

// ExtractPayload verifies the compressed payload checksum, then decompresses
// and extracts the tar stream into destDir atomically and without allowing
// path traversal.
func ExtractPayload(ctx context.Context, exePath string, trailer Trailer, destDir string, onProgress func(done, total int64, currentFile string)) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if trailer.PayloadOffset <= 0 || trailer.PayloadSize <= 0 {
		return fmt.Errorf("%w: invalid payload range (offset=%d size=%d)", ErrNoPayload, trailer.PayloadOffset, trailer.PayloadSize)
	}
	if destDir == "" {
		return errors.New("installer: destination directory is empty")
	}

	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return fmt.Errorf("installer: resolve destination %s: %w", destDir, err)
	}
	if err := os.MkdirAll(absDest, 0o755); err != nil {
		return fmt.Errorf("installer: create destination directory %s: %w", destDir, err)
	}

	f, err := os.Open(exePath)
	if err != nil {
		return fmt.Errorf("installer: open %s: %w", exePath, err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("installer: stat %s: %w", exePath, err)
	}
	if trailer.PayloadOffset > info.Size() || trailer.PayloadSize > info.Size()-trailer.PayloadOffset {
		return fmt.Errorf("%w: payload range exceeds file size", ErrNoPayload)
	}

	hasher := sha256.New()
	if _, err := io.Copy(hasher, io.NewSectionReader(f, trailer.PayloadOffset, trailer.PayloadSize)); err != nil {
		return fmt.Errorf("installer: verify payload checksum: %w", err)
	}
	if subtle.ConstantTimeCompare(hasher.Sum(nil), trailer.PayloadSHA256[:]) != 1 {
		return fmt.Errorf("%w: expected %x, got %x", ErrChecksumMismatch, trailer.PayloadSHA256, hasher.Sum(nil))
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	payload := io.NewSectionReader(f, trailer.PayloadOffset, trailer.PayloadSize)
	tr := tar.NewReader(brotli.NewReader(payload))

	total := trailer.UncompressedSize
	if total < 0 {
		total = 0
	}
	var done int64
	report := func(current string) {
		if onProgress != nil {
			onProgress(done, total, current)
		}
	}
	report("")

	buf := make([]byte, payloadChunkBuf)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("installer: read payload archive: %w", err)
		}
		if hdr.Typeflag == tar.TypeXGlobalHeader || hdr.Typeflag == tar.TypeXHeader {
			continue
		}

		target, rel, err := safePayloadPath(absDest, hdr.Name)
		if err != nil {
			return err
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return fmt.Errorf("installer: create directory %s: %w", target, err)
			}
			continue
		case tar.TypeReg, tar.TypeRegA:
			// handled below
		case tar.TypeSymlink, tar.TypeLink:
			return fmt.Errorf("installer: payload entry %q: links are not allowed", hdr.Name)
		default:
			return fmt.Errorf("installer: payload entry %q: unsupported tar entry type %q", hdr.Name, hdr.Typeflag)
		}

		report(rel)
		parent := filepath.Dir(target)
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return fmt.Errorf("installer: create directory %s: %w", parent, err)
		}

		tmp, err := os.CreateTemp(parent, filepath.Base(target)+".*.tmp")
		if err != nil {
			return fmt.Errorf("installer: create temporary file for %s: %w", target, err)
		}
		tmpPath := tmp.Name()
		cleanup := func() {
			tmp.Close()
			os.Remove(tmpPath)
		}

		for {
			if err := ctx.Err(); err != nil {
				cleanup()
				return err
			}
			n, readErr := tr.Read(buf)
			if n > 0 {
				if _, err := tmp.Write(buf[:n]); err != nil {
					cleanup()
					return fmt.Errorf("installer: write %s: %w", target, err)
				}
				done += int64(n)
				report(rel)
			}
			if readErr == io.EOF {
				break
			}
			if readErr != nil {
				cleanup()
				return fmt.Errorf("installer: extract %s: %w", rel, readErr)
			}
		}

		if err := tmp.Close(); err != nil {
			os.Remove(tmpPath)
			return fmt.Errorf("installer: close %s: %w", target, err)
		}
		if err := os.Chmod(tmpPath, payloadFileMode(rel)); err != nil {
			os.Remove(tmpPath)
			return fmt.Errorf("installer: set permissions on %s: %w", target, err)
		}
		if err := os.Rename(tmpPath, target); err != nil {
			os.Remove(tmpPath)
			if isExecutableOrDLL(rel) && fileExists(target) {
				return fmt.Errorf("%s: %s: %w", errFileLockedMessage, target, err)
			}
			return fmt.Errorf("installer: install %s: %w", target, err)
		}
		report(rel)
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	report("")
	return nil
}

func isExecutableOrDLL(rel string) bool {
	switch strings.ToLower(path.Ext(rel)) {
	case ".exe", ".dll":
		return true
	}
	return false
}

func fileExists(name string) bool {
	_, err := os.Stat(name)
	return err == nil
}

// safePayloadPath validates a tar entry name and resolves it inside destDir.
// It rejects absolute paths, drive-qualified paths, any ".." component, and
// anything that would escape destDir after joining.
func safePayloadPath(destDir, name string) (target string, rel string, err error) {
	if name == "" {
		return "", "", errors.New("installer: payload contains an entry with an empty name")
	}
	if strings.ContainsRune(name, 0) {
		return "", "", fmt.Errorf("installer: unsafe payload path %q: contains NUL byte", name)
	}
	normalized := strings.ReplaceAll(name, "\\", "/")
	if strings.HasPrefix(normalized, "/") || filepath.IsAbs(name) || path.IsAbs(normalized) || strings.Contains(normalized, ":") {
		return "", "", fmt.Errorf("installer: unsafe payload path %q: absolute paths are not allowed", name)
	}
	for _, part := range strings.Split(normalized, "/") {
		if part == ".." {
			return "", "", fmt.Errorf("installer: unsafe payload path %q: path traversal is not allowed", name)
		}
	}
	cleaned := path.Clean(normalized)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", "", fmt.Errorf("installer: unsafe payload path %q: invalid path", name)
	}
	target = filepath.Join(destDir, filepath.FromSlash(cleaned))
	relative, relErr := filepath.Rel(destDir, target)
	if relErr != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
		return "", "", fmt.Errorf("installer: unsafe payload path %q: escapes destination directory", name)
	}
	return target, filepath.ToSlash(cleaned), nil
}

// CopyStub copies only the stub bytes [0, payloadOffset) of exePath to
// destPath atomically with 0755 permissions. This produces a lightweight
// uninstaller copy without the compressed payload.
func CopyStub(exePath string, payloadOffset int64, destPath string) error {
	if payloadOffset <= 0 {
		return fmt.Errorf("installer: invalid stub length %d", payloadOffset)
	}
	if destPath == "" {
		return errors.New("installer: destination path is empty")
	}
	src, err := os.Open(exePath)
	if err != nil {
		return fmt.Errorf("installer: open %s: %w", exePath, err)
	}
	defer src.Close()

	info, err := src.Stat()
	if err != nil {
		return fmt.Errorf("installer: stat %s: %w", exePath, err)
	}
	if payloadOffset > info.Size() {
		return fmt.Errorf("installer: stub length %d exceeds %s size %d", payloadOffset, exePath, info.Size())
	}

	dir := filepath.Dir(destPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("installer: create directory %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(destPath)+".*.tmp")
	if err != nil {
		return fmt.Errorf("installer: create temporary file for %s: %w", destPath, err)
	}
	tmpPath := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			tmp.Close()
			os.Remove(tmpPath)
		}
	}()

	if _, err := io.CopyN(tmp, src, payloadOffset); err != nil {
		return fmt.Errorf("installer: copy stub bytes to %s: %w", destPath, err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("installer: sync %s: %w", destPath, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("installer: close %s: %w", destPath, err)
	}
	if err := os.Chmod(tmpPath, 0o755); err != nil {
		return fmt.Errorf("installer: set permissions on %s: %w", destPath, err)
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		return fmt.Errorf("installer: move %s into place: %w", destPath, err)
	}
	committed = true
	return nil
}
