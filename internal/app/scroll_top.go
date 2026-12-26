package app

import (
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The fixed title, filters and toolbars take roughly a fifth of the window.
// Use logical units so resizing and zooming also update a stationary list.
func scrollPageHeight(size ui.Size) float32 {
	return max(1, size.Height*.8)
}

func (a *App) scrollTop(scroll *ui.ScrollState) {
	if r := a.activeReading; r != nil && r.scroll == scroll {
		a.rememberDynamic()
		r.seeking.Set(false)
	}
	y := scroll.Y()
	if theme.ReduceMotion.Peek() || y > 3*scrollPageHeight(ui.Current().Size().Peek()) {
		scroll.ScrollTo(0, 0)
		return
	}
	scroll.ScrollTo(0, 0, ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut})
}

// Register Home with the page, not the conditional button. Modal overlays
// suspend underlying shortcuts and text inputs keep caret navigation.
func (a *App) topButton(p theme.Palette, scroll *ui.ScrollState) {
	ctx := ui.Current()
	size := ctx.Size()
	top := func() { a.scrollTop(scroll) }
	ui.Shortcut(0, ui.KeyHome, func() {
		if !ctx.FocusTakesText() {
			top()
		}
	})
	ui.Show(func() bool { return scroll.Y() >= scrollPageHeight(size.Get()) }, func() {
		w.IconButton(w.ArrowUpToLine, "回到顶部", top, theme.HintMotion(), s.Size(30), s.NoShrink(true), s.Radius(theme.RadiusSM), s.TextColor(p.TextSecondary), s.Hover(s.Background(p.TabHoverBg), s.TextColor(p.AccentText)))
	})
}
