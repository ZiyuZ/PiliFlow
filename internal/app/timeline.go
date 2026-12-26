package app

import (
	"context"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/netimage"
)

// Each part owns its requests and results, including while its tab is warm.
type videoTimeline struct {
	ctx                           context.Context
	bvid                          string
	aid, cid                      int64
	requestedHeat, requestedShots bool
	retryHeat, retryShots         time.Time
	heat                          *ui.Signal[*bili.Heatmap]
	shots                         *ui.Signal[*bili.VideoShots]
}

func newVideoTimeline(ctx context.Context, bvid string, aid, cid int64) *videoTimeline {
	return &videoTimeline{ctx: ctx, bvid: bvid, aid: aid, cid: cid, heat: ui.NewSignal((*bili.Heatmap)(nil)), shots: ui.NewSignal((*bili.VideoShots)(nil))}
}

type timelineView struct {
	heat         ui.Reader[*bili.Heatmap]
	shots        ui.Reader[*bili.VideoShots]
	requestShots func()
}

func (a *App) bindTimeline(id tabs.TabID) *timelineView {
	current := ui.NewMemo(func() *videoTimeline {
		b := a.live.Get()
		if !b.isVOD() || b.id != id || a.bili == nil {
			return nil
		}
		if st := b.stream.Get(); st == nil || st.err != nil || b.vod.preview {
			return nil
		}
		return b.vod.timeline.Get()
	})
	enabled := ui.NewMemo(func() *videoTimeline {
		if a.cfg.Get().Player.TimelineHeat {
			return current.Get()
		}
		return nil
	})
	requestHeat := func(t *videoTimeline) {
		if t == nil || t.requestedHeat || time.Now().Before(t.retryHeat) {
			return
		}
		t.requestedHeat = true
		client := a.bili
		fetchPlayback(a, t.ctx, func(ctx context.Context) (*bili.Heatmap, error) {
			return client.FetchHeatmap(ctx, t.bvid, t.aid, t.cid)
		}, func(h *bili.Heatmap, err error) {
			if err != nil {
				t.requestedHeat = false
				t.retryHeat = time.Now().Add(15 * time.Second)
				return
			}
			t.heat.Set(h)
		})
	}
	ui.Watch(enabled.Get, func(t, _ *videoTimeline) { requestHeat(t) })
	return &timelineView{
		heat: ui.NewMemo(func() *bili.Heatmap {
			if t := enabled.Get(); t != nil {
				return t.heat.Get()
			}
			return nil
		}),
		shots: ui.NewMemo(func() *bili.VideoShots {
			if t := current.Get(); t != nil && a.cfg.Get().Player.TimelineShots {
				return t.shots.Get()
			}
			return nil
		}),
		requestShots: func() {
			requestHeat(enabled.Peek())
			t := current.Peek()
			if t == nil || t.requestedShots || !a.cfg.Peek().Player.TimelineShots || time.Now().Before(t.retryShots) {
				return
			}
			t.requestedShots = true
			client := a.bili
			fetchPlayback(a, t.ctx, func(ctx context.Context) (*bili.VideoShots, error) { return client.FetchVideoShots(ctx, t.bvid, t.cid) }, func(shots *bili.VideoShots, err error) {
				if err != nil {
					t.requestedShots = false
					t.retryShots = time.Now().Add(15 * time.Second)
					return
				}
				t.shots.Set(shots)
			})
		},
	}
}

func (v *timelineView) preview(position func() float64) {
	ui.DynamicOn(v.shots.Get, func(shots *bili.VideoShots) {
		if shots == nil {
			return
		}
		tile := ui.NewMemo(func() bili.VideoShot { return shots.At(position()) })
		// Changing the tile only translates the cached sheet inside a clipped box.
		ui.DynamicOn(func() string { return tile.Get().URL }, func(url string) {
			if url == "" {
				return
			}
			src := netimage.Load(url, netimage.Options{MaxSide: 2560})
			ui.Show(func() bool { return src.Get() != nil }, func() {
				scale := min(168/float32(shots.Width), 104/float32(shots.Height))
				w, h := float32(shots.Width)*scale, float32(shots.Height)*scale
				ui.Box().Label("画面预览").Style(s.Width(w), s.Height(h), s.Overflow(s.Clip), s.Radius(theme.RadiusSM)).Children(func() {
					ui.Image(src.Get).Fit(ui.FillBox).Style(s.Position(s.Absolute), s.Width(w*float32(shots.Columns)), s.Height(h*float32(shots.Rows)), s.Left(func() float32 { return -w * float32(tile.Get().X) }), s.Top(func() float32 { return -h * float32(tile.Get().Y) }))
				})
			})
		})
	})
}

func paintHeat(b *ui.Painter, r ui.Rect, mid float32, p theme.Palette, h *bili.Heatmap, duration float64) {
	if h == nil || duration <= 0 || r.W <= 0 {
		return
	}
	// Collapse each group to its peak, limiting draw calls on long videos.
	stride := max(1, (len(h.Values)+319)/320)
	x, y := r.X, mid-4
	for i := 0; i < len(h.Values); i += stride {
		var peak float64
		for _, value := range h.Values[i:min(len(h.Values), i+stride)] {
			peak = max(peak, value)
		}
		next := r.X + r.W*float32(min(1, float64(i+stride)*h.Step/duration))
		top := mid - 4 - 6*float32(peak)
		b.Line(x, y, next, top, 1.5, p.Accent.Alpha(.8))
		if next >= r.X+r.W {
			break
		}
		x, y = next, top
	}
}
