package app

import (
	"context"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The hover owns a silent player, separate from tabs, history and heartbeats.
func (a *App) coverPreview(v media.Video, dynamic bool, action *cardAction) func(*ui.Signal[float32]) {
	if a.bili == nil || v.IsLive && v.RoomID <= 0 || !v.IsLive && v.BVID == "" {
		return nil
	}
	return func(pointer *ui.Signal[float32]) {
		hidden := ui.Current().WindowHidden()
		ui.Show(func() bool {
			n := a.cfg.Get().Navigation
			enabled := n.HomeCoverPreview
			if v.IsLive {
				enabled = n.LivePreview
			} else if dynamic {
				enabled = n.DynamicPreview
			}
			return enabled && !hidden.Get() && (action == nil || action.background() == nil)
		}, func() {
			ctx, cancel := context.WithCancel(a.session)
			ui.OnCleanup(cancel)
			clip := ui.NewSignal[ui.VideoEngine](nil)
			ui.OnCleanup(ui.Current().After(500*time.Millisecond, func() {
				a.loadCoverClip(ctx, v, clip.Set)
			}))
			ui.DynamicOn(clip.Get, func(engine ui.VideoEngine) {
				if engine == nil {
					return
				}
				p := ui.NewEngineVideoPlayer(engine).SetMuted(true)
				ui.Video(p).Fit(ui.Cover).IgnoreInput(true).Label("封面预览").Style(
					s.Position(s.Absolute), s.Insets(0), s.Size(s.Fill),
					s.Opacity(0), s.When(p.Ready, s.Opacity(1)), ui.Animate(ui.Untrack(theme.TransitionCoverFeedback)),
				)
				done := func() { clip.Set(nil); cancel() }
				if v.IsLive {
					ui.OnCleanup(ui.Current().After(15*time.Second, done))
					return
				}
				playCoverSegments(p, pointer, action, done)
			})
		})
	}
}

// Follow the media clock so buffering never consumes a segment's playing time.
func playCoverSegments(p *ui.VideoPlayer, pointer *ui.Signal[float32], action *cardAction, done func()) {
	const length = 5 * time.Second
	const count = 3
	segment := 0
	var start time.Duration
	// A small dead zone ignores hand jitter. Seek only after motion settles.
	ctx := ui.Current()
	manual := ui.NewSignal(false)
	target := ui.NewSignal(time.Duration(-1))
	anchor := pointer.Peek()
	ui.Watch(pointer.Get, func(x, _ float32) {
		dur := ui.Untrack(p.Duration)
		if !ui.Untrack(p.Ready) || dur <= 0 || anchor < 0 {
			anchor = x
			return
		}
		if !manual.Peek() && x-anchor < .04 && anchor-x < .04 {
			return
		}
		at := min(time.Duration(float64(dur)*float64(x)), max(0, dur-time.Second))
		target.Set(at)
		manual.Set(true)
		ui.OnCleanup(ctx.After(120*time.Millisecond, func() {
			start = at
			p.Seek(at)
			target.Set(-1)
		}))
	})
	ui.Show(manual.Get, func() {
		at := func() time.Duration {
			if t := target.Get(); t >= 0 {
				return t
			}
			return p.Position()
		}
		action.previewTime = at
		ui.OnCleanup(func() { action.previewTime = nil })
		ui.Text(func() string { return stamp(at()) }).IgnoreInput(true).Style(theme.Micro, theme.Tabular, s.Position(s.Absolute), s.Left(10), s.Top(10), s.Padding(3, 6), s.Radius(theme.RadiusXS), s.TextColor(theme.OnDark.Text), s.Background(theme.OnDark.BadgeBg))
		ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Bottom(0), s.Left(0), s.Height(3), s.Background(s.Palette.Accent), s.Width(func() s.Length { return s.Percent(100 * min(1, float32(at())/float32(max(1, p.Duration())))) }))
	})
	type previewState struct {
		finished, manual, seeking bool
		pos, duration             time.Duration
	}
	ui.Watch(func() previewState {
		return previewState{p.Ended() || p.Err() != nil, manual.Get(), target.Get() >= 0, p.Position(), p.Duration()}
	}, func(state, _ previewState) {
		if state.finished {
			done()
			return
		}
		pos, duration := state.pos, state.duration
		if state.manual {
			if !state.seeking && pos >= start+length {
				done()
			}
			return
		}
		if duration <= count*length {
			// Play short videos through. Bound previews with unknown duration too.
			if pos >= count*length {
				done()
			}
			return
		}
		if pos < start+length {
			return
		}
		segment++
		if segment == count {
			done()
			return
		}
		start = duration / count * time.Duration(segment)
		p.Seek(start)
	})
}

func (a *App) loadCoverClip(ctx context.Context, v media.Video, show func(ui.VideoEngine)) {
	create := a.ctrl.PreviewFactory()
	if create == nil {
		return
	}
	client, post, routes := a.videoClient(), a.post, a.routes()
	a.finish(func() {
		var src player.MediaSource
		if v.IsLive {
			st, err := client.FetchLivePlayStream(ctx, v.RoomID, 80)
			if err != nil || len(st.URLs) == 0 {
				return
			}
			src = player.MediaSource{Kind: player.KindLive, PathOrURL: st.URLs[0], Headers: st.Headers}
		} else {
			if v.CID <= 0 {
				detail, err := client.detail(ctx, v.BVID)
				if err != nil || detail.CID <= 0 || detail.NoTrial {
					return
				}
				v.CID = detail.CID
			}
			stream, err := client.FetchCoverPreview(ctx, v.BVID, v.CID)
			if err != nil || stream.VideoURL == "" {
				return
			}
			src = player.MediaSource{PathOrURL: stream.VideoURL, Headers: stream.Headers}
			routes.pick(&src.PathOrURL, stream.VideoURLs, routes.video)
		}
		if ctx.Err() != nil {
			return
		}
		b, err := create()
		if err != nil {
			return
		}
		defer b.Close()

		if ctx.Err() != nil || b.Load(src) != nil {
			return
		}
		post(func() {
			if ctx.Err() == nil {
				show(b.Engine())
			}
		})
		// Also release if the window exits before the callback runs.
		<-ctx.Done()
	})
}
