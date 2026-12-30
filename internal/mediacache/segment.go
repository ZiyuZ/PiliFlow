package mediacache

import (
	"encoding/binary"
	"time"
)

// DASH's top-level sidx box lists fragment lengths in both bytes and ticks.
// Only consult the initialization block we already need. When a track has no
// usable index, keep reading from the front instead of guessing by bitrate.
func segmentOffset(head []byte, start time.Duration, size int64) int64 {
	be := binary.BigEndian
	for base := int64(0); int64(len(head))-base >= 8; {
		box := head[base:]
		n := int64(be.Uint32(box))
		if n < 8 || n > size-base {
			return 0
		}
		base += n
		if string(box[4:8]) != "sidx" {
			continue
		}
		box = box[:min(n, int64(len(box)))]
		if len(box) < 32 || box[8] > 1 {
			return 0
		}
		scale := be.Uint32(box[16:])
		if scale == 0 {
			return 0
		}
		first, skip := uint64(be.Uint32(box[20:])), uint64(be.Uint32(box[24:]))
		refs := box[28:]
		if box[8] == 1 {
			if len(box) < 40 {
				return 0
			}
			first, skip = be.Uint64(box[20:]), be.Uint64(box[28:])
			refs = box[36:]
		}
		if skip >= uint64(size-base) {
			return 0
		}
		offset := base + int64(skip)
		ticks := start.Seconds()*float64(scale) - float64(first)
		count := int(be.Uint16(refs[2:]))
		refs = refs[4:]
		for i := 0; i < count && len(refs) >= 12; i, refs = i+1, refs[12:] {
			length, duration := be.Uint32(refs), be.Uint32(refs[4:])
			// The high bit denotes a nested index, not a media fragment.
			if length == 0 || length>>31 != 0 || int64(length) > size-offset || duration == 0 {
				return 0
			}
			if ticks < float64(duration) {
				return offset
			}
			ticks -= float64(duration)
			offset += int64(length)
		}
		break
	}
	return 0
}
