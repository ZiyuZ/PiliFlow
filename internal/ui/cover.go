package ui

import (
	"fmt"
	"math"
	"net/url"
	"path"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/netimage"
)

// Each print pairs a sky, horizon, foreground ink and a luminous spot color.
var prints = [][4]string{
	{"#14375E", "#72C9CD", "#102D49", "#FFF0AE"}, {"#372453", "#F78580", "#231F47", "#FFDB94"},
	{"#0B4754", "#65B290", "#12363D", "#F8EBD4"}, {"#463B8A", "#7FBCEB", "#161D4B", "#FFB97A"},
	{"#812E48", "#F79861", "#511C39", "#FFE69C"}, {"#2C356F", "#CE96EA", "#25204A", "#BDF9FA"},
	{"#204161", "#E3AC9B", "#152C45", "#FCEDC0"}, {"#16444F", "#17A4B1", "#103041", "#FFBD75"},
	{"#493469", "#FB93A9", "#37193C", "#FAEFDE"}, {"#1C2643", "#4565AB", "#11172E", "#FE9D84"},
}

func normalizeImageURL(raw string, maxSide int) string {
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	} else if suffix, ok := strings.CutPrefix(raw, "http://"); ok {
		raw = "https://" + suffix
	}
	if maxSide <= 0 || strings.ContainsAny(raw, "@?#") {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.HasSuffix(strings.ToLower(u.Hostname()), ".hdslb.com") {
		return raw
	}
	switch strings.ToLower(path.Ext(u.Path)) {
	case ".jpg", ".jpeg", ".png", ".webp":
		if maxSide <= 160 {
			return raw + "@128w_128h_1c.webp"
		}
		return raw + fmt.Sprintf("@%dw.webp", min(maxSide, 800))
	}
	return raw
}

func RemoteImageContain(raw string, maxSide int) ui.Element {
	// ui.Contain is zero, which netimage.Image treats as its default (Cover).
	// Keep the async loader and cache, but apply the fit on the image itself.
	src := netimage.Load(normalizeImageURL(raw, maxSide), netimage.Options{MaxSide: maxSide})
	return ui.Image(src.Get).Fit(ui.Contain).Style(s.Size(s.Fill), s.MinWidth(0), s.MinHeight(0))
}

func RemoteImage(raw string, maxSide int) ui.Element {
	return netimage.Image(normalizeImageURL(raw, maxSide), netimage.Options{MaxSide: maxSide, Fit: ui.Cover}).Style(s.Size(s.Fill))
}

func Cover(c Card) {
	if c.Poster {
		cover(c, s.AspectRatio(3.0/4), theme.RadiusMD, 480, 8)
		return
	}
	cover(c, s.AspectRatio(16.0/9), theme.RadiusMD, 640, 8)
}

func CoverFlush(c Card) {
	cover(c, s.AspectRatio(16.0/9), 0, 640, 8)
}

const compactBadgeInset = 6

func CompactCover(c Card, radius float32) {
	cover(c, s.AspectRatio(16.0/9), radius, 320, compactBadgeInset)
}

func GalleryArt(art int) {
	cover(Card{Art: art}, s.Height(s.Fill), theme.RadiusMD, 640, 8)
}

func LiveCover(url string, badges func()) {
	cover(Card{CoverURL: url}, s.AspectRatio(16.0/9), theme.RadiusMD, 640, 8, badges)
}
func cover(c Card, height s.Attr, radius float32, width, badgeInset int, overlay ...func()) {
	colors := prints[c.Art%len(prints)]
	ink, spot := s.Hex(colors[2]), s.Hex(colors[3])
	p := theme.OnDark
	ui.Box().Style(s.Width(s.Fill), height, s.Radius(radius), s.Overflow(s.Clip),
		ui.GradientFill(ui.LinearGradient{From: s.Hex(colors[0]), To: s.Hex(colors[1]), Angle: 155})).Children(func() {
		var image ui.Element
		if c.CoverURL != "" {
			image = RemoteImage(c.CoverURL, width).Label("视频封面")
		} else {
			image = ui.Box().Style(s.Position(s.Absolute), s.Insets(0)).Draw(func(b *ui.Painter, r ui.Rect) {
				drawPrint(b, r, c.Art, ink, spot)
			})
		}
		if !theme.ReduceMotion.Peek() {
			image.Style(s.GroupHover(s.Scale(1.025)), ui.Animate(ui.Untrack(theme.TransitionCard)))
		}
		if len(overlay) > 0 {
			overlay[0]()
			return
		}
		if c.OpenFeedback != nil {
			defer ui.DynamicOn(c.OpenFeedback, coverFeedback)
		}
		if c.Caption != "" && c.CoverURL == "" {
			ui.Text(c.Caption).Style(s.Position(s.Absolute), s.Left(16), s.Top(s.Percent(24)), s.TextColor(p.Text), s.FontSize(22), s.FontWeight(700), s.LetterSpacing(1))
		}
		if c.Progress != nil {
			ui.DynamicOn(c.Progress, func(progress float32) {
				if progress <= 0 {
					return
				}
				if progress >= 1 {
					ui.Box().IgnoreInput(true).Label("已看完").Style(s.Position(s.Absolute), s.Insets(0), s.Background(s.RGBA(0, 0, 0, .2)))
				}
				barHeight := float32(4)
				if width == 320 {
					barHeight = 3
				}
				ui.Box().IgnoreInput(true).Label("观看进度").Style(s.Position(s.Absolute), s.Bottom(0), s.Left(0), s.Right(0), s.Height(barHeight), s.Background(p.BadgeBg)).Children(func() {
					ui.Box().Style(s.Height(s.Fill), s.Width(s.Percent(100*min(1, progress))), s.Background(s.Palette.Accent))
				})
			})
		}
		if c.PosterScores != nil {
			ui.DynamicOn(c.PosterScores, func(scores string) {
				if scores != "" {
					ui.Text(scores).IgnoreInput(true).Style(theme.Micro, theme.Tabular, s.FontWeight(600), s.LineHeight(1.4),
						s.Position(s.Absolute), s.Top(badgeInset), s.Left(badgeInset), s.Padding(3, 6),
						s.Radius(theme.RadiusXS), s.Background(p.BadgeBg), s.TextColor(p.Text))
				}
			})
		}
		if c.Duration == "" {
			return
		}
		ui.Text(c.Duration).Style(theme.Micro, theme.Tabular,
			s.Position(s.Absolute), s.Bottom(badgeInset), s.Right(badgeInset),
			s.Padding(3, 6),
			s.Radius(theme.RadiusXS),
			s.Background(p.BadgeBg),
			s.TextColor(p.Text))
		ui.Box().Style(center,
			s.Position(s.Absolute), s.Left(12), s.Bottom(10), s.Size(30),
			s.Background(p.BadgeBg),
			s.Radius(theme.RadiusPill),
			s.Opacity(0), s.GroupHover(s.Opacity(1)),
			ui.Animate(ui.Untrack(theme.TransitionOverlay))).Children(func() {
			ui.Icon(Play).Style(s.Size(15),
				s.TextColor(p.Text))
		})
	})
}

func coverFeedback(label string) {
	if label == "" {
		return
	}
	layer := ui.Box().IgnoreInput(true).Label(label)
	size := layer.Size()
	layer.Style(s.Position(s.Absolute), s.Insets(0), s.ZIndex(2),
		s.Align(s.Center), s.Justify(s.Center), s.Background(s.RGBA(9, 13, 21, .63)),
		s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)),
		ui.Animate(ui.Untrack(theme.TransitionCoverFeedback))).Children(func() {
		ui.DynamicOn(func() bool { return size.Get().Width < 172 }, func(compact bool) {
			icon, font, gap := 30, 15, 8
			if compact {
				icon, font, gap = 19, 12, 3
			}
			ui.Column().Style(s.Align(s.Center), s.Gap(gap), s.TextColor(theme.OnDark.Text),
				s.Enter(s.Scale(.92), s.Y(3)), ui.Animate(ui.Untrack(theme.TransitionTabCue))).Children(func() {
				ui.Box().Style(center, s.Size(icon), s.Radius(theme.RadiusPill), s.Background(theme.OnDark.Text)).Children(func() {
					ui.Icon(Check).Style(s.Size(icon-6), s.TextColor(s.Hex("#172030")))
				})
				ui.Text(label).Style(s.FontSize(font), s.FontWeight(600), s.MaxLines(1), s.TextAlign(s.Center))
			})
		})
	})
}

func drawPrint(b *ui.Painter, r ui.Rect, n int, ink, spot s.Color) {
	u := r.W / 320
	x := func(v float32) float32 { return r.X + v*u }
	y := func(v float32) float32 { return r.Y + v*u }
	rect := func(a, d, w, h float32, c s.Color) { b.Fill(ui.Rect{X: x(a), Y: y(d), W: w * u, H: h * u}, c, 0) }
	disc := func(a, d, radius float32, c s.Color) {
		b.Fill(ui.Rect{X: x(a - radius), Y: y(d - radius), W: 2 * radius * u, H: 2 * radius * u}, c, radius*u)
	}
	phase := float64(n) * .85
	cx := float32(236 + 14*math.Sin(phase))
	line := func(a, d, z, h, w float32, c s.Color) { b.Line(x(a), y(d), x(z), y(h), w*u, c) }
	switch n % 12 {
	case 4:
		// Sunlit terraced fields and rows of cypress trees.
		disc(260, 46, 24, spot)
		for i := 0; i < 9; i++ {
			var path ui.Path
			path.MoveTo(x(-2), y(182))
			for j := -1; j < 36; j++ {
				h := float32(96+i*11) + float32(16*math.Sin(float64(j)*.14+float64(i)*.45+phase))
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
	case 5:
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
	case 6:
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
	case 7:
		disc(232, 84, 65, spot)
		for i := 0; i < 13; i++ {
			disc(193+float32(i*31%84), 48+float32(i*7%80), float32(3+i%8), ink.Alpha(.09))
		}
		for i := 0; i < 7; i++ {
			a, h := float32(i*52), float32(136+i%2*13)
			disc(a, h, 38, ink)
			rect(a-38, h, 76, 45, ink)
		}
		for i := 0; i < 15; i++ {
			disc(float32(i*47%320), float32(i*13%94), 1.2, spot)
		}
	case 8:
		// Snow peaks.
		for i := 0; i < 5; i++ {
			a, h := float32(22+i*67), float32(103-i*18)
			var path ui.Path
			path.MoveTo(x(a-120), y(185)).LineTo(x(a), y(h)).LineTo(x(a+98), y(185)).Close()
			b.FillPath(&path, ink.Mix(spot, float32(5-i)*.1))
			var ridge ui.Path
			ridge.MoveTo(x(a), y(h)).LineTo(x(a-26), y(h+(185-h)*.22)).LineTo(x(a-3), y(h+12)).LineTo(x(a+27), y(h+36)).Close()
			b.FillPath(&ridge, spot)
		}
	case 9:
		for i := 0; i < 18; i++ {
			a := float32(i * 19)
			h := float32(105 + 24*math.Cos(float64(i)*.4+phase))
			rect(a, h, 17, 182-h, spot)
			if i%7 != 2 && i%7 != 6 {
				rect(a+12, h, 10, 36, ink)
			}
		}
		for i := 0; i < 4; i++ {
			a, d := float32(170+i*35), float32(64-i%2*22)
			disc(a, d, 6, spot)
			line(a+5, d, a+5, d-25, 2, spot)
		}
	case 10:
		disc(237, 56, 32, spot)
		for _, side := range []float32{-1, 1} {
			for i := 0; i < 7; i++ {
				a := float32(202) + side*float32(12+i*i*4)
				h := float32(108 - i*7)
				rect(a, h, 5, 45, ink)
				line(a-7, h+3, a+11, h+3, 2, ink)
				line(a, h+8, a-side*float32(8*i+3), h+15, 1, ink)
			}
		}
		rect(0, 140, 320, 41, ink)
		for i := 0; i < 8; i++ {
			line(203, 140, float32(i*65-12), 186, 1, spot.Alpha(.65))
		}
	case 11:
		for i := 0; i < 85; i++ {
			disc(float32(i*83%320), float32((i*i*17+n)%180), float32(1+i%2)*.5, spot)
		}
		for i := 0; i < 11; i++ {
			d := float32(10 + i*8)
			b.Border(ui.Rect{X: x(cx - d), Y: y(90 - d), W: d * 2 * u, H: d * 2 * u}, spot.Alpha(.36), u, d*u)
		}
		disc(cx, 90, 22, spot)
		disc(cx-51, 53, 10, ink)
		disc(cx+47, 126, 8, spot)
	case 0:
		disc(cx, 68, 40, spot)
		for layer := 0; layer < 4; layer++ {
			var path ui.Path
			path.MoveTo(x(-5), y(184))
			for i := -1; i <= 22; i++ {
				t := float64(i)*.53 + phase + float64(layer)*2
				path.LineTo(x(float32(i*16)), y(float32(95+layer*21)+float32(16*math.Sin(t)+8*math.Cos(t*2.3))))
			}
			path.LineTo(x(327), y(185)).Close()
			b.FillPath(&path, ink.Alpha(.26+float32(layer)*.24))
		}
	case 1:
		disc(cx, 98, 89, ink)
		for i := 0; i < 15; i++ {
			d := float32(34 + 3*i)
			b.Border(ui.Rect{X: x(cx - d), Y: y(98 - d), W: d * 2 * u, H: d * 2 * u}, spot.Alpha(.24), u*.7, d*u)
		}
		disc(cx, 98, 28, spot)
		disc(cx, 98, 5, ink)
		for i := 0; i < 28; i++ {
			h := float32(5 + 22*math.Abs(math.Sin(float64(i)*.7+phase)))
			rect(float32(18+i*4), 123-h/2, 2, h, spot)
		}
	case 2:
		disc(cx, 75, 55, spot)
		for i := 0; i < 8; i++ {
			rect(cx-55, 76+float32(i*7), 110, float32(i)*.55+1, ink.Alpha(.4))
		}
		for k := 0; k < 2; k++ {
			for i := 0; i < 22; i++ {
				a := float32(i*16 - k*7)
				h := float32(112 + k*30 + int(27*math.Sin(float64(i*13+k)+phase)))
				rect(a, h, 15, 184-h, ink.Alpha(.6+float32(k)*.4))
				for j := 0; j < 4; j++ {
					if (i+j+n)%3 != 0 {
						rect(a+4, h+float32(j*8)+5, 5, 2, spot.Alpha(.8))
					}
				}
			}
		}
	case 3:
		for i := 0; i < 55; i++ {
			disc(float32(i*83%320), float32((i*i*17+n)%180), float32(1+i%2)*.65, spot.Alpha(.75))
		}
		disc(cx, 94, 62, ink)
		disc(cx+7, 87, 57, spot)
		disc(cx-6, 100, 55, ink)
		for i := 0; i < 4; i++ {
			b.Line(x(120), y(138+float32(i*4)), x(335), y(61+float32(i*4)), 1.7*u, spot.Alpha(.86))
		}
		disc(163, 66, 11, spot)
	}
}
