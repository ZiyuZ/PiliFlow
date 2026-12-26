package ui

import (
	"bytes"
	"context"
	"errors"
	"image"
	"math"

	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

// Only compressed originals are prefetched. The viewer decodes one image at a
// time and drops the previous bitmap when the user changes pictures.
type imageRequest struct {
	cancel context.CancelFunc
	done   chan struct{}
	data   []byte
	err    error
}

type viewerCache struct {
	ctx      context.Context
	load     func(context.Context, string) ([]byte, error)
	requests map[string]*imageRequest
	decoder  chan struct{}
}

func (c *viewerCache) request(raw string) *imageRequest {
	if r := c.requests[raw]; r != nil {
		return r
	}
	ctx, cancel := context.WithCancel(c.ctx)
	r := &imageRequest{done: make(chan struct{}), cancel: cancel}
	c.requests[raw] = r
	go func() {
		defer close(r.done)
		if raw == "" {
			r.err = errors.New("图片地址无效")
			return
		}
		r.data, r.err = c.load(ctx, raw)
	}()
	return r
}

func (c *viewerCache) keep(current, prev, next string) {
	for key, r := range c.requests {
		if key != current && key != prev && key != next {
			r.cancel()
			delete(c.requests, key)
		}
	}
}

type viewerImage struct {
	bitmap        *ui.Bitmap
	width, height float32
}

func (c *viewerCache) decode(ctx context.Context, r *imageRequest) (*viewerImage, error) {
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
