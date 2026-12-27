package app

import (
	"context"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The hover owns a silent player, separate from tabs, history and heartbeats.
func (a *App) homeCoverPreview(bvid string, cid int64) {
	hidden := ui.Current().WindowHidden()
	ui.Show(func() bool {
		return a.cfg.Get().Navigation.HomeCoverPreview && !hidden.Get()
	}, func() {
		ctx, cancel := context.WithCancel(a.session)
		ui.OnCleanup(cancel)
		clip := ui.NewSignal[ui.VideoEngine](nil)
		ui.OnCleanup(ui.Current().After(500*time.Millisecond, func() {
			a.loadCoverClip(ctx, bvid, cid, clip.Set)
		}))
		ui.DynamicOn(clip.Get, func(engine ui.VideoEngine) {
			if engine == nil {
				return
			}
			p := ui.NewEngineVideoPlayer(engine).SetMuted(true)
			ui.Video(p).Fit(ui.Cover).IgnoreInput(true).Label("封面预览").Style(theme.ContentFade(), s.Position(s.Absolute), s.Insets(0), s.Size(s.Fill))
			ui.Watch(func() bool { return p.Ended() || p.Err() != nil }, func(done, _ bool) {
				if done {
					clip.Set(nil)
					cancel()
				}
			})
		})
	})
}

func (a *App) loadCoverClip(ctx context.Context, bvid string, cid int64, show func(ui.VideoEngine)) {
	create := a.ctrl.PreviewFactory()
	if create == nil {
		return
	}
	client, post := a.bili, a.post
	a.finish(func() {
		stream, err := client.FetchPlayStream(ctx, bvid, cid, 16)
		if err != nil || ctx.Err() != nil || stream.VideoURL == "" {
			return
		}
		b, err := create()
		if err != nil {
			return
		}
		defer b.Close()
		src := player.MediaSource{PathOrURL: stream.VideoURL, Headers: stream.Headers}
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
