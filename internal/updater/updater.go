// Package updater checks GitHub releases and installs portable Windows
// updates with a rename-swap. It depends only on the Go standard library and
// the project's internal version package.
package updater

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/installer"
	"github.com/ZiyuZ/PiliFlow/internal/version"
)

const (
	defaultAPIBase = "https://api.github.com"

	// progressInterval throttles progress callbacks during downloads.
	progressInterval = 100 * time.Millisecond
)

// ErrNotWritable means the directory holding the current executable is read-only.
var ErrNotWritable = errors.New("当前安装目录不可写，请使用安装包或以管理员权限更新")

// ReleaseInfo is a GitHub release with the selected Windows portable asset.
type ReleaseInfo struct {
	Tag         string
	Version     string
	Name        string
	Body        string
	HTMLURL     string
	PublishedAt time.Time
	Prerelease  bool

	AssetName string
	AssetID   int64
	AssetSize int64
}

// Progress is a download progress snapshot.
type Progress struct {
	Downloaded int64
	Total      int64
}

// Client talks to the GitHub releases API.
type Client struct {
	APIBase string
	Owner   string
	Repo    string
	HTTP    *http.Client
	GOOS    string
	GOARCH  string
}

// NewClient returns a Client configured for the PiliFlow repository and the
// running platform. The HTTP client has no overall timeout so large downloads
// are not cut short; callers cancel with the context passed to each method.
func NewClient() *Client {
	return &Client{
		APIBase: defaultAPIBase,
		Owner:   version.RepoOwner,
		Repo:    version.RepoName,
		HTTP:    newHTTPClient(),
		GOOS:    runtime.GOOS,
		GOARCH:  runtime.GOARCH,
	}
}

func newHTTPClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = installer.ProxyFunc
	transport.DialContext = (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	transport.TLSHandshakeTimeout = 15 * time.Second
	transport.ResponseHeaderTimeout = 30 * time.Second
	transport.ExpectContinueTimeout = time.Second
	return &http.Client{Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) >= 10 {
			return http.ErrUseLastResponse
		}
		return nil
	}}
}

func (c *Client) apiBase() string {
	if c != nil && strings.TrimSpace(c.APIBase) != "" {
		return strings.TrimRight(strings.TrimSpace(c.APIBase), "/")
	}
	return defaultAPIBase
}

func (c *Client) owner() string {
	if c != nil && strings.TrimSpace(c.Owner) != "" {
		return strings.TrimSpace(c.Owner)
	}
	return version.RepoOwner
}

func (c *Client) repo() string {
	if c != nil && strings.TrimSpace(c.Repo) != "" {
		return strings.TrimSpace(c.Repo)
	}
	return version.RepoName
}

func (c *Client) httpClient() *http.Client {
	if c != nil && c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func (c *Client) goarch() string {
	if c != nil && strings.TrimSpace(c.GOARCH) != "" {
		return strings.TrimSpace(c.GOARCH)
	}
	return runtime.GOARCH
}

type apiAsset struct {
	Name string `json:"name"`
	ID   int64  `json:"id"`
	Size int64  `json:"size"`
}

type apiRelease struct {
	TagName     string     `json:"tag_name"`
	Name        string     `json:"name"`
	Body        string     `json:"body"`
	HTMLURL     string     `json:"html_url"`
	PublishedAt time.Time  `json:"published_at"`
	Prerelease  bool       `json:"prerelease"`
	Draft       bool       `json:"draft"`
	Assets      []apiAsset `json:"assets"`
}

// Check looks up the newest suitable release for currentVersion. When
// includePrerelease is false and currentVersion is stable, only the latest
// stable release is considered; otherwise the recent release list is
// filtered and the highest SemVer release is picked. A missing release is
// reported as (nil, false, nil).
func (c *Client) Check(ctx context.Context, currentVersion string, includePrerelease bool) (*ReleaseInfo, bool, error) {
	prereleaseChannel := includePrerelease || version.IsPrerelease(currentVersion)
	var release apiRelease

	if !prereleaseChannel {
		endpoint := fmt.Sprintf("%s/repos/%s/%s/releases/latest",
			c.apiBase(), url.PathEscape(c.owner()), url.PathEscape(c.repo()))
		resp, status, err := c.get(ctx, endpoint, currentVersion)
		if err != nil {
			return nil, false, fmt.Errorf("检查更新失败: %w", err)
		}
		if status == http.StatusNotFound {
			resp.Body.Close()
			return nil, false, nil
		}
		if status != http.StatusOK {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			resp.Body.Close()
			return nil, false, fmt.Errorf("检查更新失败: HTTP %d: %s", status, strings.TrimSpace(string(body)))
		}
		decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&release)
		resp.Body.Close()
		if decodeErr != nil {
			return nil, false, fmt.Errorf("解析版本信息失败: %w", decodeErr)
		}
		if release.Draft || (release.Prerelease && !includePrerelease) {
			return nil, false, nil
		}
	} else {
		endpoint := fmt.Sprintf("%s/repos/%s/%s/releases?per_page=10",
			c.apiBase(), url.PathEscape(c.owner()), url.PathEscape(c.repo()))
		resp, status, err := c.get(ctx, endpoint, currentVersion)
		if err != nil {
			return nil, false, fmt.Errorf("检查更新失败: %w", err)
		}
		if status == http.StatusNotFound {
			resp.Body.Close()
			return nil, false, nil
		}
		if status != http.StatusOK {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			resp.Body.Close()
			return nil, false, fmt.Errorf("检查更新失败: HTTP %d: %s", status, strings.TrimSpace(string(body)))
		}
		var releases []apiRelease
		decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&releases)
		resp.Body.Close()
		if decodeErr != nil {
			return nil, false, fmt.Errorf("解析版本信息失败: %w", decodeErr)
		}
		found := false
		for _, r := range releases {
			if r.Draft || r.Prerelease && !includePrerelease {
				continue
			}
			if version.Normalize(r.TagName) == "" {
				continue
			}
			if !found || version.Compare(r.TagName, release.TagName) > 0 {
				release = r
				found = true
			}
		}
		if !found {
			return nil, false, nil
		}
	}

	info := c.toReleaseInfo(release)
	return &info, version.IsNewer(info.Version, currentVersion), nil
}

// get performs a GitHub API GET request with the required headers. The
// caller owns the response body on a nil error.
func (c *Client) get(ctx context.Context, endpoint, currentVersion string) (*http.Response, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "PiliFlow/"+currentVersion)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		if resp != nil && resp.Body != nil {
			resp.Body.Close()
		}
		return nil, 0, err
	}
	return resp, resp.StatusCode, nil
}

func (c *Client) toReleaseInfo(r apiRelease) ReleaseInfo {
	info := ReleaseInfo{
		Tag:         r.TagName,
		Version:     version.Normalize(r.TagName),
		Name:        r.Name,
		Body:        r.Body,
		HTMLURL:     r.HTMLURL,
		PublishedAt: r.PublishedAt,
		Prerelease:  r.Prerelease,
	}
	archToken := "windows-" + strings.ToLower(c.goarch())
	// Prefer the lightweight exe-only update archive when published; fall back
	// to the full portable zip for releases without a dedicated update asset.
	for _, suffix := range []string{"-update.zip", "-portable.zip"} {
		for _, a := range r.Assets {
			lower := strings.ToLower(a.Name)
			if a.ID > 0 && strings.HasSuffix(lower, "-"+archToken+suffix) {
				info.AssetName = a.Name
				info.AssetID = a.ID
				info.AssetSize = a.Size
				return info
			}
		}
	}
	return info
}

// DownloadAndStage retrieves the selected asset by repository and immutable
// asset ID, then stages the executable alongside the running application.
func (c *Client) DownloadAndStage(ctx context.Context, info ReleaseInfo, targetExePath string, onProgress func(Progress)) (stagedExePath string, err error) {
	if strings.TrimSpace(targetExePath) == "" {
		return "", errors.New("目标程序路径为空")
	}
	if info.AssetID <= 0 {
		return "", errors.New("缺少适用的更新包")
	}

	if err := probeWritableDir(filepath.Dir(targetExePath)); err != nil {
		return "", ErrNotWritable
	}

	const maxArchive = 512 << 20
	if info.AssetSize > maxArchive {
		return "", errors.New("更新包超过 512 MiB")
	}

	endpoint := fmt.Sprintf("%s/repos/%s/%s/releases/assets/%d", c.apiBase(),
		url.PathEscape(c.owner()), url.PathEscape(c.repo()), info.AssetID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", fmt.Errorf("下载更新失败: %w", err)
	}
	req.Header.Set("Accept", "application/octet-stream")
	req.Header.Set("User-Agent", downloadUserAgent(info))
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("下载更新失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载更新失败: HTTP %d", resp.StatusCode)
	}

	tmp, err := os.CreateTemp("", "piliflow-update-*.zip")
	if err != nil {
		return "", fmt.Errorf("创建临时文件失败: %w", err)
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()

	total := resp.ContentLength
	if total > maxArchive {
		return "", errors.New("更新包超过 512 MiB")
	}
	if total <= 0 {
		total = info.AssetSize
	}
	buf := make([]byte, 32*1024)
	var downloaded int64
	var lastReport time.Time
	report := func(force bool) {
		if onProgress == nil {
			return
		}
		now := time.Now()
		if force || lastReport.IsZero() || now.Sub(lastReport) >= progressInterval || (total > 0 && downloaded >= total) {
			lastReport = now
			onProgress(Progress{Downloaded: downloaded, Total: total})
		}
	}

	for {
		n, readErr := resp.Body.Read(buf)
		if downloaded+int64(n) > maxArchive {
			return "", errors.New("更新包超过 512 MiB")
		}
		if n > 0 {
			chunk := buf[:n]
			if _, writeErr := tmp.Write(chunk); writeErr != nil {
				return "", fmt.Errorf("写入临时文件失败: %w", writeErr)
			}
			downloaded += int64(n)
			report(false)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", fmt.Errorf("下载更新失败: %w", readErr)
		}
	}
	report(true)

	if info.AssetSize > 0 && downloaded != info.AssetSize {
		return "", fmt.Errorf("更新包长度不符: %w", io.ErrUnexpectedEOF)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	zr, err := zip.NewReader(tmp, downloaded)
	if err != nil {
		return "", fmt.Errorf("打开更新包失败: %w", err)
	}

	entry, err := findMainExe(zr.File, filepath.Base(targetExePath))
	if err != nil {
		return "", err
	}

	staged := targetExePath + ".new"
	if err := extractEntry(entry, staged); err != nil {
		return "", err
	}
	return staged, nil
}

func downloadUserAgent(info ReleaseInfo) string {
	if v := strings.TrimSpace(info.Version); v != "" {
		return "PiliFlow/" + version.Normalize(v)
	}
	return "PiliFlow/updater"
}

func probeWritableDir(dir string) error {
	if dir == "" {
		dir = "."
	}
	f, err := os.CreateTemp(dir, ".piliflow-update-probe-*")
	if err != nil {
		return err
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return nil
}

// Never substitute an unrelated helper or installer for the application.
func findMainExe(files []*zip.File, targetBase string) (*zip.File, error) {
	for _, f := range files {
		name := strings.ReplaceAll(f.Name, "\\", "/")
		if f.FileInfo().Mode().IsRegular() && !strings.HasPrefix(strings.ToLower(name), "__macosx/") &&
			(strings.EqualFold(path.Base(name), "PiliFlow.exe") || strings.EqualFold(path.Base(name), targetBase)) {
			return f, nil
		}
	}
	return nil, errors.New("更新包中未找到主程序")
}

// extractEntry writes a zip entry to dest, syncs it, and sets 0755 mode.
func extractEntry(f *zip.File, dest string) error {
	const limit = 256 << 20
	if f.UncompressedSize64 > limit {
		return errors.New("更新程序超过 256 MiB")
	}
	rc, err := f.Open()
	if err != nil {
		return fmt.Errorf("读取更新包中的程序失败: %w", err)
	}
	defer rc.Close()

	out, err := os.CreateTemp(filepath.Dir(dest), ".piliflow-update-*")
	if err != nil {
		return fmt.Errorf("写入新版本程序失败: %w", err)
	}
	defer os.Remove(out.Name())
	n, copyErr := io.Copy(out, io.LimitReader(rc, limit+1))
	if n > limit {
		copyErr = errors.New("更新程序超过 256 MiB")
	}
	if copyErr == nil && n == 0 {
		copyErr = errors.New("更新包中的程序为空")
	}
	if copyErr == nil {
		if err := out.Sync(); err != nil {
			copyErr = fmt.Errorf("刷新新版本程序失败: %w", err)
		}
	}
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return fmt.Errorf("关闭新版本程序失败: %w", closeErr)
	}
	if err := os.Chmod(out.Name(), 0755); err != nil {
		return err
	}
	return os.Rename(out.Name(), dest)
}
