package app

import (
	"slices"

	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type homeBatch struct {
	data *feedData
	y    float32
}

type homeBatches struct {
	freshIdx      int // Only actual requests advance the server cursor.
	back, forward []homeBatch
}

func snapshotBatch(d *feedData, y float32) homeBatch {
	// Pages are immutable. Retain the rows, not a pending request or error.
	return homeBatch{&feedData{items: d.items, offset: d.offset, page: d.page, more: d.more}, y}
}

func (h *homeBatches) remember(d *feedData, y float32) {
	const maxPrevious = 4
	if len(h.back) == maxPrevious {
		h.back = slices.Delete(h.back, 0, 1)
	}
	h.back = append(h.back, snapshotBatch(d, y))
	h.forward = nil
}

func (a *App) homeBatchButtons(p theme.Palette, scroll *ui.ScrollState) {
	f := a.feeds[tabs.SectionHome]
	h := &a.recommendations
	// Both stacks change together with the visible feed.
	canStep := func(stack *[]homeBatch) func() bool {
		return func() bool {
			d := f.state.Get()
			return d.hasItems() && d.homeCategory == 0 && len(*stack) > 0
		}
	}
	step := func(from, to *[]homeBatch) {
		d := f.state.Peek()
		if len(*from) == 0 || !d.hasItems() || d.homeCategory != 0 {
			return
		}
		f.stopRequest()
		f.autoFillPages = 0
		i := len(*from) - 1
		target := (*from)[i]
		*from = slices.Delete(*from, i, i+1)
		*to = append(*to, snapshotBatch(d, scroll.Y()))
		a.tabs.BrowseScroll[tabs.SectionHome] = target.y
		f.state.Set(target.data)
		scroll.ScrollTo(0, target.y)
	}
	back, forward := canStep(&h.back), canStep(&h.forward)
	ui.Show(func() bool { return back() || forward() }, func() {
		ui.Row().Style(s.Gap(2), s.NoShrink(true), theme.ContentFade()).Children(func() {
			w.NavButton(p, w.ChevronLeft, "上一批推荐", back, func() { step(&h.back, &h.forward) })
			w.NavButton(p, w.ChevronRight, "下一批推荐", forward, func() { step(&h.forward, &h.back) })
		})
	})
}
