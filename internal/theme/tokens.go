// Package theme provides PiliFlow styles and retained UI theme bindings.
package theme

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type Mode uint8

const (
	ModeSystem Mode = iota
	ModeLight
	ModeDark
)

var Appearance = ui.NewSignal(ModeSystem)

func (m Mode) IsDark(systemDark bool) bool {
	switch m {
	case ModeDark:
		return true
	case ModeLight:
		return false
	default:
		return systemDark
	}
}

func IsDark(systemDark bool) bool { return Appearance.Get().IsDark(systemDark) }

const (
	RadiusXS       = 6
	RadiusSM       = 8
	RadiusMD       = 14
	RadiusLG       = 20
	RadiusPill     = 999
	TitleBarHeight = 42
	RailWidth      = 56
	DrawerWidth    = 384
	TabMinWidth    = 120
	TabMaxWidth    = 210
	PagePadX       = 28
	PagePadY       = 20
	CardGap        = 16
)

var (
	PageTitle     = s.Of(s.FontSize(24), s.FontWeight(700), s.LetterSpacing(-0.4))
	SectionTitle  = s.Of(s.FontSize(17), s.FontWeight(600))
	CardTitle     = s.Of(s.FontSize(13.5), s.FontWeight(600), s.LineHeight(1.38), s.MaxLines(2))
	Body          = s.Of(s.FontSize(13.5), s.FontWeight(400))
	Caption       = s.Of(s.FontSize(12.5), s.FontWeight(400), s.TextColor(s.Palette.TextMuted))
	Micro         = s.Of(s.FontSize(11.5), s.FontWeight(500))
	Tabular       = s.FontFeatures("tnum")
	Mono          = s.Of(s.Font("Cascadia Mono, Consolas, Microsoft YaHei UI"), s.FontSize(12), s.FontWeight(500), Tabular)
	HUDTitle      = s.Of(s.FontSize(13), s.FontWeight(600))
	CardShadow    = s.Of(s.Shadow(s.BoxShadow{Y: 3, Blur: 12, Color: s.RGBA(10, 16, 30, .10)}))
	OverlayShadow = s.Of(s.Shadow(s.BoxShadow{Y: 8, Blur: 28, Color: s.RGBA(0, 0, 0, .32)}))
)
