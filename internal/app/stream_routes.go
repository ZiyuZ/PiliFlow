package app

import (
	"net/url"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/egoist/mygo/ui"
)

// Published snapshots are immutable: preload and cover workers share them.
type slowHosts map[string]time.Time

func (a *App) avoidHost(raw string) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return
	}
	now := time.Now()
	next := slowHosts{u.Hostname(): now.Add(5 * time.Minute)}
	for host, until := range a.slowHosts {
		if now.Before(until) && host != u.Hostname() {
			next[host] = until
		}
	}
	a.slowHosts = next
}

func (slow slowHosts) pick(selected *string, urls []string) int {
	if len(slow) == 0 || len(urls) < 2 {
		return 0
	}
	now := time.Now()
	for i, raw := range urls {
		if u, err := url.Parse(raw); err == nil && !now.Before(slow[u.Hostname()]) {
			*selected = raw
			return i
		}
	}
	return 0
}

func (slow slowHosts) selectRoutes(src *player.MediaSource, s bili.PlayStream) (int, int) {
	return slow.pick(&src.PathOrURL, s.VideoURLs), slow.pick(&src.AudioURL, s.AudioURLs)
}

// mpv may keep downloading one DASH track while the other connection hangs.
// Allow one proactive switch per stream, without probing healthy routes.
func (a *App) watchSlowRoutes() {
	type wait struct {
		b   *playback
		st  *streamInfo
		pos time.Duration
	}
	ctx := ui.Current()
	pending := func() wait {
		b := a.live.Get()
		if !b.isVOD() || a.tabs.PlayingID.Get() != b.id {
			return wait{}
		}
		st := b.stream.Get()
		if st == nil || st.err != nil || b.vod.routeChosen || !a.ctrl.Waiting() {
			return wait{}
		}
		return wait{b, st, a.ctrl.Position.Get()}
	}
	ui.Watch(pending, func(w, _ wait) {
		if w.b == nil {
			return
		}
		delay := 7 * time.Second
		if a.ctrl.Status.Peek() == player.Loading {
			delay = 4 * time.Second
		}
		ui.OnCleanup(ctx.After(delay, func() {
			if pending() == w && w.b.ctx.Err() == nil && !w.b.recovering {
				a.retrySlowRoute(w.b, w.st)
			}
		}))
	})
}

func (a *App) retrySlowRoute(b *playback, st *streamInfo) {
	video, audio := b.videoIdx, b.audioIdx
	src := a.ctrl.Source.Peek()
	if audio == 0 && len(b.audioURLs) > 1 {
		a.avoidHost(src.AudioURL)
		audio = a.slowHosts.pick(&src.AudioURL, b.audioURLs)
	}
	d := a.ctrl.Diag.Peek()
	buffered := d.CacheDurationSec > 0 && d.CacheEndSec > a.ctrl.Position.Peek().Seconds()
	if video == 0 && len(b.videoURLs) > 1 && !(a.backgroundAudio() && src.AudioURL != "") && !(buffered && audio != b.audioIdx) {
		a.avoidHost(src.PathOrURL)
		video = a.slowHosts.pick(&src.PathOrURL, b.videoURLs)
	}
	if video != b.videoIdx || audio != b.audioIdx {
		a.toast("加载较慢，正在切换备用线路…")
		a.switchRoute(b, st, video, audio)
	}
}
