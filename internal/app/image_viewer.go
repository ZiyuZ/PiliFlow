package app

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/installer"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var mediaClient = installer.NewHTTPClient()

type lightboxState struct {
	pics  []string
	index int
}

func fullImageURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	} else if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	u.Scheme = "https"
	u.Path, _, _ = strings.Cut(u.Path, "@")
	return bili.AllowedMediaURL(u.String())
}

func (a *App) openLightbox(pics []string, index int) {
	if index >= 0 && index < len(pics) {
		a.galleryID++
		a.imageLightbox.Set(lightboxState{slices.Clone(pics), index})
	}
}

func (a *App) watchImageCache() {
	ctx := ui.Current()
	ui.Watch(func() int { return a.cfg.Get().ImageCacheMB }, func(mb, _ int) {
		a.imageCache.SetLimitMB(mb)
	})
	// One idle timer for the whole viewer, cancelled on the next open.
	ui.Watch(func() bool { return len(a.imageLightbox.Get().pics) > 0 }, func(open, wasOpen bool) {
		if !open && wasOpen {
			ui.OnCleanup(ctx.After(30*time.Minute, a.imageCache.Clear))
		}
	})
}

func (a *App) lightboxDialog(_ theme.Palette) {
	open := ui.NewSignal(len(a.imageLightbox.Peek().pics) > 0)
	ui.Watch(func() bool { return len(a.imageLightbox.Get().pics) > 0 }, func(v, _ bool) { open.Set(v) })
	ui.Watch(open.Get, func(v, _ bool) {
		if !v {
			a.galleryID++
			a.imageLightbox.Set(lightboxState{})
		}
	})
	w.ImageViewer(open, &a.imageCache, func() w.ImageViewerOptions {
		state := a.imageLightbox.Peek()
		urls := make([]string, len(state.pics))
		for i, raw := range state.pics {
			urls[i] = fullImageURL(raw)
		}
		client := a.imageClient
		return w.ImageViewerOptions{
			Images: urls, Index: state.index, Origin: a.pointer,
			WindowButtons: func() { a.windowButtons(theme.OnDark) },
			Load:          func(ctx context.Context, raw string) ([]byte, error) { return fetchOriginal(ctx, client, raw) },
			OnIndex:       func(i int) { a.galleryID++; state.index = i; a.imageLightbox.Set(state) },
			Save:          a.saveOriginal, SaveAll: a.saveGallery, Copy: a.copyImage,
			External: func(raw string) {
				if raw != "" {
					if err := mygo.Shell.OpenExternal(raw); err != nil {
						a.toast("无法打开浏览器")
					}
				}
			},
		}
	})
}

func (a *App) copyImage(data []byte) {
	if a.copyingImage {
		return
	}
	a.copyingImage = true
	id := a.galleryID
	go func() {
		buf, err := clipboardPNG(data)
		if err == nil {
			err = mygo.Clipboard.WriteImage(buf)
		}
		a.post(func() {
			if a.lifetime.Err() != nil {
				return
			}
			a.copyingImage = false
			if a.galleryID != id {
				return
			}
			if err != nil {
				a.toast("无法复制图片")
				return
			}
			a.toast("已复制图片")
		})
	}()
}

func clipboardPNG(data []byte) ([]byte, error) {
	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if format == "png" {
		return data, nil
	}
	var buf bytes.Buffer
	err = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, img)
	return buf.Bytes(), err
}

func (a *App) saveGallery(urls []string, cached map[string][]byte) {
	if a.savingImage.Peek() {
		return
	}
	dirs, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Directory: true, Title: "选择原图保存位置"})
	if err != nil || len(dirs) == 0 {
		return
	}
	a.savingImage.Set(true)
	ctx, client := a.lifetime, a.imageClient
	a.toast("正在批量保存原图")
	go func() {
		dir, err := os.MkdirTemp(dirs[0], "PiliFlow-"+time.Now().Format("20060102-150405")+"-")
		saved := 0
		if err == nil {
			for i, raw := range urls {
				if ctx.Err() != nil {
					return
				}
				data := cached[raw]
				if len(data) == 0 {
					data, err = fetchOriginal(ctx, client, raw)
					if err != nil {
						continue
					}
				}
				_, ext := originalName(raw)
				if writeOriginal(data, filepath.Join(dir, fmt.Sprintf("%03d.%s", i+1, ext))) == nil {
					saved++
				}
			}
			if saved == 0 {
				_ = os.Remove(dir)
			}
		}
		a.post(func() {
			if ctx.Err() != nil {
				return
			}
			a.savingImage.Set(false)
			if saved == 0 {
				a.toast("批量保存失败")
				return
			}
			a.toast(fmt.Sprintf("已保存 %d/%d 张原图 · %s", saved, len(urls), filepath.Base(dir)))
		})
	}()
}

func originalName(raw string) (string, string) {
	u, err := url.Parse(raw)
	if err != nil {
		return "image.jpg", "jpg"
	}
	name := filepath.Base(u.Path)
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	switch ext {
	case "jpg", "jpeg", "png", "webp", "gif", "avif", "bmp":
		return name, ext
	}
	return "image.jpg", "jpg"
}

func (a *App) saveOriginal(raw string, data []byte) {
	if a.savingImage.Peek() || raw == "" {
		return
	}
	name, ext := originalName(raw)
	a.savingImage.Set(true)
	id := a.galleryID
	dest, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: "保存原图", DefaultPath: name, Filters: []mygo.FileFilter{{Name: "图片", Extensions: []string{ext}}}})
	if err != nil || dest == "" {
		a.savingImage.Set(false)
		if err != nil {
			a.toast("无法打开保存窗口")
		}
		return
	}
	go func() {
		err := writeOriginal(data, dest)
		a.post(func() {
			if a.lifetime.Err() != nil {
				return
			}
			a.savingImage.Set(false)
			if a.galleryID != id {
				return
			}
			if err != nil {
				a.toast("保存失败 · " + friendlyError(err))
				return
			}
			a.toast("已保存原图")
		})
	}()
}

func fetchOriginal(ctx context.Context, client *http.Client, raw string) ([]byte, error) {
	raw = bili.AllowedMediaURL(raw)
	if raw == "" {
		return nil, fmt.Errorf("暂不支持此图片地址")
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Referer", "https://www.bilibili.com/")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36")
	safe := *client
	safe.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := safe.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/") {
		return nil, fmt.Errorf("无法获取图片（%s）", resp.Status)
	}
	const limit = 50 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > limit {
		return nil, fmt.Errorf("图片为空或超过 50 MiB")
	}
	return data, nil
}

func writeOriginal(data []byte, dest string) error {
	f, err := os.CreateTemp(filepath.Dir(dest), ".piliflow-image-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), dest)
}
