package ui

import (
	"slices"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// GridLayout keeps the header and the pagination action in the same scroll
// viewport as the rows. Use List for variable row heights and responsive
// columns. GridView's fixed cell height clips titles on narrow windows.
type GridLayout struct {
	Scroll         *ui.ScrollState
	Header, Footer func()
	Estimate       float32
}

func VirtualGrid[T comparable, K comparable](layout GridLayout, columns func() int, items func() []T, key func(T) K, render func(T)) {
	type line struct{ start, cols int }
	cols := ui.NewMemo(func() int { return max(1, columns()) })
	rows := ui.NewMemoFunc(func() []line {
		n, c := len(items()), cols.Get()
		lines := make([]line, 0, (n+c-1)/c+2)
		if layout.Header != nil {
			lines = append(lines, line{start: -1})
		}
		for i := 0; i < n; i += c {
			lines = append(lines, line{i, c})
		}
		if layout.Footer != nil {
			lines = append(lines, line{start: -2})
		}
		return lines
	}, slices.Equal[[]line])
	list := ui.List(rows, func(r line) int { return r.start }, func(r line, _ ui.ListRow) {
		switch r.start {
		case -1:
			layout.Header()
		case -2:
			layout.Footer()
		default:
			ui.Box().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(theme.CardGap), s.Columns(s.Repeat(r.cols, s.Fr(1)))).Children(func() {
				ui.For(func() []T {
					all := items()
					if r.start >= len(all) {
						return nil
					}
					return all[r.start:min(len(all), r.start+r.cols)]
				}, key, render)
			})
		}
	}).EstimatedRowHeight(max(80, layout.Estimate)).RowStyle(s.Of(s.Padding(0), s.Width(s.Fill))).Style(s.Width(s.Fill), s.Grow(1), s.Height(0), s.MinHeight(128), s.Padding(0, 0, 24), s.Gap(theme.CardGap))
	if layout.Scroll != nil {
		list.TrackScroll(layout.Scroll)
	}
}
