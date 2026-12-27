package theme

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
	surfaceLens = shader.MustCompile(lensSource)
	lensShape   = surfaceLens.Uniform("Shape")
	lensTint    = surfaceLens.Uniform("Tint")
	lensRim     = surfaceLens.Uniform("Rim")
)

func (g liquidOverlay) paintLens(p *ui.Painter, box ui.Rect, radius, bezel, bend, blur, rim float32, tint [4]float32) {
	values := surfaceLens.NewValues()
	values.Vec4(lensShape, radius, bezel, bend, g.strength)
	values.Vec4(lensTint, tint[0], tint[1], tint[2], tint[3])
	values.Float(lensRim, rim)
	surfaceLens.Draw(p, box, shader.Options{Radius: radius, BackdropBlur: blur, Values: values})
}
