package theme

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// An element owns its pointer and animation, while the lens is shared.
type litGlass struct {
	liquidOverlay
	pointer ui.Point
	glow    feedback
}

func (g liquidOverlay) AttachMaterial(el ui.Element) ui.Material {
	if ReduceMotion.Peek() {
		return g
	}
	lit := &litGlass{liquidOverlay: g}
	el.OnPointerMove(func(x, y float32) {
		if material.Peek().kind != "liquid" || ReduceMotion.Peek() {
			return
		}
		lit.pointer = ui.Point{X: x, Y: y}
		el.Repaint()
	})
	return lit
}

func (g *litGlass) UpdateMaterial(_ ui.Element, next ui.Material) bool {
	lens, ok := next.(liquidOverlay)
	if ok {
		g.liquidOverlay = lens
	}
	return ok
}

func (g *litGlass) PaintMaterial(p *ui.Painter, r ui.Rect, radii [4]float32) {
	g.liquidOverlay.PaintMaterial(p, r, radii)
	pref := p.Preferences()
	if r.W <= 0 || r.H <= 0 || p.ReduceMotion() || pref.ReduceTransparency || pref.HighContrast || g.strength == 0 {
		return
	}
	k := g.strength * g.glow.level(p, p.Hovered())
	if k <= 0 {
		return
	}
	p.FillRadialGradient(r, ui.RadialGradient{
		Center: ui.Point{X: max(.001, min(1, g.pointer.X/r.W)), Y: max(0, min(1, g.pointer.Y/r.H))}, Radius: 96,
		Stops: []ui.GradientStop{
			{At: 0, Color: s.RGBA(232, 246, 255, .16*k)},
			{At: .4, Color: s.RGBA(214, 235, 255, .05*k)},
			{At: 1, Color: s.Transparent},
		},
	}, radii[0])
}

// Local press and hover feedback only requests frames during a transition.
type feedback struct {
	start               time.Time
	from, target, value float32
}

func (f *feedback) level(p *ui.Painter, on bool) float32 {
	var target float32
	if on {
		target = 1
	}
	if target != f.target {
		f.from, f.target, f.start = f.value, target, p.Now()
	}
	if f.value != target {
		t := min(1, float32(p.Now().Sub(f.start))/(140*float32(time.Millisecond)))
		if t >= 1 || ReduceMotion.Peek() || p.ReduceMotion() {
			f.value = target
		} else {
			f.value = f.from + (target-f.from)*t*(2-t)
			p.RepaintNext()
		}
	}
	return f.value
}
