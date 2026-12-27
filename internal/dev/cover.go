//go:build !release

package dev

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Illustrations for the component gallery, kept out of release builds.
func demoCover(index int) func(*ui.Painter, ui.Rect) {
	colors := [][4]string{
		{"#812E48", "#F79861", "#511C39", "#FFE69C"},
		{"#2C356F", "#CE96EA", "#25204A", "#BDF9FA"},
		{"#204161", "#E3AC9B", "#152C45", "#FCEDC0"},
	}[index]
	ink, spot := s.Hex(colors[2]), s.Hex(colors[3])
	return func(b *ui.Painter, r ui.Rect) {
		b.FillGradient(r, ui.LinearGradient{From: s.Hex(colors[0]), To: s.Hex(colors[1]), Angle: 155}, 0)
		u := r.W / 320
		x := func(v float32) float32 { return r.X + v*u }
		y := func(v float32) float32 { return r.Y + v*u }
		rect := func(a, d, w, h float32, c s.Color) { b.Fill(ui.Rect{X: x(a), Y: y(d), W: w * u, H: h * u}, c, 0) }
		disc := func(a, d, radius float32, c s.Color) {
			b.Fill(ui.Rect{X: x(a - radius), Y: y(d - radius), W: 2 * radius * u, H: 2 * radius * u}, c, radius*u)
		}
		line := func(a, d, z, h, w float32, c s.Color) { b.Line(x(a), y(d), x(z), y(h), w*u, c) }
		switch index {
		case 0:
			// Sunlit terraced fields and rows of cypress trees.
			disc(260, 46, 24, spot)
			for i := 0; i < 9; i++ {
				var path ui.Path
				path.MoveTo(x(-2), y(182))
				for j := -1; j < 36; j++ {
					h := float32(96+i*11) + float32(16*math.Sin(float64(j)*.14+float64(i)*.45+3.4))
					path.LineTo(x(float32(j*10)), y(h))
				}
				path.LineTo(x(330), y(182)).Close()
				b.FillPath(&path, ink.Mix(spot, float32(8-i)/11))
			}
			for i := 0; i < 5; i++ {
				a := float32(172 + i*14)
				h := float32(34 + i%3*9)
				b.Fill(ui.Rect{X: x(a), Y: y(103 - h), W: 7 * u, H: h * u}, ink, 4*u)
			}
		case 1:
			// A turntable viewed from directly above.
			b.Fill(ui.Rect{X: x(144), Y: y(18), W: 166 * u, H: 145 * u}, ink, 12*u)
			disc(214, 87, 60, spot)
			disc(214, 87, 52, ink)
			disc(214, 87, 16, spot)
			disc(214, 87, 4, ink)
			disc(292, 40, 10, spot)
			line(292, 40, 282, 111, 3, spot)
			line(282, 111, 263, 128, 4, spot)
			for i := 0; i < 6; i++ {
				rect(160+float32(i*9), 149, 5, 3, spot)
			}
		case 2:
			// Rain, layered neon buildings and reflected lights.
			for i := 0; i < 18; i++ {
				a := float32(i * 19)
				h := float32(86 + int(22*math.Sin(float64(i))))
				if i > 8 {
					h -= 42
				}
				rect(a, h, 18, 140-h, ink.Alpha(.86))
				rect(a+3, h+8, 2, 124-h, spot.Alpha(.7))
				for j := 0; j < 5; j++ {
					rect(a+float32(j%2)*5, 144+float32(j*7), 13, 2, spot.Alpha(.4))
				}
			}
			for i := 0; i < 40; i++ {
				a, d := float32((i*73)%320), float32(i*i%154)
				line(a, d, a-4, d+13, 1, spot.Alpha(.38))
			}
		}
	}
}
