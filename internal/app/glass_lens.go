package app

import (
	_ "embed"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// Compile once before the first window. MyGo prepares the Direct3D program
// asynchronously. Only the uniform values vary between controls and frames.
//
//go:embed glass_lens.kage
var lensSource string

var (
	playerLens = shader.MustCompile(lensSource)
	lensShape  = playerLens.Uniform("Shape")
	lensTint   = playerLens.Uniform("Tint")
	lensLight  = playerLens.Uniform("Light")
)

func (g liquidOverlay) paintLens(p *ui.Painter, box ui.Rect, radius, bezel, bend, blur, rim float32, tint [4]float32) {
	var light, clarity float32
	if !g.dark {
		light = 1
	}
	if g.drawer {
		clarity = g.strength
	}
	values := playerLens.NewValues()
	values.Vec4(lensShape, radius, bezel, bend, g.strength)
	values.Vec4(lensTint, tint[0], tint[1], tint[2], tint[3])
	values.Vec3(lensLight, light, rim, clarity)
	playerLens.Draw(p, box, shader.Options{Radius: radius, BackdropBlur: blur, Values: values})
}
