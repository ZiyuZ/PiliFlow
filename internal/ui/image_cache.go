package ui

import (
	"bytes"
	"context"
	"errors"
	"image"
	"math"
	"slices"

	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

// ImageViewerCache belongs to one window. Only completed requests move
// between it and the open gallery, always on the UI thread.
type ImageViewerCache struct {
	recent []*imageRequest
}

func (c *ImageViewerCache) Clear() { c.recent = nil }

func (c *ImageViewerCache) take(raw string) *imageRequest {
	for i, r := range c.recent {
		if r.url == raw {
			c.recent = slices.Delete(c.recent, i, i+1)
			return r
		}
	}
	return nil
}

func (c *ImageViewerCache) retain(r *imageRequest) {
	r.cancel()
	if !r.ready() {
		return
	}
	c.recent = append(c.recent, r)
	// Keep the last picture even if it alone exceeds the normal budget.
	const budget = 64 << 20
	total := 0
	for i := len(c.recent) - 1; i >= 0; i-- {
		item := c.recent[i]
		total += cap(item.data)
		if item.preview != nil {
			w, h := item.preview.bitmap.Size()
			total += 4 * w * h
		}
		if (total > budget && i < len(c.recent)-1) || len(c.recent)-i > 16 {
			c.recent = slices.Delete(c.recent, 0, i+1)
			break
		}
	}
}

// Neighbors only fetch the original. Decode on demand and reuse the result.
type imageRequest struct {
	url     string
	cancel  context.CancelFunc
	done    chan struct{}
	data    []byte
	err     error
	preview *viewerImage
}

func (r *imageRequest) ready() bool {
	select {
	case <-r.done:
		return r.err == nil && len(r.data) > 0
	default:
		return false
	}
}

type viewerSession struct {
	cache    *ImageViewerCache
	ctx      context.Context
	load     func(context.Context, string) ([]byte, error)
	requests map[string]*imageRequest
	decoder  chan struct{}
}

func (c *viewerSession) request(raw string) *imageRequest {
	if r := c.requests[raw]; r != nil {
		return r
	}
	if r := c.cache.take(raw); r != nil {
		c.requests[raw] = r
		return r
	}
	ctx, cancel := context.WithCancel(c.ctx)
	r := &imageRequest{url: raw, done: make(chan struct{}), cancel: cancel}
	c.requests[raw] = r
	load := c.load
	go func() {
		defer close(r.done)
		if raw == "" {
			r.err = errors.New("图片地址无效")
			return
		}
		r.data, r.err = load(ctx, raw)
	}()
	return r
}

func (c *viewerSession) keep(urls ...string) {
	for key, r := range c.requests {
		if !slices.Contains(urls, key) {
			c.cache.retain(r)
			delete(c.requests, key)
		}
	}
}

func (c *viewerSession) originals(urls []string) map[string][]byte {
	data := make(map[string][]byte)
	for _, r := range c.cache.recent {
		if slices.Contains(urls, r.url) {
			data[r.url] = r.data
		}
	}
	for url, r := range c.requests {
		if r.ready() {
			data[url] = r.data
		}
	}
	return data
}

type viewerImage struct {
	bitmap        *ui.Bitmap
	width, height float32
}

func (c *viewerSession) decode(ctx context.Context, r *imageRequest) (*viewerImage, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-r.done:
	}
	if r.err != nil {
		return nil, r.err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case c.decoder <- struct{}{}:
	}
	defer func() { <-c.decoder }()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	info, _, err := image.DecodeConfig(bytes.NewReader(r.data))
	if err != nil || info.Width <= 0 || info.Height <= 0 || info.Width > (64<<20)/info.Height {
		return nil, errors.New("图片格式不支持或尺寸过大")
	}
	// Bound preview pixels, while retaining the original dimensions for 1:1 zoom.
	side := max(info.Width, info.Height)
	if pixels := info.Width * info.Height; pixels > 16<<20 {
		side = int(float64(side) * math.Sqrt(float64(16<<20)/float64(pixels)))
	}
	b, err := ui.DecodeBitmapScaled(r.data, min(side, 8192))
	if err != nil {
		return nil, errors.New("图片解码失败")
	}
	w, h := b.Size()
	if (w > h) != (info.Width > info.Height) && w != h {
		info.Width, info.Height = info.Height, info.Width
	}
	return &viewerImage{bitmap: b, width: float32(info.Width), height: float32(info.Height)}, nil
}
