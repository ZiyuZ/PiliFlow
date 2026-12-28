package theme

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SliderThumb is drawn after the track so a pressed lens samples the fill.
// A change of material never changes the slider's range or hit target.
type SliderThumb struct{ press feedback }

func (thumb *SliderThumb) Paint(p *ui.Painter, x, y, w, h float32, face s.Color) {
	held := thumb.press.level(p, p.Pressed())
	scale := 1 + .35*held
	w, h = w*scale, h*scale
	box := ui.Rect{X: x - w/2, Y: y - h/2, W: w, H: h}
	radius := h / 2
	p.Shadow(box, radius, 0, 1.5, 6, 0, s.RGBA(0, 0, 0, .18))
	c := material.Peek()
	pref := p.Preferences()
	if held > 0 && c.kind == "liquid" && !pref.ReduceTransparency && !pref.HighContrast {
		liquidOverlay{strength: c.strength}.PaintMaterial(p, box, [4]float32{radius, radius, radius, radius})
		p.Border(box, face.Alpha(.65), 1, radius)
		if held == 1 {
			return
		}
		face = face.Alpha(1 - held)
	}
	p.Fill(box, face, radius)
	if held == 0 {
		p.Border(box, s.RGBA(0, 0, 0, .15), 1, radius)
	}
}
