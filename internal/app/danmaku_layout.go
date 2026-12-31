package app

import (
	"context"
	"sort"

	"github.com/ZiyuZ/PiliFlow/internal/danmaku"
	"github.com/egoist/mygo/ui"
)

type glyphKey struct {
	text string
	font ui.Font
}

func bulletKey(item danmaku.Bullet, face ui.Font, enlarge bool) glyphKey {
	if enlarge {
		face.Size *= item.Scale
	}
	return glyphKey{item.DisplayText, face}
}

// Only geometry is shared. Each occurrence has its own color, lane and timing.
// Limit both generations by glyph count, even for long live streams.
type bulletLayouts struct {
	recent, older map[glyphKey]bullet
	glyphs        int
}

func (l *bulletLayouts) put(k glyphKey, t bullet) {
	const budget = 16384
	if len(t.glyphs) == 0 || len(t.glyphs) > budget || l.recent[k].glyphs != nil {
		return
	}
	if l.recent == nil || l.glyphs+len(t.glyphs) > budget {
		l.older, l.recent = l.recent, make(map[glyphKey]bullet)
		l.glyphs = 0
	}
	l.recent[k] = t
	l.glyphs += len(t.glyphs)
}

func (l *bulletLayouts) layout(k glyphKey) bullet {
	if t, ok := l.recent[k]; ok {
		return t
	}
	t, ok := l.older[k]
	if !ok {
		t = shapeGeometry(k.text, k.font)
	}
	l.put(k, t)
	return t
}

type bulletWindow struct {
	data    *bulletCache
	font    ui.Font
	second  int
	enlarge bool
}

// Limit speculative work since MyGo shares the text engine with the UI.
func (l *bulletLayouts) warm(parent context.Context, w bulletWindow) {
	if w.data == nil {
		return
	}
	items := w.data.items
	// Reserve a share for each second, even if the first one is crowded.
	const perSecond = 48
	var work []glyphKey
	seen := make(map[glyphKey]bool)
	for second := w.second; second < w.second+3; second++ {
		i := sort.Search(len(items), func(i int) bool { return items[i].TimeSec >= float64(second) })
		for _, item := range items[i:min(len(items), i+perSecond)] {
			if item.TimeSec >= float64(second+1) {
				break
			}
			k := bulletKey(item, w.font, w.enlarge)
			if !seen[k] && l.recent[k].glyphs == nil && l.older[k].glyphs == nil {
				work = append(work, k)
				seen[k] = true
			}
		}
	}
	if len(work) == 0 {
		return
	}
	window := ui.Current()
	ctx, cancel := context.WithCancel(parent)
	ui.OnCleanup(cancel)
	go func() {
		for len(work) > 0 {
			batch := work[:min(16, len(work))]
			work = work[len(batch):]
			ready := make([]bullet, len(batch))
			for i, k := range batch {
				if ctx.Err() != nil {
					return
				}
				ready[i] = shapeGeometry(k.text, k.font)
			}
			window.Post(func() {
				if ctx.Err() == nil {
					for i, k := range batch {
						l.put(k, ready[i])
					}
				}
			})
		}
	}()
}
