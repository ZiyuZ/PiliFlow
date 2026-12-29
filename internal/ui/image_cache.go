package ui

import (
	"bytes"
	"container/list"
	"context"
	"errors"
	"image"
	"math"
	"slices"

	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

// ImageViewerCache is owned by the window's UI thread. Only actually
// displaying a picture promotes it to the most recently viewed end.
type ImageViewerCache struct {
	byURL       map[string]*list.Element
	recent      list.List
	limit, used int64
	usage       *ui.Signal[int64]
}

type cachedImage struct {
	request *imageRequest
	bytes   int64
}

func (c *ImageViewerCache) Bytes() int64 {
	if c.usage == nil {
		c.usage = ui.NewSignal(c.used)
	}
	return c.usage.Get()
}

func (c *ImageViewerCache) Clear() {
	c.byURL = nil
	c.recent.Init()
	c.used = 0
	c.trim()
}

// A zero limit allows unrestricted growth until the cache is cleared.
func (c *ImageViewerCache) SetLimitMB(mb int) {
	c.limit = int64(mb) << 20
	c.trim()
}

func (c *ImageViewerCache) remove(e *list.Element) {
	item := c.recent.Remove(e).(cachedImage)
	delete(c.byURL, item.request.url)
	c.used -= item.bytes
}

// A completed prefetch may still fail to decode. Retry from the source.
func (c *ImageViewerCache) discard(r *imageRequest) {
	if e := c.byURL[r.url]; e != nil && e.Value.(cachedImage).request == r {
		c.remove(e)
		c.trim()
	}
}

func (c *ImageViewerCache) trim() {
	for c.limit > 0 && c.used > c.limit {
		c.remove(c.recent.Front())
	}
	if c.usage != nil {
		c.usage.Set(c.used)
	}
}

func (c *ImageViewerCache) lookup(raw string) *imageRequest {
	if e := c.byURL[raw]; e != nil {
		return e.Value.(cachedImage).request
	}
	return nil
}

func (c *ImageViewerCache) retain(r *imageRequest) {
	size := int64(cap(r.data))
	if r.preview != nil {
		w, h := r.preview.bitmap.Size()
		size += 4 * int64(w) * int64(h)
	}
	if e := c.byURL[r.url]; e != nil {
		if r.preview == nil {
			return
		}
		if item := e.Value.(cachedImage); item.request == r && item.bytes == size {
			c.recent.MoveToBack(e)
			return
		}
		c.remove(e)
	}
	if c.byURL == nil {
		c.byURL = make(map[string]*list.Element)
	}
	item := cachedImage{r, size}
	if r.preview == nil {
		// Prefetch may use spare space, but never displace a viewed image.
		c.byURL[r.url] = c.recent.PushFront(item)
	} else {
		c.byURL[r.url] = c.recent.PushBack(item)
	}
	c.used += size
	c.trim()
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
	if r := c.cache.lookup(raw); r != nil {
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
			r.cancel()
			if r.preview == nil && r.ready() {
				c.cache.retain(r)
			}
			delete(c.requests, key)
		}
	}
}

func (c *viewerSession) originals(urls []string) map[string][]byte {
	data := make(map[string][]byte)
	for _, url := range urls {
		if r := c.cache.lookup(url); r != nil {
			data[url] = r.data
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
