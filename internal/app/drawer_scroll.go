package app

import (
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo/ui"
)

// Keep MyGo's hit testing and drag handling even when the resting thumb fades.
func drawerScroll(view ui.Element, scroll *ui.ScrollState, p theme.Palette) ui.Element {
	if scroll == nil {
		scroll = ui.NewScrollState()
	}
	view.TrackScroll(scroll)
	ctx := ui.Current()
	if ui.Untrack(ctx.Preferences).AlwaysShowScrollbars {
		return view
	}
	paint := func(alpha float32) {
		view.ScrollbarStyle(ui.ScrollbarStyle{ThumbWidth: 5, Thumb: p.Text.Alpha(alpha), Hover: p.Text.Alpha(.5), Active: p.Text.Alpha(.65)})
	}
	paint(0)
	var cancel func()
	var last time.Time
	var fade func()
	fade = func() {
		elapsed := time.Since(last) - 700*time.Millisecond
		if elapsed < 0 {
			cancel = ctx.After(-elapsed, fade)
			return
		}
		if elapsed >= 200*time.Millisecond || ctx.Preferences().ReduceMotion {
			paint(0)
			cancel = nil
			return
		}
		paint(.32 * (1 - float32(elapsed)/float32(200*time.Millisecond)))
		cancel = ctx.After(20*time.Millisecond, fade)
	}
	ui.Watch(scroll.Y, func(_, _ float32) {
		if cancel == nil || time.Since(last) >= 700*time.Millisecond {
			paint(.32)
		}
		last = time.Now()
		if cancel == nil {
			cancel = ctx.After(700*time.Millisecond, fade)
		}
	})
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	return view
}
