// Package updater discovers releases and stages application updates.
package updater

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bundle"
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

// ReleaseInfo is a GitHub release with the selected Windows executable.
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
		list, err := c.listReleases(ctx, currentVersion, 10)
		if err != nil {
			return nil, false, err
		}
		info, newer := c.appRelease(list, currentVersion, includePrerelease)
		return info, newer, nil
	}
	info := c.toReleaseInfo(release)
	return &info, version.IsNewer(info.Version, currentVersion), nil
}

func (c *Client) listReleases(ctx context.Context, current string, limit int) ([]apiRelease, error) {
	endpoint := fmt.Sprintf("%s/repos/%s/%s/releases?per_page=%d", c.apiBase(), url.PathEscape(c.owner()), url.PathEscape(c.repo()), limit)
	resp, status, err := c.get(ctx, endpoint, current)
	if err != nil {
		return nil, fmt.Errorf("检查更新失败: %w", err)
	}
	defer resp.Body.Close()
	if status == http.StatusNotFound {
		return nil, nil
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("检查更新失败: HTTP %d", status)
	}
	var list []apiRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&list); err != nil {
		return nil, fmt.Errorf("解析版本信息失败: %w", err)
	}
	return list, nil
}

func (c *Client) appRelease(list []apiRelease, current string, includePrerelease bool) (*ReleaseInfo, bool) {
	var best apiRelease
	for _, r := range list {
		if r.Draft || r.Prerelease && !includePrerelease || !strings.HasPrefix(r.TagName, "v") {
			continue
		}
		if best.TagName == "" || version.IsNewer(r.TagName, best.TagName) {
			best = r
		}
	}
	if best.TagName == "" {
		return nil, false
	}
	info := c.toReleaseInfo(best)
	return &info, version.IsNewer(info.Version, current)
}

// CheckBoth shares one request across the app and the independently tagged
// engine. Engine packages are published as prereleases even for stable mpv.
func (c *Client) CheckBoth(ctx context.Context, current string, pre bool) (*ReleaseInfo, bool, MPVBuild, error) {
	list, err := c.listReleases(ctx, current, 100)
	if err != nil {
		return nil, false, MPVBuild{}, err
	}
	var engine MPVBuild
	for _, r := range list {
		if r.Draft || !strings.HasPrefix(r.TagName, "libmpv-slim-") {
			continue
		}
		build := ParseMPVTag(r.TagName)
		if build.Version == "" || !build.NewerThan(engine) {
			continue
		}
		for _, asset := range r.Assets {
			if asset.Name == installer.MPVArchiveName {
				engine = build
				break
			}
		}
	}
	info, newer := c.appRelease(list, current, pre)
	return info, newer, engine, nil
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
	if c.GOOS == "windows" && c.goarch() == "amd64" {
		for _, a := range r.Assets {
			if a.ID > 0 && strings.EqualFold(a.Name, "PiliFlow.exe") {
				info.AssetName, info.AssetID, info.AssetSize = a.Name, a.ID, a.Size
				break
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

	tmp, err := os.CreateTemp("", "piliflow-update-*.tmp")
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
	staged := targetExePath + ".new"
	if err := bundle.Extract(tmp, staged); err != nil {
		return "", fmt.Errorf("解压更新包失败: %w", err)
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
