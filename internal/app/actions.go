package app

import (
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func actionButton(button ui.Element, icon *ui.SVG, label string) ui.Element {
	return button.Label(label).Style(s.Gap(6), s.NoShrink(true)).Children(func() {
		ui.Icon(icon).Style(s.Size(16))
		ui.Text(label).Style(theme.Body, s.FontWeight(500))
	})
}

func actionCard(p theme.Palette, icon *ui.SVG, title, subtitle, label string, click func()) {
	action := w.RefreshCw
	if label == "立即登录" {
		action = w.LogIn
	}
	w.StateCard(p, icon, title, subtitle, "", nil).Children(func() {
		actionButton(ui.PrimaryButton(""), action, label).Style(s.Margin(8, 0, 0)).OnClick(click)
	})
}
