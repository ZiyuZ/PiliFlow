package app

import (
	"net/url"
	"slices"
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

// Remember mirror positions, never signed URLs or hosts from another video.
type routePreference struct{ video, audio int }

type routePolicy struct {
	routePreference
	slow slowHosts
}

func (a *App) routes() routePolicy {
	pref := a.workingRoutes
	switch a.cfg.Peek().Player.PreferredRoute {
	case "main":
		pref = routePreference{}
	case "backup":
		pref = routePreference{1, 1}
	case "backup2":
		pref = routePreference{2, 2}
	}
	return routePolicy{pref, a.slowHosts}
}

func (r routePolicy) pick(selected *string, urls []string, preferred int) int {
	if len(urls) < 2 {
		return 0
	}
	preferred = min(preferred, len(urls)-1)
	now := time.Now()
	for offset := range urls {
		i := (preferred + offset) % len(urls)
		if u, err := url.Parse(urls[i]); err == nil && !now.Before(r.slow[u.Hostname()]) {
			*selected = urls[i]
			return i
		}
	}
	*selected = urls[preferred]
	return preferred
}

func (r routePolicy) selectRoutes(src *player.MediaSource, s bili.PlayStream) (int, int) {
	return r.pick(&src.PathOrURL, s.VideoURLs, r.video), r.pick(&src.AudioURL, s.AudioURLs, r.audio)
}

// A stream can start on any mirror. Try each remaining mirror once,
// including the primary when the selected backup fails.
type routeAttempts struct {
	failed  []int
	pending bool
}

func (t *routeAttempts) next(urls []string, current int) int {
	for offset := 1; offset < len(urls); offset++ {
		i := (current + offset) % len(urls)
		if !slices.Contains(t.failed, i) {
			t.failed = append(t.failed, current)
			t.pending = true
			return i
		}
	}
	return current
}

func (a *App) rememberRoutes(b *playback) {
	if !b.isVOD() || a.tabs.PlayingID.Peek() != b.id || a.cfg.Peek().Player.PreferredRoute != "auto" {
		return
	}
	before := a.workingRoutes
	if b.videoAttempts.pending && !(a.backgroundAudio() && len(b.audioURLs) > 0) {
		a.workingRoutes.video = b.videoIdx
		b.videoAttempts.pending = false
	}
	if b.audioAttempts.pending {
		a.workingRoutes.audio = b.audioIdx
		b.audioAttempts.pending = false
	}
	if before != a.workingRoutes && a.scheduleSessionSave != nil {
		a.scheduleSessionSave()
	}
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
	audio = b.audioAttempts.next(b.audioURLs, audio)
	if audio != b.audioIdx {
		a.avoidHost(src.AudioURL)
	}
	d := a.ctrl.Diag.Peek()
	buffered := d.CacheDurationSec > 0 && d.CacheEndSec > a.ctrl.Position.Peek().Seconds()
	if !(a.backgroundAudio() && src.AudioURL != "") && !(buffered && audio != b.audioIdx) {
		video = b.videoAttempts.next(b.videoURLs, video)
		if video != b.videoIdx {
			a.avoidHost(src.PathOrURL)
		}
	}
	if video != b.videoIdx || audio != b.audioIdx {
		a.toast("加载较慢，正在切换播放线路…")
		a.switchRoute(b, st, video, audio)
	}
}
