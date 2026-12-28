package installer

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const (
	// Update the release and its archive digest together. Existing installations
	// keep their engine unless the user explicitly downloads a replacement.
	mpvReleaseURL    = "https://github.com/ZiyuZ/PiliFlow/releases/download/libmpv-slim-0.42.0-r1/"
	mpvArchiveSHA256 = "ce741166c4bae4c2a3954b30e38738c57b4f04c558efab3584edfcdd1cd6fa1d"

	MPVArchiveName        = "libmpv-slim-lgpl-windows-amd64.zip"
	DefaultMPVArchiveURL  = mpvReleaseURL + MPVArchiveName
	DefaultMPVChecksumURL = mpvReleaseURL + "SHA256SUMS"

	mpvDLLName        = "libmpv-2.dll"
	mpvProgressPeriod = 80 * time.Millisecond
	mpvChecksumLimit  = 1 << 20 // 1 MiB
)

// MPVSource describes where to fetch the slim libmpv archive and how to
// verify it.
type MPVSource struct {
	ArchiveURL     string
	ChecksumURL    string
	ExpectedSHA256 string // optional pinned SHA-256; if empty, fetched from ChecksumURL
	HTTP           *http.Client
}

// DefaultMPVSource returns the built-in libmpv download source.
func DefaultMPVSource() MPVSource {
	return MPVSource{
		ArchiveURL:     DefaultMPVArchiveURL,
		ChecksumURL:    DefaultMPVChecksumURL,
		ExpectedSHA256: mpvArchiveSHA256,
	}
}

// NewHTTPClient returns an HTTP client suitable for large downloads. It uses
// ProxyFunc (including Windows system proxy settings) and has no overall
// request timeout; callers cancel via context.Context.
func NewHTTPClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = ProxyFunc
	transport.DialContext = (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	transport.TLSHandshakeTimeout = 15 * time.Second
	transport.ResponseHeaderTimeout = 30 * time.Second
	return &http.Client{Transport: transport}
}

// parseWindowsProxy resolves the effective proxy URL from the registry's
// ProxyServer / ProxyOverride values for reqURL. It is a pure helper so it can
// be unit tested on every platform.
func parseWindowsProxy(reqURL *url.URL, proxyServer, proxyOverride string) (*url.URL, error) {
	if reqURL == nil {
		return nil, nil
	}
	server := strings.TrimSpace(proxyServer)
	if server == "" {
		return nil, nil
	}
	if bypassWindowsProxy(reqURL.Hostname(), proxyOverride) {
		return nil, nil
	}

	address := selectWindowsProxyAddress(reqURL.Scheme, server)
	if address == "" {
		return nil, nil
	}
	if !strings.Contains(address, "://") {
		address = "http://" + address
	}
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		// Ignore malformed registry values safely.
		return nil, nil
	}
	return u, nil
}

func selectWindowsProxyAddress(scheme, server string) string {
	if !strings.Contains(server, "=") {
		return strings.TrimSpace(server)
	}
	entries := make(map[string]string)
	for _, part := range strings.Split(server, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		key, value, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		if key != "" && value != "" {
			entries[key] = value
		}
	}
	candidates := []string{}
	switch strings.ToLower(strings.TrimSpace(scheme)) {
	case "https":
		candidates = []string{"https", "http", "socks5", "socks"}
	case "http":
		candidates = []string{"http", "https", "socks5", "socks"}
	default:
		candidates = []string{"socks5", "socks", "http", "https"}
	}
	for _, key := range candidates {
		if value, ok := entries[key]; ok {
			if key == "socks" && !strings.Contains(value, "://") {
				return "socks5://" + value
			}
			return value
		}
	}
	return ""
}

func bypassWindowsProxy(host, proxyOverride string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return false
	}
	for _, raw := range strings.Split(proxyOverride, ";") {
		rule := strings.ToLower(strings.TrimSpace(raw))
		if rule == "" {
			continue
		}
		if rule == "*" {
			return true
		}
		if rule == "<local>" {
			if !strings.Contains(host, ".") && net.ParseIP(host) == nil {
				return true
			}
			continue
		}
		// Strip an optional port from the rule (but keep bare IPv6 intact).
		if h, _, err := net.SplitHostPort(rule); err == nil && h != "" {
			rule = h
		}
		if strings.HasPrefix(rule, "*.") {
			base := rule[2:]
			if base != "" && (host == base || strings.HasSuffix(host, "."+base)) {
				return true
			}
			continue
		}
		if strings.HasPrefix(rule, ".") {
			base := rule[1:]
			if base != "" && (host == base || strings.HasSuffix(host, "."+base)) {
				return true
			}
			continue
		}
		if strings.Contains(rule, "*") {
			if wildcardMatchHost(rule, host) {
				return true
			}
			continue
		}
		if host == rule || strings.HasSuffix(host, "."+rule) {
			return true
		}
	}
	return false
}

func wildcardMatchHost(pattern, host string) bool {
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return host == pattern
	}
	if !strings.HasPrefix(host, parts[0]) {
		return false
	}
	rest := host[len(parts[0]):]
	for i := 1; i < len(parts)-1; i++ {
		idx := strings.Index(rest, parts[i])
		if idx < 0 {
			return false
		}
		rest = rest[idx+len(parts[i]):]
	}
	return strings.HasSuffix(rest, parts[len(parts)-1])
}

// HasLibMPV reports whether dir contains a non-empty libmpv-2.dll file.
func HasLibMPV(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(dir, mpvDLLName))
	if err != nil {
		return false
	}
	return info.Mode().IsRegular() && info.Size() > 0
}

// InstallLocalLibMPV validates a user-selected libmpv-2.dll and atomically
// installs it into destDir.
func InstallLocalLibMPV(srcDLLPath, destDir string) error {
	if strings.TrimSpace(srcDLLPath) == "" {
		return errors.New("所选文件不是有效的 Windows DLL（libmpv-2.dll）")
	}
	if strings.TrimSpace(destDir) == "" {
		return errors.New("installer: install directory is empty")
	}
	info, err := os.Stat(srcDLLPath)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("所选文件不是有效的 Windows DLL（libmpv-2.dll）")
	}
	src, err := os.Open(srcDLLPath)
	if err != nil {
		return errors.New("所选文件不是有效的 Windows DLL（libmpv-2.dll）")
	}
	defer src.Close()

	var magic [2]byte
	if _, err := io.ReadFull(src, magic[:]); err != nil || magic[0] != 'M' || magic[1] != 'Z' {
		return errors.New("所选文件不是有效的 Windows DLL（libmpv-2.dll）")
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("installer: read local libmpv: %w", err)
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return fmt.Errorf("installer: create install directory %s: %w", destDir, err)
	}
	dest := filepath.Join(destDir, mpvDLLName)
	if err := writeFileAtomic(dest, src, 0o755); err != nil {
		return fmt.Errorf("installer: install local libmpv: %w", err)
	}
	return nil
}

// EnsureLibMPV downloads, verifies, and extracts libmpv-2.dll into destDir if
// it is not already present.
func EnsureLibMPV(ctx context.Context, destDir string, src MPVSource, onProgress func(done, total int64)) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(destDir) == "" {
		return errors.New("installer: install directory is empty")
	}
	if HasLibMPV(destDir) {
		return nil
	}
	if strings.TrimSpace(src.ExpectedSHA256) == "" && strings.TrimSpace(src.ChecksumURL) == "" {
		return errors.New("installer: missing libmpv checksum")
	}
	if strings.TrimSpace(src.ArchiveURL) == "" {
		return errors.New("installer: libmpv archive URL is empty")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return fmt.Errorf("installer: create install directory %s: %w", destDir, err)
	}
	client := src.HTTP
	if client == nil {
		client = NewHTTPClient()
	}

	tmpZip, err := os.CreateTemp("", "piliflow-libmpv-*.zip")
	if err != nil {
		return fmt.Errorf("installer: create temporary archive: %w", err)
	}
	tmpZipPath := tmpZip.Name()
	tmpClosed := false
	defer func() {
		if !tmpClosed {
			_ = tmpZip.Close()
		}
		_ = os.Remove(tmpZipPath)
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.ArchiveURL, nil)
	if err != nil {
		return fmt.Errorf("installer: fetch libmpv archive: %w", err)
	}
	req.Header.Set("User-Agent", "PiliFlow/installer")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("installer: download libmpv archive: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("installer: download libmpv archive: HTTP %d", resp.StatusCode)
	}

	const maxArchive = 512 << 20
	total := resp.ContentLength
	if total > maxArchive {
		return errors.New("installer: archive exceeds 512 MiB")
	}
	hasher := sha256.New()
	buf := make([]byte, 32*1024)
	var downloaded int64
	var lastReport time.Time
	report := func(force bool) {
		if onProgress == nil {
			return
		}
		now := time.Now()
		if force || lastReport.IsZero() || now.Sub(lastReport) >= mpvProgressPeriod || (total > 0 && downloaded >= total) {
			lastReport = now
			onProgress(downloaded, total)
		}
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, readErr := resp.Body.Read(buf)
		if downloaded+int64(n) > maxArchive {
			return errors.New("installer: archive exceeds 512 MiB")
		}
		if n > 0 {
			chunk := buf[:n]
			if _, err := tmpZip.Write(chunk); err != nil {
				return fmt.Errorf("installer: write libmpv archive: %w", err)
			}
			_, _ = hasher.Write(chunk)
			downloaded += int64(n)
			report(false)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return fmt.Errorf("installer: download libmpv archive: %w", readErr)
		}
	}
	report(true)
	if err := tmpZip.Sync(); err != nil {
		return fmt.Errorf("installer: sync libmpv archive: %w", err)
	}
	if err := tmpZip.Close(); err != nil {
		tmpClosed = true
		return fmt.Errorf("installer: close libmpv archive: %w", err)
	}
	tmpClosed = true

	gotSum := hex.EncodeToString(hasher.Sum(nil))
	if err := verifyMPVChecksum(ctx, client, src, gotSum); err != nil {
		return err
	}

	zr, err := zip.OpenReader(tmpZipPath)
	if err != nil {
		return fmt.Errorf("installer: open libmpv archive: %w", err)
	}
	defer zr.Close()

	if err := extractMPVArchive(zr.File, destDir); err != nil {
		return err
	}
	return nil
}

func verifyMPVChecksum(ctx context.Context, client *http.Client, src MPVSource, gotSum string) error {
	expected := strings.TrimSpace(src.ExpectedSHA256)
	if expected == "" {
		if strings.TrimSpace(src.ChecksumURL) == "" {
			return errors.New("installer: missing libmpv checksum")
		}
		var err error
		expected, err = fetchMPVChecksum(ctx, client, src.ChecksumURL, src.ArchiveURL)
		if err != nil {
			return err
		}
	}
	if !strings.EqualFold(expected, gotSum) {
		return fmt.Errorf("installer: libmpv archive checksum mismatch: %w", ErrChecksumMismatch)
	}
	return nil
}

func fetchMPVChecksum(ctx context.Context, client *http.Client, checksumURL, archiveURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, checksumURL, nil)
	if err != nil {
		return "", fmt.Errorf("installer: fetch libmpv checksum: %w", err)
	}
	req.Header.Set("User-Agent", "PiliFlow/installer")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("installer: download libmpv checksum: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("installer: download libmpv checksum: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, mpvChecksumLimit))
	if err != nil {
		return "", fmt.Errorf("installer: read libmpv checksum: %w", err)
	}
	archiveName := "libmpv-slim-lgpl-windows-amd64.zip"
	if u, err := url.Parse(archiveURL); err == nil {
		if base := path.Base(u.Path); base != "" && base != "/" && base != "." {
			archiveName = base
		}
	}
	return parseMPVChecksum(data, archiveName)
}

func parseMPVChecksum(data []byte, archiveName string) (string, error) {
	target := strings.ToLower(strings.TrimSpace(archiveName))
	var fallback string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		sum := strings.TrimSpace(fields[0])
		name := strings.TrimPrefix(strings.TrimSpace(fields[1]), "*")
		base := path.Base(strings.ReplaceAll(name, "\\", "/"))
		if strings.EqualFold(name, archiveName) || (target != "" && strings.EqualFold(base, target)) {
			return sum, nil
		}
		if fallback == "" && len(fields) == 2 && isHexSHA256(sum) {
			fallback = sum
		}
	}
	if fallback != "" {
		return fallback, nil
	}
	return "", fmt.Errorf("installer: checksum file does not list %s", archiveName)
}

func isHexSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func extractMPVArchive(files []*zip.File, destDir string) error {
	var dllEntry *zip.File
	licenses := map[string]*zip.File{}
	for _, f := range files {
		if f.FileInfo().IsDir() {
			continue
		}
		name := strings.ReplaceAll(f.Name, "\\", "/")
		lowerName := strings.ToLower(name)
		if strings.HasPrefix(lowerName, "__macosx/") {
			continue
		}
		base := strings.ToLower(path.Base(name))
		switch base {
		case mpvDLLName:
			if dllEntry == nil || strings.Count(name, "/") < strings.Count(strings.ReplaceAll(dllEntry.Name, "\\", "/"), "/") {
				dllEntry = f
			}
		case "libmpv.license", "license.lgpl":
			if _, exists := licenses[base]; !exists {
				licenses[base] = f
			}
		}
	}
	if dllEntry == nil {
		return fmt.Errorf("installer: libmpv archive does not contain %s", mpvDLLName)
	}
	// Extract optional license files first so a failed DLL extraction never
	// leaves a half-installed component behind.
	for base, f := range licenses {
		if err := extractZipEntryAtomic(f, filepath.Join(destDir, base), 0o644); err != nil {
			return fmt.Errorf("installer: extract %s: %w", base, err)
		}
	}
	if err := extractZipEntryAtomic(dllEntry, filepath.Join(destDir, mpvDLLName), 0o755); err != nil {
		return fmt.Errorf("installer: extract %s: %w", mpvDLLName, err)
	}
	return nil
}

func extractZipEntryAtomic(f *zip.File, dest string, mode os.FileMode) error {
	// archive/zip rejects output longer than the declared uncompressed size.
	limit := uint64(256 << 20)
	if mode == 0644 {
		limit = 4 << 20
	}
	if f.UncompressedSize64 > limit {
		return errors.New("installer: oversized ZIP entry")
	}
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	return writeFileAtomic(dest, rc, mode)
}

func writeFileAtomic(dest string, src io.Reader, mode os.FileMode) error {
	dir := filepath.Dir(dest)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(dest)+".*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()
	n, copyErr := io.Copy(tmp, src)
	if copyErr == nil && n == 0 {
		copyErr = errors.New("source file is empty")
	}
	if copyErr == nil {
		if err := tmp.Sync(); err != nil {
			copyErr = err
		}
	}
	closeErr := tmp.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if err := os.Chmod(tmpPath, mode); err != nil {
		// Chmod is best-effort on Windows (mode is synthesized from attributes).
		_ = err
	}
	if err := os.Rename(tmpPath, dest); err != nil {
		return err
	}
	cleanup = false
	return nil
}
