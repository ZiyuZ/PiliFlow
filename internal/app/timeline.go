package app

import (
	"context"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/danmaku"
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
	community                     *ui.Signal[[]danmaku.AirdropPoint]
	undoSkip                      *ui.Signal[*skipUndo]
}

func newVideoTimeline(ctx context.Context, bvid string, aid, cid int64) *videoTimeline {
	return &videoTimeline{
		ctx: ctx, bvid: bvid, aid: aid, cid: cid,
		heat: ui.NewSignal((*bili.Heatmap)(nil)), shots: ui.NewSignal((*bili.VideoShots)(nil)),
		community: ui.NewSignalFunc([]danmaku.AirdropPoint(nil), nil), undoSkip: ui.NewSignal((*skipUndo)(nil)),
	}
}

type timelineView struct {
	heat         ui.Reader[*bili.Heatmap]
	shots        ui.Reader[*bili.VideoShots]
	requestShots func()
}

func (a *App) currentTimeline(id tabs.TabID) *videoTimeline {
	b := a.live.Get()
	if !b.isVOD() || b.id != id || a.bili == nil {
		return nil
	}
	if st := b.stream.Get(); st == nil || st.err != nil || b.vod.preview {
		return nil
	}
	return b.vod.timeline.Get()
}

const heatExtraHeight = 12

func hasHeat(h *bili.Heatmap, duration time.Duration) bool {
	return h != nil && len(h.Values) > 1 && h.Step > 0 && duration > 0
}

// Keep the same clearance above the controls when the heat curve appears.
func (a *App) aboveControls(id tabs.TabID, bottom float32) func() float32 {
	return func() float32 {
		if a.cfg.Get().Player.TimelineHeat {
			if t := a.currentTimeline(id); t != nil && hasHeat(t.heat.Get(), a.ctrl.Duration.Get()) {
				return bottom + heatExtraHeight
			}
		}
		return bottom
	}
}

func (a *App) bindTimeline(id tabs.TabID) *timelineView {
	current := ui.NewMemo(func() *videoTimeline { return a.currentTimeline(id) })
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

func paintHeat(b *ui.Painter, path *ui.Path, r ui.Rect, mid float32, p theme.Palette, h *bili.Heatmap, duration time.Duration) {
	if !hasHeat(h, duration) || r.W <= 0 {
		return
	}
	// Keep local peaks at the resolution of the track. Use the time of each
	// bin's center, including a partial last bin at the end of the video.
	seconds := duration.Seconds()
	bins := max(1, int(r.W/4))
	stride := max(1, (len(h.Values)+bins-1)/bins)
	base, right := mid-6, r.X+r.W
	x, y := r.X, base
	path.Reset().MoveTo(x, y)
	for i := 0; i < len(h.Values); i += stride {
		start := float64(i) * h.Step
		if start >= seconds {
			break
		}
		j := min(len(h.Values), i+stride)
		end := min(seconds, float64(j)*h.Step)
		var peak float64
		for k := i; k < j && float64(k)*h.Step < seconds; k++ {
			peak = max(peak, h.Values[k])
		}
		nx := r.X + r.W*float32((start+end)/(2*seconds))
		ny := base - 11*float32(peak)
		// The midpoint joins give both sides the same tangent. A single
		// stroke avoids seams from compositing many translucent segments.
		path.QuadTo(x, y, (x+nx)/2, (y+ny)/2)
		x, y = nx, ny
	}
	endX := r.X + r.W*float32(min(1, float64(len(h.Values))*h.Step/seconds))
	path.QuadTo(x, y, (x+endX)/2, (y+base)/2).QuadTo(endX, base, right, base)
	b.StrokePath(path, 1.5, p.Accent.Alpha(.88))
	path.LineTo(right, mid-3).LineTo(r.X, mid-3).Close()
	b.FillPathGradient(path, ui.LinearGradient{Angle: 180, From: p.Accent.Alpha(.22), To: p.Accent.Alpha(0)})
}
