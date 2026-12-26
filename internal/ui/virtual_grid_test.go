package ui

import (
	"fmt"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestFeedEdgeFollowsScroll(t *testing.T) {
	scroll := ui.NewScrollState()
	v := ui.NewTester(func() {
		TrackFeed(ui.ScrollView(), scroll).Style(s.Size(s.Fill), s.Background(s.Hex("#ffffff"))).Children(func() {
			ui.Box().Style(s.Width(s.Fill), s.Height(900), s.NoShrink(true))
		})
	}, 320, 180)
	defer v.Close()
	sample := func(y float32) (uint32, uint32) {
		scroll.ScrollTo(0, y)
		v.Advance(time.Second)
		img := v.Image()
		edge, _, _, _ := img.At(100, 2).RGBA()
		body, _, _, _ := img.At(100, 16).RGBA()
		return edge, body
	}
	start, body := sample(0)
	mid, _ := sample(8)
	full, below := sample(60)
	back, _ := sample(0)
	if start != body || !(start > mid && mid > full) || below != body || back != start {
		t.Fatalf("feed edge at top, partial, full, reset: %d %d %d %d, body: %d -> %d", start, mid, full, back, body, below)
	}
}

func TestVirtualGridWindow(t *testing.T) {
	scroll := ui.NewScrollState()
	items := ui.NewSignalFunc([]int(nil), nil)
	cols := ui.NewSignal(3)
	mounted := 0
	builds := 0
	v := ui.NewTester(func() {
		ui.Column().Style(s.Size(s.Fill)).Children(func() {
			VirtualGrid(GridLayout{Scroll: scroll, Estimate: 96}, cols.Get, items.Get, func(i int) int { return i }, func(i int) {
				mounted++
				builds++
				ui.OnCleanup(func() { mounted-- })
				ui.Text(fmt.Sprint(i)).Style(s.Height(80))
			})
		})
	}, 900, 480)
	defer v.Close()
	all := make([]int, 1220)
	for i := range all {
		all[i] = i
	}
	items.Set(all[:1200])
	v.Advance(time.Second)
	initial := builds
	items.Set(all)
	v.Advance(time.Second)
	if mounted < 3 || mounted >= 100 || builds != initial || scroll.MaxY() < 20000 {
		t.Fatal("virtualization or append", mounted, builds, initial, scroll.MaxY())
	}
	scroll.ScrollTo(0, 2000)
	v.Advance(time.Second)
	if builds == initial || mounted > 100 {
		t.Fatal("scroll", mounted, builds)
	}
	cols.Set(2)
	v.Advance(time.Second)
	if scroll.Y() == 0 || scroll.MaxY() < 40000 {
		t.Fatal("resize", scroll.Y(), scroll.MaxY())
	}
	items.Set(all[:2])
	v.Advance(time.Second)
	if mounted != 2 || scroll.Y() != 0 {
		t.Fatal("filter", mounted, scroll.Y())
	}
}
