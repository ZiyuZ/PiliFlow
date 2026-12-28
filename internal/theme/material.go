package theme

import (
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Keep material changes independent of palette changes. Dragging the strength
// slider repaints only mounted surfaces, without rebuilding the window.
type materialChoice struct {
	kind     string
	strength float32
}

var material = ui.NewSignal(materialChoice{kind: "plain"})

func SetMaterial(kind string, strength int) {
	if LiteMode.Peek() {
		kind = "plain"
	}
	material.Set(materialChoice{kind, float32(strength) / 100})
}

func Liquid() bool           { return material.Get().kind == "liquid" }
func GlassStrength() float32 { return material.Get().strength }

// Glass owns its foreground and tint. The application theme can change
// around it without turning the material white or putting dark text on it.
func SurfacePalette(p Palette) Palette {
	if !Liquid() {
		return p
	}
	glass := Dark
	glass.setAccent(AccentColorFor(AccentChoice.Get(), true, SystemAccent.Get()))
	return Current.Get().Apply(glass)
}

// Only frosted glass takes a tint from its host. Every refractive surface
// uses the same lens, including the slider thumb while dragging.
func SurfaceMaterial(frostedTint s.Color) ui.Material {
	c := material.Get()
	switch c.kind {
	case "liquid":
		return liquidOverlay{strength: c.strength}
	case "frosted":
		return Frosted{Tint: frostedTint}
	}
	return nil
}

func PanelMaterial(dark bool) ui.Material {
	tint := Light.Surface
	if dark {
		tint = Dark.Surface
	}
	return SurfaceMaterial(tint.Alpha(.85))
}

// Docked navigation has its own solid background. Only floating bars
// cover video and need to sample the surface below them.
func FloatingChrome(dark bool, floating func() bool) func() ui.Material {
	return func() ui.Material {
		if !floating() {
			return nil
		}
		return PanelMaterial(dark)
	}
}

func ControlMaterial() ui.Material {
	return SurfaceMaterial(s.RGBA(14, 16, 24, .70))
}

type Frosted struct{ Tint s.Color }

func (f Frosted) PaintMaterial(p *ui.Painter, r ui.Rect, radii [4]float32) {
	if pref := p.Preferences(); pref.ReduceTransparency || pref.HighContrast {
		p.FillRadii(r, radii, f.Tint.Alpha(1))
		return
	}
	glass.Blur{Radius: 16}.PaintMaterial(p, r, radii)
	p.FillRadii(r, radii, f.Tint)
}

type liquidOverlay struct {
	strength float32
}

func (g liquidOverlay) PaintMaterial(p *ui.Painter, box ui.Rect, radii [4]float32) {
	k, scale := g.strength, p.Scale()
	// The drawer's tint curve leaves the center readable over bright video.
	backing := s.RGBA(12, 16, 28, .37+.4*(1-k)*(1-k))
	pref := p.Preferences()
	if pref.ReduceTransparency || pref.HighContrast {
		p.FillRadii(box, radii, backing.Alpha(1))
		return
	}
	short := min(box.W, box.H)
	// Spread the curve inwards but cap displacement on small controls.
	bezel := min(short*.5, 10+40*k)
	bend := min(short*.80, bezel*2.4*k, 64)
	blur := .65 + 8*(1-k)*(1-k)
	rim := .45 * (.12 + .76*k)
	tint, wide := p.EffectColor(backing)
	if p.Accelerated() {
		g.paintLens(p, box, radii[0], bezel, bend, blur, rim, tint)
		return
	}
	// Software rendering uses MyGo's native lens in device pixels. Running
	// the fragment program through a per-pixel interpreter is too expensive.
	tone := [4]float32{.065, .46 + .07*k, 1.32, 1.4 + 1.1*k}
	p.Effect(glass.Effect, box, radii, blur*scale, [5][4]float32{
		{bezel * scale, bend * scale, rim, (.85 + 1.25*k) * scale},
		tint, tone, {.57, .822, 0, 0}, wide,
	})
}
