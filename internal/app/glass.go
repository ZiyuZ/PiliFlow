package app

import (
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The pointer moves a soft highlight along the upper edge. This is a
// paint-only effect: it never shifts the controls or the seek target.
func (a *App) controlMaterial(bar ui.Element, hover *ui.Signal[bool]) {
	bar.MaterialFunc(func() ui.Material { return a.overlayMaterial(false, false) })
	bar.OnHover(hover.Set)
	if theme.ReduceMotion.Peek() {
		return
	}
	light := ui.AnimateTo(func() float32 {
		if !hover.Get() {
			return 0
		}
		c := a.cfg.Get()
		if c.Appearance.LiteMode || c.Player.OverlayMaterial != "liquid" {
			return 0
		}
		return float32(c.Player.GlassStrength) / 100
	}, ui.Untrack(theme.TransitionHover).Animation)
	var x float32
	bar.OnPointerMove(func(px, _ float32) {
		x = px
		if light.Peek() > 0 {
			bar.Repaint()
		}
	})
	ui.Effect(func() {
		_ = light.Get()
		bar.Repaint()
	})
	bar.Draw(func(p *ui.Painter, r ui.Rect) {
		k := light.Peek()
		if k <= 0 || r.W <= 0 || p.ReduceMotion() || p.Preferences().ReduceTransparency || p.Preferences().HighContrast {
			return
		}
		p.FillRadialGradient(r, ui.RadialGradient{
			Center: ui.Point{X: max(.001, min(1, x/r.W))}, Radius: 96,
			Stops: []ui.GradientStop{
				{At: 0, Color: s.RGBA(232, 246, 255, .16*k)},
				{At: .4, Color: s.RGBA(214, 235, 255, .05*k)},
				{At: 1, Color: s.Transparent},
			},
		}, theme.RadiusLG)
	})
}

// Controls and drawers share one lens. The drawer's reading surface has
// a denser tint and a quieter rim, independent of blur and refraction.
type liquidOverlay struct {
	strength                  float32
	tint                      s.Color
	dark, drawer, interactive bool
}

func glassTintAlpha(k float32) float32 { return .22 + .4*(1-k)*(1-k) }

func (g liquidOverlay) PaintMaterial(p *ui.Painter, box ui.Rect, radii [4]float32) {
	pref := p.Preferences()
	if pref.ReduceTransparency || pref.HighContrast {
		p.FillRadii(box, radii, g.tint.Alpha(1))
		return
	}
	k, scale := g.strength, p.Scale()
	short := min(box.W, box.H)
	// Spread the curve inwards but cap displacement on small controls.
	bezel := min(short*.5, 10+40*k)
	bend := min(short*.80, bezel*2.4*k)
	blur := .65 + 8*(1-k)*(1-k)
	rim := .12 + .76*k
	if g.interactive && p.Hovered() {
		rim += .12 * k
		if p.Pressed() {
			bend *= .78
		}
	}
	tint, wide := p.EffectColor(g.tint)
	if g.drawer {
		bend = min(bend, 64)
		rim *= .45
	}
	if p.Accelerated() {
		g.paintLens(p, box, radii[0], bezel, bend, blur, rim, tint)
		return
	}
	// Software rendering uses MyGo's native lens in device pixels. Running
	// the fragment program through a per-pixel interpreter is too expensive.
	tone := [4]float32{.065, .46 + .07*k, 1.32, 1.4 + 1.1*k}
	if !g.dark {
		tone = [4]float32{.68 - .12*k, .99, 1.15, 1.25}
	}
	p.Effect(glass.Effect, box, radii, blur*scale, [5][4]float32{
		{bezel * scale, bend * scale, rim, (.85 + 1.25*k) * scale},
		tint, tone, {.57, .822, 0, 0}, wide,
	})
	if k > 0 && !g.drawer {
		g.reflections(p, box, radii[0])
	}
}

func (g liquidOverlay) reflections(p *ui.Painter, box ui.Rect, radius float32) {
	// Keep the reflections at the edges, away from text and controls.
	k := g.strength
	band := min(.30, 14/max(1, box.H))
	p.FillGradient(box, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
		{At: 0, Color: s.RGBA(235, 246, 255, .29*k)},
		{At: band, Color: s.Transparent},
		{At: 1 - band, Color: s.Transparent},
		{At: 1, Color: s.RGBA(185, 216, 255, .15*k)},
	}}, radius)
}
