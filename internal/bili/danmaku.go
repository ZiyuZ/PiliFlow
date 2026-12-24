package bili

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"unicode/utf8"
)

func (c *Client) FetchDanmaku(ctx context.Context, cid int64, segIndex int) ([]DanmakuItem, error) {
	q := url.Values{"type": {"1"}, "oid": {num(cid)}, "segment_index": {strconv.Itoa(segIndex)}}
	b, _, err := c.request(ctx, api+"/x/v2/dm/web/seg.so", q, nil)
	if err != nil {
		return nil, err
	}
	return DecodeDanmaku(b)
}

type wire []byte

func (w *wire) varint() (uint64, error) {
	v, n := binary.Uvarint(*w)
	if n == 0 {
		return 0, io.ErrUnexpectedEOF
	}
	if n < 0 {
		return 0, errors.New("bili: protobuf varint overflow")
	}
	*w = (*w)[n:]
	return v, nil
}

func (w *wire) field() (int, int, uint64, []byte, error) {
	key, err := w.varint()
	if err != nil {
		return 0, 0, 0, nil, err
	}
	if key>>3 == 0 || key>>3 > 1<<29-1 {
		return 0, 0, 0, nil, errors.New("bili: invalid protobuf field number")
	}
	field, kind := int(key>>3), int(key&7)
	var size uint64
	switch kind {
	case 0:
		v, err := w.varint()
		return field, kind, v, nil, err
	case 1:
		size = 8
	case 2:
		size, err = w.varint()
		if err != nil {
			return 0, 0, 0, nil, err
		}
	case 5:
		size = 4
	default:
		return 0, 0, 0, nil, fmt.Errorf("bili: unsupported wire type %d", kind)
	}
	if size > uint64(len(*w)) {
		return 0, 0, 0, nil, io.ErrUnexpectedEOF
	}
	data := (*w)[:size]
	*w = (*w)[size:]
	return field, kind, 0, data, nil
}

const (
	maxDanmakuItems     = 50000
	maxDanmakuTextBytes = 512
)

func DecodeDanmaku(data []byte) ([]DanmakuItem, error) {
	w := wire(data)
	var items []DanmakuItem
	for len(w) > 0 && len(items) < maxDanmakuItems {
		field, kind, _, b, err := w.field()
		if err != nil {
			return nil, err
		}
		if field != 1 {
			continue
		}
		if kind != 2 {
			return nil, errors.New("bili: invalid danmaku element")
		}
		item, err := decodeElem(b)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func decodeElem(w wire) (DanmakuItem, error) {
	var d DanmakuItem
	for len(w) > 0 {
		f, k, v, b, err := w.field()
		if err != nil {
			return d, err
		}
		if (f >= 1 && f <= 5 && k != 0) || ((f == 6 || f == 7) && k != 2) {
			return d, fmt.Errorf("bili: invalid wire type for field %d", f)
		}
		switch f {
		case 1:
			d.ID = int64(v)
		case 2:
			d.TimeSec = float64(v) / 1000
		case 3:
			d.Mode = int(v)
		case 4:
			d.FontSize = int(v)
		case 5:
			d.Color = uint32(v)
		case 6:
			if !utf8.Valid(b) {
				return d, errors.New("bili: invalid danmaku mid hash")
			}
			d.MidHash = string(b)
		case 7:
			if !utf8.Valid(b) {
				return d, errors.New("bili: invalid danmaku text")
			}
			if len(b) > maxDanmakuTextBytes {
				cut := maxDanmakuTextBytes
				for cut > 0 && !utf8.RuneStart(b[cut]) {
					cut--
				}
				b = b[:cut]
			}
			d.Text = string(b)
		}
	}
	return d, nil
}
