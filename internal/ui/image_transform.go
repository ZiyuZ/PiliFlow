package ui

import "github.com/egoist/mygo/ui"

// The zero value fits the full image. A positive scale is DIPs per source pixel.
type imageTransform struct {
	scale, x, y float32
	reading     bool
}

type imageFrame struct {
	w, h, iw, ih float32
}

func (f imageFrame) fit() float32 {
	return min(f.w/f.iw, f.h/f.ih)
}

func (f imageFrame) long() bool { return f.ih > 2*f.iw && f.ih*f.w > f.h*f.iw }

func (f imageFrame) bounded(t imageTransform) imageTransform {
	if t.reading {
		t.scale = f.w / f.iw
	} else if t.scale == 0 {
		t.scale = f.fit()
	}
	dx, dy := max(0, (f.iw*t.scale-f.w)/2), max(0, (f.ih*t.scale-f.h)/2)
	t.x, t.y = max(-dx, min(dx, t.x)), max(-dy, min(dy, t.y))
	return t
}

func (f imageFrame) rect(t imageTransform) ui.Rect {
	t = f.bounded(t)
	w, h := f.iw*t.scale, f.ih*t.scale
	return ui.Rect{X: (f.w-w)/2 + t.x, Y: (f.h-h)/2 + t.y, W: w, H: h}
}

func (f imageFrame) zoom(t imageTransform, x, y, scale float32) imageTransform {
	t = f.bounded(t)
	scale = max(min(f.fit(), .1), min(max(8, f.fit()*4), scale))
	ratio := scale / t.scale
	// Preserve the image point underneath the cursor until an edge is reached.
	return f.bounded(imageTransform{scale: scale, x: (x-f.w/2)*(1-ratio) + t.x*ratio, y: (y-f.h/2)*(1-ratio) + t.y*ratio})
}

func (f imageFrame) read() imageTransform {
	return f.bounded(imageTransform{reading: true, y: (f.ih*f.w/f.iw - f.h) / 2})
}
