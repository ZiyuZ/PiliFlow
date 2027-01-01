package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	barMargin    = 14
	stageEdge    = 20
	panelGap     = 12
	drawerMargin = 12
)

func drawerInset(overlay bool, drawer float32) float32 {
	if overlay {
		return drawer + drawerMargin
	}
	return drawer
}

// Resolve geometry and glass treatment together, including adaptive fallback.
// When the right pillarbox alone already clears the drawer, keep the video
// centered in place instead of shifting it unnecessarily; otherwise nudge only
// as far left as needed before squeezing.
func drawerLayout(size ui.Size, ratio, drawer float32, mode, fallback string) (s.Transform, bool) {
	width, height := size.Width, size.Height
	// Keep enough picture area for the compact playback controls.
	if width-drawer < 400+2*barMargin || height <= 0 || ratio <= 0 || mode == "overlay" {
		return s.Transform{Scale: 1}, true
	}
	fitted := min(width, height*ratio)
	rightMargin := (width - fitted) / 2
	if rightMargin >= drawer {
		return s.Transform{Scale: 1}, false
	}
	if width-fitted >= drawer {
		return s.Transform{X: -(drawer - rightMargin), Scale: 1}, false
	}
	if mode == "adaptive" && fallback == "overlay" {
		return s.Transform{Scale: 1}, true
	}
	return s.Transform{
		X:     -drawer / 2,
		Scale: min(1, (width-drawer)/fitted),
	}, false
}

// Keep type, seek handles and hit targets at the user's chosen scale.
// The drawer leaves room underneath when even compact controls won't fit beside it.
type controlLayout struct {
	width, x, bottom float32
	stacked, docked  bool
}

func controlsLayout(stageW, drawer float32, docked bool) controlLayout {
	const maxWidth, narrowest = 740, 400
	layout := controlLayout{docked: docked}
	margins := float32(2 * barMargin)
	if docked {
		margins = 0
	}
	if drawer > 0 && stageW-margins-drawer < narrowest {
		layout.stacked = true
		drawer = 0
	}
	layout.width = max(1, stageW-margins-drawer)
	if docked {
		layout.x = -drawer / 2
	} else {
		layout.width = min(maxWidth, layout.width)
		layout.x = min(0, (stageW-layout.width-margins)/2-drawer)
		layout.bottom = stageEdge
	}
	return layout
}

// Leave room for long timestamps and a useful stretch of seek track.
type controlRows struct{ inline, compact, small bool }

func (l controlLayout) rows() controlRows {
	if l.docked && l.width >= 800 {
		return controlRows{inline: true, compact: l.width < 1080}
	}
	return controlRows{compact: l.width < 700, small: l.width < 510}
}

// Bottom-up coordinates keep layout independent of animation and stage height.
// The bar is measured after layout, so a heat curve or compact row needs no
// extra offsets. Corner prompts move only when their footprints intersect.
type playerFooter struct {
	bar, left, right ui.Rect
}

func (panel playerFooter) clearance(x, width float32) float32 {
	var bottom float32
	for _, box := range [...]ui.Rect{panel.bar, panel.right, panel.left} {
		if box.H > 0 && x < box.X+box.W+panelGap && x+width+panelGap > box.X {
			bottom = max(bottom, box.Y+box.H+panelGap)
		}
	}
	return bottom
}

func layoutFooter(width, drawer float32, layout controlLayout, bar, left, right ui.Size) playerFooter {
	var f playerFooter
	if bar.Height > 0 {
		f.bar = ui.Rect{X: (width-bar.Width)/2 + layout.x, Y: layout.bottom, W: bar.Width, H: bar.Height}
	}
	place := func(x float32, size ui.Size) ui.Rect {
		return ui.Rect{X: x, Y: max(stageEdge, f.clearance(x, size.Width)), W: size.Width, H: size.Height}
	}
	f.right = place(max(stageEdge, width-drawer-stageEdge-right.Width), right)
	f.left = place(stageEdge, left)
	return f
}

// Only sizes feed back into placement. Moving a panel never changes its measurement.
func measurePanel(el ui.Element, size *ui.Signal[ui.Size]) {
	measured := el.Size()
	ui.Watch(measured.Get, func(current, _ ui.Size) { size.Set(current) })
	ui.OnCleanup(func() { size.Set(ui.Size{}) })
}
