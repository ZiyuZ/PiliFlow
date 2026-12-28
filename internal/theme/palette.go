package theme

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"math"
)

type Palette struct {
	Dark                                                                                                  bool
	Bg, Surface, SurfaceElevated, SurfaceHover, SurfaceActive                                             s.Color
	RailBg, TitleBarBg, TabActiveBg, TabHoverBg, Hairline, HairlineStrong                                 s.Color
	Text, TextSecondary, TextMuted, TextFaint                                                             s.Color
	Accent, AccentHover, AccentPressed, AccentSoft, AccentText, OnAccent, Danger, DangerHover, DangerFill s.Color
	CinemaBg, OverlaySurface, OverlayBorder, OverlayText, OverlayMuted, OverlayHover                      s.Color
	DrawerSurface, DrawerBorder, DrawerOverlaySurface, DrawerOverlayBorder, HUDSurface, BadgeBg           s.Color
}

// Treat the base palettes as read-only. Resolve returns a customized copy.
var (
	Light  = base(false)
	Dark   = base(true)
	OnDark = cinema(Dark)
)

// Reactive appearance choices. Defaults match the classic PiliFlow palette.
var (
	AccentChoice = ui.NewSignal("pink")
	SystemAccent = ui.NewSignal(s.Color{})
	LiteMode     = ui.NewSignal(false)
)

// AccentColorFor maps a user accent choice to its light or dark variant.
// System accents fall back to pink when the platform color is unavailable.
func AccentColorFor(choice string, dark bool, system s.Color) s.Color {
	pick := func(light, night string) s.Color {
		if dark {
			return s.Hex(night)
		}
		return s.Hex(light)
	}
	switch choice {
	case "blue":
		return pick("#2563EB", "#60A5FA")
	case "green":
		return pick("#059669", "#34D399")
	case "amber":
		return pick("#D97706", "#FBBF24")
	case "system":
		if system.IsSet() {
			return system
		}
		return pick("#FB7299", "#FF7EA6")
	case "pink":
		return pick("#FB7299", "#FF7EA6")
	default:
		return pick("#FB7299", "#FF7EA6")
	}
}

func base(dark bool) Palette {
	pick := func(light, night string) s.Color {
		if dark {
			return s.Hex(night)
		}
		return s.Hex(light)
	}
	white := s.Hex("#FFFFFF")
	line := pick("#0F172A", "#FFFFFF")
	p := Palette{
		Dark: dark,
		Bg:   pick("#F7F8FA", "#111318"), Surface: pick("#FFFFFF", "#181B22"),
		SurfaceElevated: pick("#FFFFFF", "#222630"), SurfaceHover: pick("#EDF0F5", "#252933"),
		SurfaceActive: pick("#E3E7EE", "#303541"), RailBg: pick("#F1F3F6", "#0D0F14"),
		TabActiveBg: pick("#FFFFFF", "#242833"), TabHoverBg: line.Alpha(.055),
		Hairline: line.Alpha(.08), HairlineStrong: line.Alpha(.18),
		Text: pick("#14171F", "#F3F5F9"), TextSecondary: pick("#414856", "#C4CAD5"),
		TextMuted: pick("#596271", "#A1AABA"), TextFaint: pick("#858C99", "#707988"),
		Danger: pick("#C93440", "#FF737A"), DangerHover: s.Hex("#AD2034"), DangerFill: s.Hex("#C22C40"),
		CinemaBg: s.Hex("#08090C"), OverlaySurface: s.RGBA(18, 20, 26, .78),
		OverlayBorder: white.Alpha(.12), OverlayText: white, OverlayMuted: white.Alpha(.72),
		OverlayHover: white.Alpha(.11), DrawerSurface: s.RGBA(20, 22, 29, .94),
		DrawerOverlaySurface: s.RGBA(15, 17, 24, .82), DrawerOverlayBorder: white.Alpha(.16), HUDSurface: s.RGBA(14, 16, 22, .86),
		DrawerBorder: white.Alpha(.10), BadgeBg: s.RGBA(4, 5, 8, .76),
	}
	p.TitleBarBg = p.Bg
	p.setAccent(pick("#FB7299", "#FF7EA6"))
	return p
}

func (p *Palette) setAccent(c s.Color) {
	p.Accent = c
	p.AccentSoft = c.Alpha(.14)
	p.AccentText = c.Mix(p.Text, .38)
	// The same ink also appears on tinted pills and rail selections.
	bg := p.RailBg.Mix(c, .14)
	if p.Dark {
		bg = p.SurfaceElevated.Mix(c, .14)
	}
	for contrast(p.AccentText, bg) < 4.5 && p.AccentText != p.Text {
		next := p.AccentText.Mix(p.Text, .12)
		if next == p.AccentText {
			break
		}
		p.AccentText = next
	}
	// Hover and press move the fill away from its foreground color.
	white, black := s.Hex("#FFFFFF"), s.Hex("#000000")
	ink, tint := black, white
	if contrast(white, c) > contrast(black, c) {
		ink, tint = white, black
	}
	p.OnAccent = ink
	p.AccentHover = c.Mix(tint, .08)
	p.AccentPressed = c.Mix(tint, .16)
}

var linearSRGB = func() (values [256]float64) {
	for i := range values {
		x := float64(i) / 255
		if x <= .04045 {
			values[i] = x / 12.92
		} else {
			values[i] = math.Pow((x+.055)/1.055, 2.4)
		}
	}
	return
}()

func contrast(a, b s.Color) float64 {
	luminance := func(c s.Color) float64 {
		return .2126*linearSRGB[c.R] + .7152*linearSRGB[c.G] + .0722*linearSRGB[c.B]
	}
	x, y := luminance(a), luminance(b)
	return (max(x, y) + .05) / (min(x, y) + .05)
}

func cinema(p Palette) Palette {
	p.Bg, p.Surface, p.SurfaceElevated = p.CinemaBg, p.OverlaySurface, p.DrawerSurface
	p.Text, p.TextMuted, p.SurfaceHover = p.OverlayText, p.OverlayMuted, p.OverlayHover
	p.Hairline, p.TitleBarBg = p.OverlayBorder, p.CinemaBg
	return p
}

func Resolve(systemDark bool) Palette {
	p := Light
	if IsDark(systemDark) {
		p = Dark
	}
	p.setAccent(AccentColorFor(AccentChoice.Get(), p.Dark, SystemAccent.Get()))
	return Current.Get().Apply(p)
}

// ResolveCinema returns the dark cinema palette with the active accent
// choice and token overrides applied, so cinema controls match the app.
func ResolveCinema() Palette {
	p := OnDark
	p.setAccent(AccentColorFor(AccentChoice.Get(), p.Dark, SystemAccent.Get()))
	return Current.Get().Apply(p)
}

func (t Tokens) Apply(p Palette) Palette {
	if t.Accent != "" {
		if c, err := s.ParseHex(t.Accent); err == nil {
			p.setAccent(c)
		}
	}
	p.OverlaySurface = s.RGBA(18, 20, 26, t.OverlayOpacity)
	if p.Bg == p.CinemaBg {
		p = cinema(p)
	}
	return p
}

// Theme returns a fresh MyGo theme. MyGo AccentText is ink on a filled control.
func (p Palette) Theme() *ui.Theme {
	var t *ui.Theme
	if p.Dark {
		t = ui.DarkTheme()
	} else {
		t = ui.LightTheme()
	}
	t.Background, t.Surface, t.SurfaceHover, t.SurfacePressed = p.Bg, p.Surface, p.SurfaceHover, p.SurfaceActive
	t.Border, t.BorderStrong = p.Hairline, p.HairlineStrong
	t.Text, t.TextMuted = p.Text, p.TextMuted
	t.Accent, t.AccentHover, t.AccentPressed, t.AccentText = p.Accent, p.AccentHover, p.AccentPressed, p.OnAccent
	t.InactiveAccent, t.Danger = p.TextFaint, p.Danger
	t.Selection, t.Focus, t.Scrollbar = p.Accent.Alpha(.27), p.AccentText, p.Text.Alpha(.32)
	t.Font = "Segoe UI Variable Text, Microsoft YaHei UI, PingFang SC, Noto Sans CJK SC, sans-serif"
	t.Radius, t.FontSize = RadiusSM*Current.Get().CornerScale, 13.5
	return t
}

// ResolveDrawer applies the active accent and tokens independently of the cinema backdrop.
func ResolveDrawer(mode string, appDark bool) Palette {
	if Liquid() {
		return ResolveCinema()
	}
	switch mode {
	case "system":
		return Resolve(appDark)
	case "light":
		p := Light
		p.setAccent(AccentColorFor(AccentChoice.Get(), false, SystemAccent.Get()))
		return Current.Get().Apply(p)
	default:
		return ResolveCinema()
	}
}
