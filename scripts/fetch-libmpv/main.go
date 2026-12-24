// Command fetch-libmpv downloads, verifies, and extracts the LGPL Windows
// x86_64 libmpv-2.dll from zhongfly/mpv-winbuild. It is pure Go (no CGO, no
// PowerShell, no external 7z binary) so it runs identically on Windows, macOS,
// and Linux CI.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/bodgit/sevenzip"
)

// Upstream LGPL build identity and archive checksum. To upgrade, update these
// constants and the SHA-256 together.
const (
	libmpvReleaseTag = "2026-12-23-af4a2cd749"
	libmpvCommit     = "af4a2cd749"
	libmpvArchiveURL = "https://github.com/zhongfly/mpv-winbuild/releases/download/2026-12-23-af4a2cd749/mpv-dev-lgpl-x86_64-20261223-git-af4a2cd749.7z"
	libmpvArchiveSHA = "832335f33d41f659cd246e0497b931c7ce3c315dd6cb76718ba999bedf9c7774"
)

const (
	dllName     = "libmpv-2.dll"
	licenseName = "libmpv.LICENSE"
)

func main() {
	outDir := flag.String("out", ".local/bin", "output directory for libmpv-2.dll and libmpv.LICENSE")
	cacheDir := flag.String("cache", ".local/cache/libmpv", "download cache directory for the verified .7z archive")
	force := flag.Bool("force", false, "re-extract even if libmpv-2.dll already exists in -out")
	flag.Parse()

	if flag.NArg() > 0 {
		fatalf("unexpected arguments: %s", strings.Join(flag.Args(), " "))
	}
	if err := run(*outDir, *cacheDir, *force); err != nil {
		fatalf("%v", err)
	}
}

func run(outDir, cacheDir string, force bool) error {
	archivePath := filepath.Join(cacheDir, path.Base(libmpvArchiveURL))

	if err := ensureArchive(archivePath, libmpvArchiveURL, libmpvArchiveSHA); err != nil {
		return err
	}

	dllPath := filepath.Join(outDir, dllName)
	licensePath := filepath.Join(outDir, licenseName)

	if !force {
		if info, err := os.Stat(dllPath); err == nil {
			fmt.Printf("libmpv already present: %s (%s), skipping extraction (use -force to re-extract)\n", dllPath, formatBytes(info.Size()))
			return nil
		}
	}

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return fmt.Errorf("create output directory %s: %w", outDir, err)
	}

	zr, err := sevenzip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open archive %s: %w", archivePath, err)
	}
	defer zr.Close()

	var dllFile *sevenzip.File
	var bundledLicenses []*sevenzip.File
	for _, f := range zr.File {
		name := archiveBaseName(f.Name)
		lower := strings.ToLower(name)
		switch {
		case lower == dllName:
			dllFile = f
		case strings.HasSuffix(lower, ".dll"):
			// Only the exact libmpv-2.dll is extracted.
		case isLicenseFile(lower):
			bundledLicenses = append(bundledLicenses, f)
		}
	}
	if dllFile == nil {
		return fmt.Errorf("archive %s does not contain %s", archivePath, dllName)
	}

	dllSize, err := extractFile(dllFile, dllPath)
	if err != nil {
		return fmt.Errorf("extract %s: %w", dllName, err)
	}
	fmt.Printf("extracted %s (%s)\n", dllPath, formatBytes(dllSize))

	notice, err := buildLicenseNotice(bundledLicenses)
	if err != nil {
		return fmt.Errorf("build %s: %w", licenseName, err)
	}
	if err := writeFileAtomic(licensePath, notice, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", licensePath, err)
	}
	fmt.Printf("wrote %s (%s)\n", licensePath, formatBytes(int64(len(notice))))

	return nil
}

// ensureArchive makes sure archivePath exists and matches wantSHA. A matching
// cached file is reused; otherwise the archive is streamed to a temporary file,
// hashed while downloading, and atomically renamed only after verification.
func ensureArchive(archivePath, url, wantSHA string) error {
	if sum, size, err := fileSHA256(archivePath); err == nil {
		if strings.EqualFold(sum, wantSHA) {
			fmt.Printf("using cached archive: %s (%s)\n", archivePath, formatBytes(size))
			fmt.Printf("verified SHA-256: %s\n", sum)
			return nil
		}
		fmt.Printf("cached archive checksum mismatch (got %s), re-downloading\n", sum)
	}

	if err := os.MkdirAll(filepath.Dir(archivePath), 0o755); err != nil {
		return fmt.Errorf("create cache directory %s: %w", filepath.Dir(archivePath), err)
	}

	fmt.Printf("downloading %s\n", url)
	tmp, err := os.CreateTemp(filepath.Dir(archivePath), filepath.Base(archivePath)+".*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary download file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		tmp.Close()
		os.Remove(tmpPath)
	}

	client := &http.Client{Timeout: 10 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		cleanup()
		return fmt.Errorf("download %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		cleanup()
		return fmt.Errorf("download %s: unexpected HTTP status %s", url, resp.Status)
	}

	h := sha256.New()
	size, copyErr := io.Copy(io.MultiWriter(tmp, h), resp.Body)
	closeErr := tmp.Close()
	if copyErr != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("download %s: %w", url, copyErr)
	}
	if closeErr != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("write downloaded archive: %w", closeErr)
	}

	gotSHA := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(gotSHA, wantSHA) {
		os.Remove(tmpPath)
		return fmt.Errorf("SHA-256 mismatch for %s: got %s, want %s", url, gotSHA, wantSHA)
	}
	if err := os.Rename(tmpPath, archivePath); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("cache downloaded archive: %w", err)
	}

	fmt.Printf("downloaded %s (%s)\n", archivePath, formatBytes(size))
	fmt.Printf("verified SHA-256: %s\n", gotSHA)
	return nil
}

func extractFile(f *sevenzip.File, dst string) (int64, error) {
	rc, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer rc.Close()

	tmp, err := os.CreateTemp(filepath.Dir(dst), filepath.Base(dst)+".*.tmp")
	if err != nil {
		return 0, err
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		tmp.Close()
		os.Remove(tmpPath)
	}

	n, err := io.Copy(tmp, rc)
	if err != nil {
		cleanup()
		return 0, err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return 0, err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		os.Remove(tmpPath)
		return 0, err
	}
	return n, nil
}

func buildLicenseNotice(bundled []*sevenzip.File) ([]byte, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "libmpv (%s) — LGPL-2.1-or-later\n", dllName)
	b.WriteString("======================================================================\n\n")
	b.WriteString("This build of libmpv is dynamically linked and distributed under the\n")
	b.WriteString("GNU Lesser General Public License, version 2.1 or (at your option) any\n")
	b.WriteString("later version (LGPL-2.1-or-later).\n\n")
	b.WriteString("Upstream project: mpv (https://mpv.io)\n")
	b.WriteString("Windows build provider: zhongfly/mpv-winbuild\n")
	fmt.Fprintf(&b, "Source archive: %s\n", libmpvArchiveURL)
	fmt.Fprintf(&b, "Release tag: %s\n", libmpvReleaseTag)
	fmt.Fprintf(&b, "mpv commit: %s\n", libmpvCommit)
	fmt.Fprintf(&b, "Archive SHA-256: %s\n", libmpvArchiveSHA)
	b.WriteString("License: LGPL-2.1-or-later (https://www.gnu.org/licenses/old-licenses/lgpl-2.1.html)\n")
	b.WriteString("\n")
	b.WriteString("Corresponding source code is available from:\n")
	b.WriteString("  https://github.com/mpv-player/mpv\n")
	b.WriteString("  https://github.com/zhongfly/mpv-winbuild\n")
	b.WriteString("\n")
	b.WriteString("You may obtain a copy of the GNU Lesser General Public License along\n")
	b.WriteString("with this library; if not, see <https://www.gnu.org/licenses/>.\n")
	b.WriteString("This library is distributed in the hope that it will be useful, but\n")
	b.WriteString("WITHOUT ANY WARRANTY; without even the implied warranty of\n")
	b.WriteString("MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the GNU\n")
	b.WriteString("Lesser General Public License for more details.\n")

	for _, f := range bundled {
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("open bundled license %s: %w", f.Name, err)
		}
		data, readErr := io.ReadAll(rc)
		rc.Close()
		if readErr != nil {
			return nil, fmt.Errorf("read bundled license %s: %w", f.Name, readErr)
		}
		if len(data) == 0 {
			continue
		}
		b.WriteString("\n\n======================================================================\n")
		fmt.Fprintf(&b, "Bundled license file from archive: %s\n", f.Name)
		b.WriteString("======================================================================\n\n")
		b.Write(data)
		if data[len(data)-1] != '\n' {
			b.WriteByte('\n')
		}
	}

	return []byte(b.String()), nil
}

func writeFileAtomic(dst string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(dst), filepath.Base(dst)+".*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return err
	}
	if err := os.Chmod(tmpPath, perm); err != nil {
		os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		os.Remove(tmpPath)
		return err
	}
	return nil
}

func fileSHA256(name string) (string, int64, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func archiveBaseName(name string) string {
	// 7z archives store '/', but normalize backslashes defensively.
	return path.Base(strings.ReplaceAll(name, "\\", "/"))
}

func isLicenseFile(lower string) bool {
	if !strings.Contains(lower, "license") && !strings.Contains(lower, "copying") && !strings.Contains(lower, "copyright") {
		return false
	}
	// Skip directories and non-text noise; keep common license file names.
	switch path.Ext(lower) {
	case ".dll", ".exe", ".a", ".lib", ".pdb", ".html", ".htm", ".png", ".ico":
		return false
	}
	return true
}

func formatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.2f %ciB (%d bytes)", float64(n)/float64(div), "KMGTPE"[exp], n)
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "fetch-libmpv: "+format+"\n", args...)
	os.Exit(1)
}
