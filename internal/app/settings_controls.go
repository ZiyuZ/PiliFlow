package app

import (
	"slices"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A scaled wide-screen sample, independent of the settings column's width.
// Keep the same elements mounted as the track moves between the two wings.
func (a *App) controlPreview() {
	p := ui.Untrack(theme.ResolveCinema)
	dock := theme.LayoutProgress(func() bool { return a.cfg.Get().Player.ControlLayout == "docked" }, theme.TransitionVideoBar)
	ui.Box().Style(s.Width(s.Fill), s.Padding(0, 16, 14)).Children(func() {
		scene := ui.Box().Label("控制栏样式预览").IgnoreInput(true).Style(s.Width(s.Fill), s.Height(158), s.Radius(theme.RadiusSM), s.Overflow(s.Clip))
		scene.Style(s.Background(s.Hex("#000000")), s.Align(s.Center), s.Justify(s.Center))
		size := scene.Size()
		edge := func() float32 {
			w := size.Get().Width
			return (1 - dock()) * max(12, (w-420)/2)
		}
		scene.Children(func() {
			// Leave side bars visible even when the settings column is narrow.
			ui.Show(a.ambientEnabled, func() {
				ui.Box().Style(s.Position(s.Absolute), s.Insets(-16), s.Blur(18), s.Opacity(ambientOpacity), theme.FadeMotion()).Draw(glassLandscape)
			})
			ui.Box().Style(s.Width(s.Percent(74)), s.MaxWidth(410), s.Height(s.Fill)).Draw(glassLandscape)
			bar := ui.Box().MaterialFunc(theme.ControlMaterial).Style(s.Position(s.Absolute), s.Left(edge), s.Right(edge),
				s.Bottom(func() float32 { return (1 - dock()) * 14 }), s.Height(func() float32 { return 72 - 28*dock() }),
				s.Radius(func() float32 { return theme.RadiusLG * (1 - dock()) }), s.TextColor(p.Text),
				s.Background(p.OverlaySurface), s.BorderWidth(1), s.BorderColor(p.OverlayBorder), theme.OverlayShadow)
			bar.Children(func() {
				wing := s.Of(s.Position(s.Absolute), s.Bottom(11), s.Height(20), s.Align(s.Center), s.Gap(12))
				left := ui.Row().Style(wing, s.Left(14))
				right := ui.Row().Style(wing, s.Right(14))
				optional := func(label string, child func()) {
					ui.Show(func() bool {
						return size.Get().Width >= 390 && !slices.Contains(a.cfg.Get().Player.HiddenControls, label)
					}, child)
				}
				left.Children(func() {
					ui.Icon(w.Play).Style(s.Size(17))
					optional("下一个", func() { ui.Icon(w.SkipForward).Style(s.Size(16)) })
					ui.Icon(w.Volume2).Style(s.Size(16))
				})
				right.Children(func() {
					optional("仅音频", func() { ui.Icon(w.Headphones).Style(s.Size(16)) })
					optional("弹幕开关", func() { ui.Text("弹").Style(theme.Caption, s.TextColor(p.Accent)) })
					optional("倍速", func() { ui.Text("1×").Style(theme.Caption, theme.Tabular, s.TextColor(p.Text)) })
					ui.Icon(w.Maximize2).Style(s.Size(16))
				})
				// Narrow the track before lowering it so the labels miss the buttons.
				inset := func(el ui.Element) func() float32 {
					sz := el.Size()
					return func() float32 { return 14 + min(1, dock()*3)*(sz.Get().Width+14) }
				}
				ui.Row().Style(s.Position(s.Absolute), s.Left(inset(left)), s.Right(inset(right)), s.Height(20),
					s.Bottom(func() float32 { return 11 + 28*(1-dock()) }), s.Align(s.Center), s.Gap(9)).Children(func() {
					ui.Text("01:24").Style(theme.Micro, theme.Tabular)
					ui.Box().Style(s.Width(0), s.Grow(1), s.Height(4), s.Radius(2), s.Background(p.Text.Alpha(.30))).Children(func() {
						ui.Box().Style(s.Width(s.Percent(42)), s.Height(s.Fill), s.Radius(2), s.Background(p.Accent)).Children(func() {
							ui.Box().Style(s.Position(s.Absolute), s.Right(-4), s.Top(-2), s.Size(8), s.Radius(4), s.Background(p.Text))
						})
					})
					ui.Text("03:20").Style(theme.Micro, theme.Tabular, s.TextColor(p.TextSecondary))
				})
			})
		})
	})
}
