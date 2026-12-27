package app

import (
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Stable light and dark regions make it possible to compare the actual
// menu, playback controls and drawer without starting a video or loading a network image.
func (a *App) glassPreview(p theme.Palette) {
	ui.Box().Label("界面材质预览").Style(s.Width(s.Fill), s.Height(184), s.Padding(2, 16, 14)).Children(func() {
		// The sample fills its frame, so adaptive mode uses the user's
		// choice for a video with no spare space on either side.
		ui.DynamicOn(func() bool {
			cfg := a.cfg.Get().Player
			return cfg.DrawerMode == "squeeze" || cfg.DrawerMode == "adaptive" && cfg.AdaptiveFallback == "squeeze"
		}, func(docked bool) {
			scene := ui.Row().Style(s.Size(s.Fill), s.Overflow(s.Clip), s.Radius(theme.RadiusSM), s.Background(theme.Dark.CinemaBg))
			if !docked {
				scene.Draw(glassLandscape)
			}
			scene.Children(func() {
				stage := ui.Column().Style(s.Width(0), s.Grow(1), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Padding(12))
				if docked {
					stage.Draw(glassLandscape)
				}
				stage.Children(func() {
					w.MenuPreview()
					bar := ui.Row().Style(s.Width(s.Fill), s.MaxWidth(400), s.Height(50), s.Padding(0, 17), s.Gap(12),
						s.Align(s.Center), s.Radius(theme.RadiusLG), s.TextColor(theme.OnDark.Text),
						s.Background(p.OverlaySurface), s.BorderWidth(1), s.BorderColor(p.OverlayBorder), theme.OverlayShadow)
					bar.MaterialFunc(theme.ControlMaterial)
					bar.Children(func() {
						ui.Icon(w.Play).Style(s.Size(17))
						ui.Text("01:24").Style(theme.Caption, theme.Tabular, s.TextColor(theme.OnDark.Text))
						ui.Box().Style(s.Width(0), s.Grow(1), s.Height(4), s.Radius(2), s.Background(s.RGBA(255, 255, 255, .34))).Children(func() {
							ui.Box().Style(s.Width(s.Percent(42)), s.Height(s.Fill), s.Radius(2), s.Background(p.Accent))
						})
						ui.Icon(w.Volume2).Style(s.Size(17))
					})
				})
				ui.Box().Style(s.Width(s.Percent(28)), s.MaxWidth(180), s.Height(s.Fill), s.Padding(12)).Children(func() {
					ui.DynamicOn(func() bool {
						return theme.ResolveDrawer(a.cfg.Get().Player.DrawerTheme, p.Dark).Dark
					}, func(dark bool) {
						ink := theme.Light.Text
						if dark {
							ink = theme.Dark.Text
						}
						ui.Column().Label("抽屉预览").Style(s.Size(s.Fill), s.Overflow(s.Clip),
							s.Radius(theme.RadiusLG), s.Padding(12, 14), s.Gap(8), s.Justify(s.Center),
							s.Background(func() s.Color { return a.drawerBackground(dark) }),
							s.BorderWidth(1), s.BorderColor(ink.Alpha(.12)),
							theme.OverlayShadow).MaterialFunc(func() ui.Material {
							if docked {
								return nil
							}
							return a.drawerMaterial(dark)
						}).Children(func() {
							if docked {
								ui.Show(a.reflectDrawer, func() {
									ui.Box().Style(s.Position(s.Absolute), s.Insets(0), s.Opacity(reflectionOpacity), s.Pose(s.Transform{ScaleX: -1})).Draw(func(p *ui.Painter, r ui.Rect) {
										r.X -= r.W
										r.W *= 2
										glassLandscape(p, r)
									})
									drawerReflectionLens()
								})
							}
							ui.Text("简介").Style(theme.Caption, s.FontWeight(600), s.TextColor(ink))
							for _, width := range []float32{84, 100, 60} {
								ui.Box().Style(s.Width(s.Percent(width)), s.Height(4), s.Radius(2), s.Background(ink.Alpha(.32)))
							}
						})
					})
				})
			})
		})
	})
}

func glassLandscape(p *ui.Painter, r ui.Rect) {
	p.FillGradient(r, ui.LinearGradient{Angle: 155, Stops: []ui.GradientStop{
		{At: 0, Color: s.Hex("#39486E")}, {At: .36, Color: s.Hex("#9B8AD4")},
		{At: .7, Color: s.Hex("#FF998B")}, {At: 1, Color: s.Hex("#FFDC99")},
	}}, theme.RadiusSM)
	sun := r.H * .64
	p.Fill(ui.Rect{X: r.X + r.W*.76 - sun/2, Y: r.Y + 6, W: sun, H: sun}, s.Hex("#FFF0BF"), sun/2)
	for i, ridge := range [][]float32{
		{.63, .42, .56, .26, .61, .45, .62, .50, .73, .52, .32},
		{.24, .53, .40, .72, .59, .82, .75, .63, .71, .47, .38},
		{.52, .69, .55, .78, .9, .8, .92, .79, .85, .63, .51},
	} {
		var path ui.Path
		path.MoveTo(r.X, r.Y+r.H)
		for j, y := range ridge {
			path.LineTo(r.X+float32(j)*r.W/10, r.Y+y*r.H)
		}
		path.LineTo(r.X+r.W, r.Y+r.H).Close()
		p.FillPath(&path, []s.Color{s.Hex("#A76085"), s.Hex("#5F4C87"), s.Hex("#243758")}[i])
	}
}
