package ui

import (
	"fmt"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func PhotoColumns(n int) int {
	if n <= 1 {
		return 1
	}
	if n == 2 || n == 4 {
		return 2
	}
	return 3
}

func PhotoGrid(n int, compact bool, open func(int), photo func(int, int)) {
	if n == 0 {
		return
	}
	cols := PhotoColumns(n)
	grid := ui.Box().Style(s.Width(s.Fill), s.MinWidth(0), s.Columns(s.Repeat(cols, s.Fr(1))), s.Gap(8))
	if compact {
		grid.Style(s.MaxWidth(312), s.Gap(5))
	}
	grid.Children(func() {
		for i := range min(n, 9) {
			side := 480
			tile := ui.Box().Style(s.Width(s.Fill), s.Overflow(s.Clip), s.Radius(theme.RadiusSM))
			if open != nil {
				tile.Style(theme.CardMotion(), s.Cursor(s.CursorPointer)).OnClick(func() { open(i) })
			}
			if compact {
				tile.Label(fmt.Sprintf("查看评论图片 %d", i+1)).Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border))
				if n == 1 {
					tile.Style(s.MaxWidth(260), s.Height(168))
				} else {
					tile.Style(s.Height(96))
				}
			} else if n == 1 {
				side = 640
				tile.Style(s.AspectRatio(16.0/10), s.MaxHeight(280), s.Radius(theme.RadiusMD))
			} else {
				tile.Style(s.AspectRatio(1))
			}
			tile.Children(func() {
				photo(i, side)
				if i == 8 && n > 9 {
					ui.Text(fmt.Sprintf("+%d", n-9)).Style(theme.CardTitle, s.Position(s.Absolute), s.Right(6), s.Bottom(6), s.Padding(3, 6), s.Radius(theme.RadiusSM), s.Background(theme.OnDark.BadgeBg), s.TextColor(theme.OnDark.Text))
				}
			})
		}
	})
}

func QRCard(side int, draw func(*ui.Painter)) {
	canvas := ui.NewCanvas(side, side)
	drawn := false
	ui.Box().Style(s.Size(s.Length(side))).Draw(func(p *ui.Painter, r ui.Rect) {
		if !drawn {
			canvas.Draw(p, draw)
			drawn = true
		}
		p.Image(canvas.Bitmap(), r, ui.FillBox)
	})
}
