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
	AnimateMoves   bool
	Scroll         *ui.ScrollState
	Header, Footer func()
	Estimate       float32
	// Content limits the inner rows only. The list owns the full scroll viewport.
	Content s.Attr
	// WatchFill observes the first unoccupied cell in the filtered grid.
	// Its row may be mounted ahead of the viewport by the virtual list.
	WatchFill func(visible func() bool, count func() int)
}

// TrackFeed shades only the scrolled edge. Drawing on the viewport leaves
// scrollbars, header controls and the first visible card's hit area intact.
func TrackFeed(view ui.Element, scroll *ui.ScrollState) ui.Element {
	var strength float32
	ui.Effect(func() {
		next := min(1, max(0, scroll.Y()/16))
		if next != strength {
			strength = next
			view.Repaint()
		}
	})
	return view.TrackScroll(scroll).DrawOver(func(p *ui.Painter, r ui.Rect) {
		if strength == 0 {
			return
		}
		alpha := float32(.085)
		if p.Theme().Dark {
			alpha = .25
		}
		edge := r
		edge.H = min(r.H, 9)
		shadow := s.RGBA(8, 14, 28, alpha*strength)
		p.FillGradient(edge, ui.LinearGradient{Angle: 180, From: shadow, To: shadow.Alpha(0)}, 0)
		edge.H = 1
		p.Fill(edge, p.Theme().Border.Alpha(.07*strength), 0)
	})
}

func VirtualGrid[T comparable, K comparable](layout GridLayout, columns func() int, items func() []T, key func(T) K, render func(T)) {
	type line struct {
		start, cols int
		fill        bool
	}
	cols := ui.NewMemo(func() int { return max(1, columns()) })
	rows := ui.NewMemoFunc(func() []line {
		n, c := len(items()), cols.Get()
		lines := make([]line, 0, (n+c-1)/c+2)
		if layout.Header != nil {
			lines = append(lines, line{start: -1})
		}
		for i := 0; i < n; i += c {
			lines = append(lines, line{start: i, cols: c})
		}
		if layout.Footer != nil {
			lines = append(lines, line{start: -2})
			if layout.WatchFill != nil {
				// An incomplete row has room beside its last card. Otherwise
				// the footer occupies the space where another row would start.
				i := len(lines) - 1
				if n%c != 0 {
					i--
				}
				lines[i].fill = true
			}
		}
		return lines
	}, slices.Equal[[]line])
	renderLine := func(r line) {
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
				}, key, func(value T) {
					if !layout.AnimateMoves || theme.ReduceMotion.Peek() {
						render(value)
						return
					}
					motion := ui.Untrack(theme.TransitionTabOpen)
					motion.Position = motion.Pose
					ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), ui.Animate(motion)).Children(func() { render(value) })
				})
			})
		}
	}
	list := ui.List(rows, func(r line) int { return r.start }, func(r line, _ ui.ListRow) {
		row := ui.Column().Style(s.Width(s.Fill), layout.Content).Children(func() { renderLine(r) })
		if r.fill {
			shown := row.InView(ui.InViewOptions{})
			layout.WatchFill(shown.Get, func() int { return len(items()) })
		}
	}).EstimatedRowHeight(max(80, layout.Estimate)).RowStyle(s.Of(s.Padding(0), s.Width(s.Fill), s.Direction(s.Vertical), s.Align(s.Center))).Style(s.Width(s.Fill), s.Grow(1), s.Height(0), s.MinHeight(128), s.Padding(0, 0, 24), s.Gap(theme.CardGap))
	list.Style(theme.ContentFade())
	if layout.Scroll != nil {
		TrackFeed(list.Element, layout.Scroll)
	}
}
