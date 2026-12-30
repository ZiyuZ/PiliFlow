// Package mediacache stores compressed DASH bytes independently of decoders.
// A session has one memory budget. Each video owns its tracks; each open
// reader owns its cursor and connection, never the cached bytes.
package mediacache

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

const blockSize = 64 << 10

type Cache struct {
	client *http.Client
	mu     sync.Mutex
	lru    list.List
	limit  int
}

func New(client *http.Client, mb int) *Cache {
	c := &Cache{client: client}
	c.Resize(mb)
	return c
}

func (c *Cache) Resize(mb int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.limit = max(0, mb) * ((1 << 20) / blockSize)
	c.trim(c.limit)
}

// Each resident block owns one full allocation, including the final short block.
func (c *Cache) Bytes() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return int64(c.lru.Len()) * blockSize
}

// Active readers keep their cursor, connection and current block.
func (c *Cache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.trim(0)
}

type Video struct {
	cache  *Cache
	tracks map[string]*track
}

func (c *Cache) Video() *Video {
	return &Video{cache: c, tracks: make(map[string]*track)}
}

type track struct {
	url     string
	size    int64
	blocks  map[int64]*list.Element
	pending map[int64]chan struct{}
}

type block struct {
	track  *track
	offset int64
	data   []byte
}

func (c *Cache) trim(limit int) {
	for c.lru.Len() > limit {
		b := c.lru.Remove(c.lru.Back()).(block)
		delete(b.track.blocks, b.offset)
	}
}

func (v *Video) Release() {
	c := v.cache
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, t := range v.tracks {
		for _, e := range t.blocks {
			c.lru.Remove(e)
		}
		clear(t.blocks)
	}
	v.tracks = nil
}

// Open is local only. libmpv can interrupt even the first HTTP request.
func (v *Video) Open(ctx context.Context, url string, headers map[string]string) *Reader {
	c := v.cache
	c.mu.Lock()
	defer c.mu.Unlock()
	t := v.tracks[url]
	if t == nil {
		t = &track{url: url, blocks: make(map[int64]*list.Element), pending: make(map[int64]chan struct{})}
		if v.tracks != nil {
			v.tracks[url] = t
		}
	}
	ctx, cancel := context.WithCancelCause(ctx)
	return &Reader{video: v, track: t, ctx: ctx, cancel: cancel, headers: headers}
}

// Reader has one consumer. Only Cancel may run concurrently with reads.
type Reader struct {
	video     *Video
	track     *track
	ctx       context.Context
	cancel    context.CancelCauseFunc
	headers   map[string]string
	pos       int64
	body      io.ReadCloser
	next, end int64
	limit     int64
	current   []byte
	base      int64
}

func (r *Reader) Cancel() { r.cancel(context.Canceled) }

func (r *Reader) Close() {
	r.Cancel()
	r.disconnect()
}

func (r *Reader) disconnect() {
	if r.body != nil {
		r.body.Close()
		r.body = nil
	}
}

func (r *Reader) SetPosition(pos int64) { r.pos = pos }

func (r *Reader) Size() int64 {
	c := r.video.cache
	c.mu.Lock()
	defer c.mu.Unlock()
	return r.track.size
}

func (r *Reader) Read(dst []byte) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}
	offset := r.pos / blockSize * blockSize
	if r.current == nil || r.base != offset {
		data, err := r.get(offset)
		if err != nil {
			return 0, err
		}
		r.base, r.current = offset, data
	}
	if r.pos-offset >= int64(len(r.current)) {
		return 0, io.EOF
	}
	n := copy(dst, r.current[r.pos-offset:])
	r.pos += int64(n)
	return n, nil
}

// Never hold the cache lock across I/O. A tab activated during prefetch
// joins the current block and can continue as soon as the worker stops.
func (r *Reader) get(off int64) ([]byte, error) {
	c, t := r.video.cache, r.track
	for {
		if err := context.Cause(r.ctx); err != nil {
			return nil, err
		}
		c.mu.Lock()
		if t.size > 0 && off >= t.size {
			c.mu.Unlock()
			return nil, io.EOF
		}
		if e := t.blocks[off]; e != nil {
			// Revisiting a prefetch plan is not a new playback.
			if r.limit == 0 {
				c.lru.MoveToFront(e)
			}
			data := e.Value.(block).data
			c.mu.Unlock()
			return data, nil
		}
		if ch := t.pending[off]; ch != nil {
			c.mu.Unlock()
			select {
			case <-ch:
				continue
			case <-r.ctx.Done():
				return nil, r.ctx.Err()
			}
		}
		done := make(chan struct{})
		t.pending[off] = done
		size := t.size
		// When a seek lands in a hole, request only the gap. Otherwise a
		// long response keeps downloading bytes already in the next run.
		end := r.limit
		if r.body == nil || r.next != off {
			for start := range t.blocks {
				if start > off && (end == 0 || start < end) {
					end = start
				}
			}
		}
		c.mu.Unlock()

		data, total, err := r.fetch(off, size, end)
		if cause := context.Cause(r.ctx); cause != nil && err != nil {
			err = cause
		}
		c.mu.Lock()
		delete(t.pending, off)
		if err == nil {
			t.size = total
			if c.limit > 0 && r.video.tracks != nil && r.ctx.Err() == nil {
				t.blocks[off] = c.lru.PushFront(block{t, off, data})
				c.trim(c.limit)
			}
		}
		close(done)
		c.mu.Unlock()
		return data, err
	}
}

var errRange = errors.New("unexpected media range")

// A sequential read reuses one response. Seeking to an uncached position
// opens a new byte range. A paused player may have a stale CDN connection.
func (r *Reader) fetch(off, size, end int64) ([]byte, int64, error) {
	// Distinguish an idle CDN connection from cancellation by the player.
	timer := time.AfterFunc(15*time.Second, func() { r.cancel(context.DeadlineExceeded) })
	defer timer.Stop()
	if r.next != off {
		r.disconnect()
	}
	data := make([]byte, blockSize)
	for attempt := 0; attempt < 2; attempt++ {
		if r.body == nil {
			total, err := r.connect(off, size, end)
			if err != nil {
				return nil, 0, err
			}
			size = total
		}
		n, err := io.ReadFull(r.body, data[:min(blockSize, size-off)])
		r.next += int64(n)
		if err != nil || r.next == r.end {
			r.disconnect()
		}
		if err == nil {
			return data[:n], size, nil
		}
		if attempt == 1 || r.ctx.Err() != nil {
			return nil, 0, io.ErrUnexpectedEOF
		}
	}
	return nil, 0, errRange
}

func (r *Reader) connect(off, size, end int64) (int64, error) {
	req, err := http.NewRequestWithContext(r.ctx, http.MethodGet, r.track.url, nil)
	if err != nil {
		return 0, err
	}
	for k, v := range r.headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("Accept-Encoding", "identity")
	span := fmt.Sprintf("bytes=%d-", off)
	if end > off {
		span += fmt.Sprint(end - 1)
	}
	req.Header.Set("Range", span)
	resp, err := r.video.cache.client.Do(req)
	if err != nil {
		return 0, err
	}
	var start, last, total int64
	switch resp.StatusCode {
	case http.StatusPartialContent:
		if _, err := fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes %d-%d/%d", &start, &last, &total); err != nil {
			total = 0
		}
	case http.StatusOK:
		total = resp.ContentLength
		last = total - 1
	}
	if start != off || total <= 0 || last < start || last >= total || size != 0 && size != total || (last+1 != total && (last+1)%blockSize != 0) {
		resp.Body.Close()
		return 0, errRange
	}
	r.body, r.next, r.end = resp.Body, off, last+1
	return total, nil
}

// Prime keeps initialization data and spends the remaining budget near the
// playback target. Audio and video each carry their own time-to-byte index.
func (v *Video) Prime(ctx context.Context, url string, headers map[string]string, start time.Duration, limit int64) error {
	r := v.Open(ctx, url, headers)
	defer r.Close()
	r.limit = limit
	var off int64
	if start > 0 && limit > blockSize {
		r.limit = blockSize
		head, err := r.get(0)
		if err != nil {
			return err
		}
		offset := segmentOffset(head, start, r.Size())
		off = max(blockSize, offset/blockSize*blockSize)
		r.limit = off + limit - blockSize
	}
	for ; off < r.limit; off += blockSize {
		if _, err := r.get(off); err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
	return nil
}
