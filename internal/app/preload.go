package app

import (
	"context"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/mediacache"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo/ui"
)

type nextLoad struct {
	vodSnapshot
	session   context.Context
	restart   bool
	candidate nextVideo
	video     media.Video
	source    player.MediaSource
	sourceCID int64
	media     *player.Prepared
}

// Background and countdown preloads share only the resolved part. Keep the
// temporary player, session, queue candidate and tab position out of the cache.
type prefetchedPart struct {
	vodSnapshot
	part               int
	episode, sourceCID int64
}

func (r *nextLoad) prefetched(p store.PlayerConfig) *prefetchedPart {
	m := r.vodSnapshot
	m.qn, m.codec, m.reused = p.PreferredQuality, p.PreferredCodec, true
	return &prefetchedPart{m, r.video.PartIndex, r.video.EpisodeID, r.sourceCID}
}

func localSource(id string, v media.Video) player.MediaSource {
	return player.MediaSource{ID: id, Title: v.Title, Author: v.Author, PathOrURL: v.LocalPath, AspectRatio: 16.0 / 9, Duration: seconds(v.DurationSec), StartAt: seconds(v.PositionSec)}
}

func initialPart(v media.Video, d *bili.VideoDetail) int {
	for i, page := range d.Pages {
		if page.CID == v.CID {
			return i
		}
	}
	return v.PartIndex
}

func videoPart(v media.Video, d *bili.VideoDetail, part int) (int, int64, int) {
	cid, duration := d.CID, d.DurationSec
	if cid == 0 {
		cid = v.CID
	}
	if len(d.Pages) > 0 {
		if part < 0 || part >= len(d.Pages) {
			part = 0
		}
		page := d.Pages[part]
		cid = page.CID
		if page.DurationSec > 0 {
			duration = page.DurationSec
		}
	}
	return part, cid, duration
}

// Playback and the read-only drawer must resolve the same metadata and part.
func applyVideoPart(v *media.Video, d *bili.VideoDetail, part int, cid int64, duration int) {
	v.ChargingExclusive = d.ChargingExclusive
	v.AuthorMID = d.AuthorMID
	if d.BVID != "" {
		v.BVID = d.BVID
	}
	v.AID, v.CID, v.PartIndex = d.AID, cid, part
	v.Title, v.Author, v.CoverURL = d.Title, d.Author, d.CoverURL
	v.DurationSec = float64(duration)
}

func (a *App) preloadTarget(id tabs.TabID, n nextVideo) (tabs.TabID, media.Video, bool) {
	v := n.video
	tab := n.tab
	if tab == "" && id != a.continuousTab {
		for _, existing := range a.tabs.Tabs.Peek() {
			if !existing.Sequence && existing.Video != nil && v.Matches(existing.Video.Identity) {
				tab = existing.ID
				v = *existing.Video
				break
			}
		}
	}
	restart := id != a.continuousTab && (a.playIntent[tab] == finished || n.tab == "" && queueIndex(a.queue.Peek(), v.ID) >= 0)
	if restart {
		v.PositionSec = 0
	}
	return tab, v, restart
}

func (a *App) preloadNext(id tabs.TabID, n nextVideo, counting func() bool) <-chan *nextLoad {
	tab, v, restart := a.preloadTarget(id, n)
	prefs := a.cfg.Peek().Player
	if prefs.VideoPreload == "off" || v.IsLive || v.ID == a.video(id).ID || v.LocalPath == "" && (a.bili == nil || !v.IsOnlineVideo()) {
		return nil
	}
	if tab != "" && a.ctrl.HasWarmSlot(string(tab)) {
		return nil
	}
	build := a.ctrl.Preloader()
	if build == nil {
		return nil
	}
	parent := a.session
	if v.LocalPath != "" {
		parent = a.lifetime
	}
	ctx, cancel := context.WithCancel(parent)
	ui.OnCleanup(cancel)
	// A press stops the countdown before the play button receives its click.
	// Keep the prepared player briefly for that click.
	ui.Watch(counting, func(on, _ bool) {
		if !on {
			ui.OnCleanup(ui.Current().After(time.Second, cancel))
		}
	})
	client, signed := a.videoClient(), a.auth.Peek().IsSignedIn()
	saved, _ := a.savedPlayback(tab, v)
	var buffer *mediacache.Video
	if v.LocalPath == "" {
		buffer = a.media.entry(tab, v.ID).buffer
	}
	routes := a.routes()
	ready := make(chan *nextLoad)
	a.finish(func() {
		load := &nextLoad{candidate: n, video: v, restart: restart, session: parent, vodSnapshot: saved}
		if v.LocalPath != "" {
			load.source = localSource("", v)
		} else if !load.resolve(ctx, client, prefs, signed) {
			return
		}
		if ctx.Err() != nil {
			return
		}
		if v.LocalPath == "" {
			routes.selectRoutes(&load.source, load.stream)
			if cacheable(load.source) {
				// A skipped countdown can be the first load of this video.
				// Retain its data even when the temporary decoder is discarded.
				if !saved.reused && saved.cid == 0 {
					data := load.prefetched(prefs)
					a.post(func() {
						e := a.media.entries[v.ID]
						if ctx.Err() == nil && e != nil && e.buffer == buffer {
							e.ahead = data
						}
					})
				}
				load.source.Buffer = buffer
			}
		}
		load.media = build(load.source)
		if load.media == nil {
			return
		}
		// The unbuffered handoff keeps exactly one owner, even when the view
		// disappears before the UI has had a chance to consume the result.
		wake := load.media.Wake()
		for {
			select {
			case <-ctx.Done():
				load.media.Close()
				return
			case ready <- load:
				return
			case <-wake:
				load.media.Frame()
				if load.media.Ready() || load.media.Failed() {
					wake = nil
				}
			}
		}
	})
	return ready
}

func (r *nextLoad) resolve(ctx context.Context, client videoClient, p store.PlayerConfig, signed bool) bool {
	v := r.video
	bvid, cid, duration := v.OnlineID(), v.CID, int(v.DurationSec)
	var err error
	if v.IsPGC {
		if r.season.current.BVID == "" {
			r.season, err = fetchSeasonData(ctx, client, v, signed, !p.Incognito)
			if err != nil {
				return false
			}
		}
		r.detail = *r.season.detail()
		v = r.season.current
		bvid, cid, duration = v.BVID, v.CID, int(v.DurationSec)
	} else {
		if r.detail.BVID == "" {
			r.detail, err = client.detail(ctx, bvid)
		}
		if err != nil || r.detail.RequiresCharge {
			return false
		}
		_, cid, duration = videoPart(v, &r.detail, initialPart(v, &r.detail))
		v.Title, v.Author = r.detail.Title, r.detail.Author
	}
	if cid <= 0 || bvid == "" {
		return false
	}
	r.sourceCID = cid
	var info chan *bili.PlayerInfo
	if r.info == nil {
		info = make(chan *bili.PlayerInfo, 1)
		go func() {
			i, err := client.playerInfo(ctx, bvid, cid)
			if err != nil {
				info <- nil
				return
			}
			info <- &i
		}()
	}
	if !r.reused {
		if v.IsPGC {
			r.stream, err = client.FetchPGCStream(ctx, v.EpisodeID, cid, bvid, p.PreferredQuality, p.PreferredCodec)
		} else {
			r.stream, err = client.FetchPlayStreamWithPrefs(ctx, bvid, cid, p.PreferredQuality, p.PreferredCodec)
		}
	}
	if err != nil || r.stream.Preview {
		return false
	}
	if info != nil {
		select {
		case <-ctx.Done():
			return false
		case r.info = <-info:
		case <-time.After(120 * time.Millisecond):
		}
	}
	start := seconds(r.video.PositionSec)
	// A restored tab already has the local position for this part.
	if r.cid == 0 && !r.restart && !p.Incognito && p.AutoResume && r.info != nil {
		i := *r.info
		if progress := r.season.info.Status.Progress; v.IsPGC && progress.EpisodeID == v.EpisodeID && i.LastPlayTimeMS <= 0 {
			i.LastPlayCID, i.LastPlayTimeMS = cid, int64(progress.Time)*1000
		}
		if at := cloudResume(i, cid, r.video.PositionSec, duration); at > 0 {
			start = at
		}
	}
	r.stream.SelectAudio(p.PreferredAudio)
	r.source = streamSource("", v.Title, v.Author, duration, start, r.stream)
	return true
}

func streamSource(id, title, author string, duration int, start time.Duration, s bili.PlayStream) player.MediaSource {
	ratio := float32(16.0 / 9)
	if s.Width > 0 && s.Height > 0 {
		ratio = float32(s.Width) / float32(s.Height)
	}
	length := seconds(float64(duration))
	if s.Preview {
		// Unknown clip lengths stay unset until the player reads the stream.
		length = s.MediaDuration
	}
	return player.MediaSource{ID: id, Title: title, Author: author, PathOrURL: s.VideoURL, AudioURL: s.AudioURL, Headers: s.Headers, Duration: length, StartAt: start, AspectRatio: ratio}
}

func (a *App) useNextLoad(id tabs.TabID, v media.Video) bool {
	r := a.nextLoad
	if r == nil || r.session.Err() != nil || r.media == nil || r.media.Failed() {
		return false
	}
	if r.video.ID != v.ID || r.video.CID != v.CID || r.video.PartIndex != v.PartIndex || r.video.PositionSec != v.PositionSec || r.video.LocalPath != v.LocalPath {
		return false
	}
	if v.LocalPath != "" {
		return a.playPreloaded(id, localSource(string(id), v), r) == nil
	}
	a.beginResolvedVOD(id, v, nil, r)
	return true
}

func (a *App) playPreloaded(id tabs.TabID, src player.MediaSource, r *nextLoad) error {
	a.ctrl.SetAudioOnly(a.backgroundAudio())
	if !a.ctrl.PlayPrepared(src, r.media) {
		return a.loadMedia(id, src)
	}
	r.media = nil
	a.playbackStarted()
	return nil
}
