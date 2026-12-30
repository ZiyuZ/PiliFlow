package app

import (
	"context"
	"errors"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/filter"
	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
)

type result[T any] struct {
	items []T
	err   error
}
type streamInfo struct {
	options []bili.QualityOption
	label   string
	err     error
}
type commentList struct {
	target commentTarget
	result[bili.Comment]
	order, total int
	next         bili.CommentCursor
	loading      bool
}

func (a *App) endPlayback() {
	if b := a.live.Peek(); b != nil {
		a.heartbeat(b, true)
		b.cancel()
		a.live.Set(nil)
	}
}

// Context identity also guards callbacks already queued on the UI thread.
func fetchPlayback[T any](a *App, ctx context.Context, fetch func(context.Context) (T, error), apply func(T, error)) {
	go func() {
		value, err := fetch(ctx)
		if ctx.Err() == nil {
			a.post(func() {
				if ctx.Err() == nil {
					apply(value, err)
				}
			})
		}
	}()
}

func (a *App) reloadActive() {
	if a.bili == nil {
		return
	}
	id := a.tabs.ActiveID.Peek()
	if id == tabs.BrowseTabID {
		a.refreshBrowse(a.tabs.BrowseSec.Peek())
		return
	}
	v := a.video(id)
	if v.IsOnlineVideo() {
		a.invalidateVideo(v)
		if data := a.tabData[id]; data != nil {
			discussion := data.commentState

			if !data.relatedLoading {
				data.related.Set(nil)
			}
			if list := discussion.comments.Peek(); list != nil && !discussion.commentsBusy() && discussion.replying.Peek() == nil {
				a.loadComments(discussion, commentList{order: list.order})
			}
		}
	}
	if page := a.reading.Peek(); page != nil && page.id == id {
		a.dropWarm(id)
		a.readVideo(id, v)
		return
	}
	if a.coldID == id {
		return
	}
	if !v.IsLive && !v.IsOnlineVideo() {
		return
	}
	if !v.IsLive {
		a.toast("正在重新加载视频…")
	}
	if b := a.live.Peek(); b != nil && b.id == id && b.stream.Peek() != nil && errors.Is(b.stream.Peek().err, player.ErrEngineUnavailable) {
		a.activate(id)
		return
	}
	position := a.ctrl.Position.Peek().Seconds()
	a.rememberEnd(id)
	if a.tabs.PlayingID.Peek() != id {
		a.dropWarm(id)
		a.activate(id)
		return
	}
	a.ctrl.ActivateSlot(string(id), a.audioMode.Peek())
	if a.prepareColdSlot(id) {
		return
	}
	if v.IsLive {
		a.startLivePlayback(id, v)
		return
	}
	b := a.live.Peek()
	v.PositionSec = position
	if b.isVOD() && b.id == id && b.isPreview() && a.playIntent[id] == finished {
		a.playIntent[id] = resumeOnReturn
	}
	if !b.isVOD() || b.id != id || b.vod.detail.Peek() == nil || b.vod.detail.Peek().RequiresCharge || b.isPreview() {
		a.startPlayback(id, v)
		return
	}
	if !v.IsPGC {
		a.loadRelated(b, v.OnlineID())
	}
	b.recovering = false
	a.loadPart(b, v.PartIndex, v.PositionSec, b.qn)
}

func (a *App) startPlayback(id tabs.TabID, v media.Video) {
	a.beginVOD(id, v, nil)
}

type streamResult struct {
	stream bili.PlayStream
	err    error
}
type streamPrefetch struct {
	next   *nextLoad
	cid    int64
	qn     int
	codec  string
	done   chan streamResult
	cancel context.CancelFunc
}

func (a *App) beginVOD(id tabs.TabID, v media.Video, ready <-chan struct{}) {
	a.beginResolvedVOD(id, v, ready, nil)
}

func (a *App) beginResolvedVOD(id tabs.TabID, v media.Video, ready <-chan struct{}, next *nextLoad) {
	a.endPlayback()
	a.ctrl.Stop()
	b := a.reading.Peek()
	if b.isVOD() && b.id == id && b.vod.detail.Peek() != nil {
		a.reading.Set(nil)
	} else {
		b = a.newVideoPlayback(id)
	}
	ctx := b.ctx
	b.vod.ready = ready
	if next == nil {
		if saved, ok := a.savedPlayback(id, v); ok {
			next = &nextLoad{vodSnapshot: saved}
		} else if d := b.vod.detail.Peek(); d != nil {
			next = &nextLoad{vodSnapshot: vodSnapshot{detail: *d}}
			if b.vod.season != nil {
				next.season = b.vod.season.seasonData
			}
		}
	}
	b.vod.skipCloudResume = next != nil && (next.restart || next.cid != 0)
	a.live.Set(b)
	if v.IsPGC {
		if next != nil {
			a.applySeason(b, v, next.season, &streamPrefetch{next: next})
			return
		}
		a.startSeason(b, v)
		return
	}
	client, bvid := a.videoClient(), v.OnlineID()
	var pre *streamPrefetch
	if next != nil {
		pre = &streamPrefetch{next: next}
	} else if v.CID > 0 && v.PartIndex == 0 {
		p := a.cfg.Peek().Player
		request, stop := context.WithCancel(ctx)
		pre = &streamPrefetch{cid: v.CID, qn: p.PreferredQuality, codec: p.PreferredCodec, done: make(chan streamResult, 1), cancel: stop}
		go func() {
			s, err := client.FetchPlayStreamWithPrefs(request, bvid, v.CID, pre.qn, pre.codec)
			pre.done <- streamResult{s, err}
		}()
	}
	applyDetail := func(d bili.VideoDetail, err error) {
		if err != nil {
			if pre != nil && pre.cancel != nil {
				pre.cancel()
			}
			b.stream.Set(&streamInfo{err: err})
			return
		}
		loaded := b.vod.detail.Peek() != nil
		a.social.author(d.AuthorMID).remember(d.Author, d.AuthorFace, false)
		b.vod.detail.Set(&d)
		if !loaded {
			a.fetchRelations(b)
		}
		part := initialPart(v, &d)
		a.loadPartWithPrefetch(b, part, v.PositionSec, 0, pre)
		if next != nil && next.tags != nil {
			b.vod.tags.Set(next.tags)
		} else {
			fetchPlayback(a, ctx, func(ctx context.Context) ([]string, error) {
				return client.tags.get(ctx, bvid, func(ctx context.Context) ([]string, error) { return client.FetchVideoTags(ctx, bvid) })
			}, func(tags []string, err error) {
				if err == nil && b.vod.detail.Peek() == &d && a.video(id).OnlineID() == bvid {
					b.vod.tags.Set(tags)
				}
			})
		}
		b.vod.oid = d.AID
		b.vod.upMID = d.AuthorMID
		a.openVideoComments(b)
	}
	if next != nil {
		applyDetail(next.detail, nil)
	} else {
		fetchPlayback(a, ctx, func(ctx context.Context) (bili.VideoDetail, error) { return client.detail(ctx, bvid) }, applyDetail)
	}
	if r := b.vod.related.Peek(); r == nil || r.err != nil {
		a.loadRelated(b, bvid)
	}
}

func (a *App) loadRelated(b *playback, bvid string) {
	if b.vod.relatedLoading {
		return
	}
	b.vod.relatedLoading = true
	client := a.videoClient()
	b.vod.related.Set(nil)
	fetchPlayback(a, b.vod.tabCtx, func(ctx context.Context) ([]bili.VideoItem, error) {
		return client.related.get(ctx, bvid, func(ctx context.Context) ([]bili.VideoItem, error) { return client.RelatedVideos(ctx, bvid) })
	}, func(items []bili.VideoItem, err error) {
		b.vod.relatedLoading = false
		b.vod.related.Set(&result[bili.VideoItem]{items, err})
	})
}

func seconds(n float64) time.Duration { return time.Duration(n * float64(time.Second)) }

func (a *App) loadPart(b *playback, part int, pos float64, qn int) {
	a.loadPartWithPrefetch(b, part, pos, qn, nil)
}

func (a *App) loadPartWithPrefetch(b *playback, part int, pos float64, qn int, pre *streamPrefetch) {
	if !b.isVOD() || b.ctx.Err() != nil || b.vod.detail.Peek() == nil {
		return
	}
	d := b.vod.detail.Peek()
	v := a.video(b.id)
	jump, linked := a.linkJump[b.id]
	if linked {
		delete(a.linkJump, b.id)
		part = max(0, jump.Part-1)
		pos = float64(jump.Seconds)
	}
	part, cid, duration := videoPart(v, d, part)
	if d.RequiresCharge && b.vod.dmCID != cid {
		pos = 0
	} else if linked && duration > 0 {
		pos = min(pos, float64(duration))
	}
	var next *nextLoad
	if pre != nil && pre.next != nil {
		next = pre.next
		if next.cid != 0 && next.cid != cid || next.sourceCID > 0 && next.sourceCID != cid {
			next = nil
		}
		pre = nil
	}
	bvid := v.OnlineID()
	if v.CID != 0 && v.CID != cid {
		a.rememberPosition()
	}
	a.heartbeat(b, true)
	if b.cancelStream != nil {
		b.cancelStream()
	}
	ctx, cancel := context.WithCancel(b.ctx)
	b.cancelStream = cancel
	if !b.recovering || b.vod.dmCID != cid {
		b.refreshed = false
		b.stepDowns = 0
	}
	b.recovering = false
	b.videoIdx, b.audioIdx = 0, 0
	b.videoAttempts, b.audioAttempts = routeAttempts{}, routeAttempts{}
	b.vod.routeChosen = false
	b.qn = qn
	b.stream.Set(nil)
	b.vod.preview = false
	a.ctrl.Stop()
	a.startedTab = ""
	a.tabs.UpdateVideo(b.id, func(t *media.Video) {
		applyVideoPart(t, d, part, cid, duration)
		t.PositionSec = pos
	})
	a.refreshOpened(a.video(b.id), v.ID, false)
	if d.NoTrial {
		if pre != nil && pre.cancel != nil {
			pre.cancel()
		}
		b.stream.Set(&streamInfo{err: bili.ErrNoPlayableStream})
		return
	}
	client := a.videoClient()
	prefs := a.cfg.Peek().Player
	if qn == 0 {
		qn = prefs.PreferredQuality
	}
	b.vod.resumePromptSec.Set(0)
	changed := b.vod.dmCID != cid || b.vod.dmCtx == nil
	if changed && b.vod.dmCtx != nil {
		b.vod.skipCloudResume = false
	}
	if linked {
		b.vod.skipCloudResume = true
	}
	if changed {
		b.vod.entryProgress = a.parts[cid]
		a.selectSubtitle(b, bili.SubtitleTrack{})
		b.vod.infoLoaded = false
		b.vod.subtitles.Set(nil)
		a.chapterLoop.Set(-1)
		b.vod.chapters.Set(nil)
	}
	var resume, startedAt time.Duration
	canResume := func() bool {
		return resume > 0 && !b.vod.skipCloudResume && !prefs.Incognito && !a.cfg.Peek().Player.Incognito
	}
	// Use an already-known checkpoint for the first read, including danmaku.
	startPosition := func() time.Duration {
		if next != nil && next.media != nil {
			return next.source.StartAt
		}
		if canResume() && a.cfg.Peek().Player.AutoResume {
			return resume
		}
		return seconds(pos)
	}
	applyResume := func() {
		if a.live.Peek() != b || !canResume() || b.stream.Peek() == nil || b.stream.Peek().err != nil {
			return
		}
		if a.cfg.Peek().Player.AutoResume {
			if startedAt != resume {
				a.seek(resume)
			}
			a.toast("已从 " + stamp(resume) + " 续播")
		} else {
			b.vod.resumePromptSec.Set(resume.Seconds())
			time.AfterFunc(8*time.Second, func() {
				if ctx.Err() == nil {
					a.post(func() {
						if ctx.Err() == nil {
							b.vod.resumePromptSec.Set(0)
						}
					})
				}
			})
		}
	}
	if !b.vod.infoLoaded {
		applyInfo := func(info bili.PlayerInfo, err error) {
			if err == nil {
				b.vod.infoLoaded = true
				b.vod.chapters.Set(info.Chapters)
				b.vod.subtitles.Set(info.Subtitles)
			}
			a.restoreSubtitles(b, cid, info.Subtitles)
			if state := b.vod.season; state != nil && state.info.Status.Progress.EpisodeID == v.EpisodeID && info.LastPlayTimeMS <= 0 {
				info.LastPlayTimeMS = int64(state.info.Status.Progress.Time) * 1000
				info.LastPlayCID = cid
			} else if err != nil {
				return
			}
			if changed && !prefs.Incognito && !a.cfg.Peek().Player.Incognito {
				resume = cloudResume(info, cid, pos, duration)
				applyResume()
			}
		}
		if next != nil && next.info != nil {
			applyInfo(*next.info, nil)
		} else {
			fetchPlayback(a, ctx, func(ctx context.Context) (bili.PlayerInfo, error) { return client.playerInfo(ctx, bvid, cid) }, applyInfo)
		}
	}
	ready := b.vod.ready
	codec := prefs.PreferredCodec
	requestStream := func(ctx context.Context) (bili.PlayStream, error) {
		var res streamResult
		if next != nil && next.reused {
			res.stream = next.stream
		} else if pre != nil && pre.cid == cid && pre.qn == qn && pre.codec == codec {
			defer pre.cancel()
			select {
			case res = <-pre.done:
			case <-ctx.Done():
				return bili.PlayStream{}, ctx.Err()
			}
		} else {
			if pre != nil {
				pre.cancel()
			}
			if v.IsPGC {
				res.stream, res.err = client.FetchPGCStream(ctx, v.EpisodeID, cid, bvid, qn, codec)
			} else {
				res.stream, res.err = client.FetchPlayStreamWithPrefs(ctx, bvid, cid, qn, codec)
			}
		}
		if ready != nil {
			select {
			case <-ready:
			case <-ctx.Done():
				return bili.PlayStream{}, ctx.Err()
			}
		}
		return res.stream, res.err
	}
	applyStream := func(s bili.PlayStream, err error) {
		if a.live.Peek() != b || a.video(b.id).CID != cid {
			return
		}
		if err != nil {
			b.stream.Set(&streamInfo{err: err})
			if b.refreshed {
				a.stepDownStream(b, pos, a.loadPart)
			}
			return
		}
		b.vod.resolved = resolvedStream{stream: s, cid: cid, qn: qn, codec: codec, reused: next != nil && next.reused}
		preferred := b.vod.audioChoice
		if preferred == "" {
			preferred = prefs.PreferredAudio
		}
		b.vod.audioKind = s.SelectAudio(preferred)
		b.vod.audioTracks = s.AudioTracks
		b.videoURLs, b.audioURLs, b.qualities = s.VideoURLs, s.AudioURLs, s.Qualities
		b.qn = s.Quality
		s.Preview = s.Preview || d.RequiresCharge
		b.vod.preview = s.Preview
		if s.Preview {
			if changed || seconds(pos) >= s.MediaDuration {
				pos = 0
			}
			if s.MediaDuration > 0 {
				b.vod.dmDuration = s.MediaDuration.Seconds()
			}
			resume = 0
			b.vod.skipCloudResume = true
			if d.ChargingExclusive {
				if changed {
					a.toast("充电专属 · 当前仅可试看，完整时长 " + stamp(seconds(float64(duration))))
				}
			} else {
				a.toast("当前仅可试看，请检查会员或购买状态")
			}
		}
		startedAt = startPosition()
		src := streamSource(a.sourceID(b.id, bvid), d.Title, d.Author, duration, startedAt, s)
		if next != nil && next.media != nil {
			// Keep the exact mirrors already opened by the countdown worker.
			if i := slices.Index(s.VideoURLs, next.source.PathOrURL); i > 0 {
				b.videoIdx, src.PathOrURL = i, next.source.PathOrURL
			}
			if i := slices.Index(s.AudioURLs, next.source.AudioURL); i > 0 {
				b.audioIdx, src.AudioURL = i, next.source.AudioURL
			}
		} else {
			b.videoIdx, b.audioIdx = a.routes().selectRoutes(&src, s)
		}
		if a.cfg.Peek().Player.VideoCacheMB > 0 && !s.Preview && cacheable(src) {
			entry := a.media.entry(b.id, v.ID)
			entry.ahead = nil
			delete(entry.saved, cid)
			src.Buffer = entry.buffer
		}
		if next != nil && next.media != nil {
			err = a.playPreloaded(b.id, src, next)
		} else {
			err = a.loadMedia(b.id, src)
		}
		b.stream.Set(&streamInfo{s.Qualities, s.QualityLabel, err})
		if err != nil {
			a.recoverStream(b, a.loadPart)
			return
		}
		b.loadedAt = time.Now()
		b.vod.lastBeat = b.loadedAt
		applyResume()
		if a.tabs.ActiveID.Peek() != b.id {
			a.background()
		}
	}
	if b.vod.dmCtx != nil && b.vod.dmCID == cid {
		fetchPlayback(a, ctx, requestStream, applyStream)
		a.fetchSegments(b, pos)
		return
	}
	if b.vod.cancelDanmaku != nil {
		b.vod.cancelDanmaku()
		a.resetRate()
	} else if rate := a.videoRate(a.video(b.id)); rate > 0 {
		a.ctrl.SetRate(rate)
	}
	b.vod.dmCtx, b.vod.cancelDanmaku = context.WithCancel(b.ctx)
	b.vod.airdrops.Set(nil)
	b.vod.dismissedDrops.Set(map[float64]bool{})
	b.vod.dmCID, b.vod.dmDuration = cid, float64(duration)
	b.vod.dmLikes = nil
	b.vod.timeline.Set(newVideoTimeline(b.vod.dmCtx, bvid, d.AID, cid))
	b.vod.dmCenter = 0
	b.vod.segments = make(map[int]context.CancelFunc)
	b.vod.retryAfter = make(map[int]time.Time)
	b.sending.Set(false)
	b.vod.dmBase = nil
	b.dm.Set(nil)
	dmPosition := startPosition().Seconds()
	if next != nil && next.media != nil {
		applyStream(next.stream, nil)
	} else {
		fetchPlayback(a, ctx, requestStream, applyStream)
	}
	a.fetchSegments(b, dmPosition)
}

func (a *App) retryDanmaku(b *playback) {
	if b.vod.dmCtx == nil || b.vod.dmCtx.Err() != nil {
		return
	}
	pos := a.ctrl.Position.Peek().Seconds()
	delete(b.vod.retryAfter, b.vod.segmentAt(pos))
	a.fetchSegments(b, pos)
}

const segmentSeconds = 360
const segmentRadius = 2

func (v *vodState) segmentAt(pos float64) int {
	if math.IsNaN(pos) || math.IsInf(pos, 0) || pos < 0 {
		return 1
	}
	if v.dmDuration > 0 {
		pos = min(pos, math.Nextafter(v.dmDuration, 0))
	}
	return int(pos/segmentSeconds) + 1
}

func keepSegments(items []bili.DanmakuItem, center int) ([]bili.DanmakuItem, bool) {
	if center <= 0 {
		return items, false
	}
	index := func(seg int) int {
		return sort.Search(len(items), func(i int) bool { return items[i].TimeSec >= float64(seg-1)*segmentSeconds })
	}
	lo, hi := index(center-segmentRadius), index(center+segmentRadius+1)
	if hi-lo == len(items) {
		return items, false
	}
	return slices.Clone(items[lo:hi]), true
}

func (a *App) fetchSegments(b *playback, pos float64) {
	if b.vod.dmCtx == nil || b.vod.dmCtx.Err() != nil {
		return
	}
	v := b.vod
	seg := v.segmentAt(pos)
	if v.dmCenter != seg {
		v.dmCenter = seg
		v.dmFailed.Set(time.Now().Before(v.retryAfter[seg]))
		evicted := false
		for n, cancel := range v.segments {
			if n < seg-segmentRadius || n > seg+segmentRadius {
				cancel()
				delete(v.segments, n)
				evicted = true
			}
		}
		for n := range v.retryAfter {
			if n < seg-segmentRadius || n > seg+segmentRadius {
				delete(v.retryAfter, n)
			}
		}
		if evicted && b.dm.Peek() != nil {
			a.addDanmakuItems(b, nil)
		}
	}
	a.fetchSegment(b, seg)
	if pos >= float64(seg*segmentSeconds)-30 && (b.vod.dmDuration <= 0 || float64(seg*segmentSeconds) < b.vod.dmDuration) {
		a.fetchSegment(b, seg+1)
	}
	// A seek just after a boundary can still show the previous segment's last bullets.
	if seg > 1 && pos < float64((seg-1)*segmentSeconds)+10 {
		a.fetchSegment(b, seg-1)
	}
}

func (a *App) fetchSegment(b *playback, seg int) {
	if seg < 1 || b.vod.segments[seg] != nil || time.Now().Before(b.vod.retryAfter[seg]) {
		return
	}
	if seg == b.vod.dmCenter {
		b.vod.dmFailed.Set(false)
	}
	ctx, cancel := context.WithCancel(b.vod.dmCtx)
	b.vod.segments[seg] = cancel
	client, cid := a.videoClient(), b.vod.dmCID
	key := segmentKey{cid, seg}
	var own []bili.DanmakuItem
	if e := a.media.entries[a.video(b.id).ID]; e != nil {
		own = slices.Clone(e.posted[key])
	}
	fetchPlayback(a, ctx, func(ctx context.Context) ([]bili.DanmakuItem, error) {
		items, err := client.segments.get(ctx, key, func(ctx context.Context) ([]bili.DanmakuItem, error) { return client.FetchDanmaku(ctx, cid, seg) })
		if err == nil && len(own) > 0 {
			items, _ = mergeSegment(nil, append(own, items...))
		}
		return items, err
	}, func(items []bili.DanmakuItem, err error) {
		cancel()
		if err != nil {
			delete(b.vod.segments, seg)
			b.vod.retryAfter[seg] = time.Now().Add(15 * time.Second)
			if seg == b.vod.dmCenter {
				b.vod.dmFailed.Set(true)
			}
			return
		}
		delete(b.vod.retryAfter, seg)
		a.addDanmakuItems(b, items)
	})
}

// Merge immutable snapshots off-thread. If a concurrent segment or posted
// comment won the race, rebase on the newer snapshot without losing either.
func (a *App) addDanmakuItems(b *playback, added []bili.DanmakuItem) {
	base := b.dm.Peek()
	center := b.vod.dmCenter
	type merged struct {
		items    []bili.DanmakuItem
		appended bool
	}
	fetchPlayback(a, b.vod.dmCtx, func(context.Context) (merged, error) {
		var items []bili.DanmakuItem
		if base != nil {
			items = base.items
		}
		all, appended := mergeSegment(items, added)
		trimmed, removed := keepSegments(all, center)
		return merged{trimmed, appended && !removed}, nil
	}, func(m merged, _ error) {
		if b.dm.Peek() != base || b.vod.dmCenter != center {
			a.addDanmakuItems(b, added)
			return
		}
		b.vod.dmBase = nil
		if m.appended {
			b.vod.dmBase = base
		}
		b.dm.Set(&result[bili.DanmakuItem]{items: m.items})
	})
}

func mergeSegment(old, added []bili.DanmakuItem) ([]bili.DanmakuItem, bool) {
	// The published prefix is already sorted and deduplicated. Only index
	// and sort the arriving segment, including when seeking backwards.
	delta := make([]bili.DanmakuItem, 0, len(added))
	ids := make(map[int64]bool, len(added))
	for _, item := range added {
		if item.ID != 0 && ids[item.ID] {
			continue
		}
		ids[item.ID] = true
		delta = append(delta, item)
	}
	for _, item := range old {
		delete(ids, item.ID)
	}
	n := 0
	for _, item := range delta {
		if item.ID == 0 || ids[item.ID] {
			delta[n] = item
			n++
		}
	}
	delta = delta[:n]
	if n == 0 {
		return old, true
	}
	less := func(i, j int) bool { return delta[i].TimeSec < delta[j].TimeSec }
	if !sort.SliceIsSorted(delta, less) {
		sort.SliceStable(delta, less)
	}
	if len(old) == 0 {
		return delta, false
	}
	out := make([]bili.DanmakuItem, 0, len(old)+n)
	// Equal timestamps can include a new post on the current paused frame.
	if old[len(old)-1].TimeSec < delta[0].TimeSec {
		return append(append(out, old...), delta...), true
	}
	for _, item := range delta {
		for len(old) > 0 && old[0].TimeSec <= item.TimeSec {
			out = append(out, old[0])
			old = old[1:]
		}
		out = append(out, item)
	}
	return append(out, old...), false
}

func (a *App) relatedNext(id tabs.TabID, skip int, automatic bool) (media.Video, bool) {
	if b := a.live.Get(); b.isVOD() && b.id == id {
		if r := b.vod.related.Get(); r != nil {
			for _, item := range r.items {
				v := snapshot(item)
				// Recommendations must not reopen a tab that auto-advance skipped.
				if a.blockedIn(filter.ScopeRelated, v, item.HomeLikePct) || automatic && a.tabs.HasVideo(v) {
					continue
				}
				if skip == 0 {
					return v, true
				}
				skip--
			}
		}
	}
	return media.Video{}, false
}

func cloudResume(info bili.PlayerInfo, cid int64, pos float64, duration int) time.Duration {
	if pos != 0 || info.LastPlayTimeMS <= 5000 || info.LastPlayCID != 0 && info.LastPlayCID != cid || duration > 0 && float64(info.LastPlayTimeMS)/1000 >= float64(duration)-10 {
		return 0
	}
	return time.Duration(info.LastPlayTimeMS) * time.Millisecond
}

func (a *App) heartbeat(b *playback, flush bool) {
	if a.cfg.Peek().Player.Incognito || b == nil || b.isLive() || b.isPreview() || b.ctx.Err() != nil {
		return
	}
	st, d := b.stream.Peek(), b.vod.detail.Peek()
	if st == nil || st.err != nil {
		return
	}
	if !flush && (a.ctrl.Status.Peek() != player.Playing || time.Since(b.vod.lastBeat) < 15*time.Second) {
		return
	}
	pos := a.ctrl.Position.Peek()
	if a.tabs.PlayingID.Peek() == b.id {
		b.vod.lastBeat = time.Now()
		a.tabs.UpdateVideo(b.id, func(v *media.Video) { v.PositionSec = pos.Seconds() })
		if a.scheduleSessionSave != nil {
			a.scheduleSessionSave()
		}
	}
	if a.startedTab != b.id || !a.auth.Peek().IsSignedIn() || a.paused.Peek() || !a.cfg.Peek().Player.ReportHistory || d == nil || d.AID <= 0 || b.vod.dmCID <= 0 {
		return
	}
	sec := int64(pos / time.Second)
	if sec <= 0 || b.vod.lastCID == b.vod.dmCID && b.vod.lastSec == sec {
		return
	}
	b.vod.lastCID, b.vod.lastSec, b.vod.lastBeat = b.vod.dmCID, sec, time.Now()
	// A final report must survive cancellation of the outgoing stream.
	session, client, aid, cid := a.session, a.bili, d.AID, b.vod.dmCID
	var seasonID, episodeID int64
	var seasonType int
	if s := b.vod.season; s != nil {
		seasonID, episodeID, seasonType = s.info.ID, s.current.EpisodeID, s.info.Type
	}
	prev, done := a.lastHeartbeat, make(chan struct{})
	a.lastHeartbeat = done
	go func() {
		defer close(done)
		ctx, cancel := context.WithTimeout(session, 4*time.Second)
		defer cancel()
		if prev != nil {
			select {
			case <-prev:
			case <-ctx.Done():
				return
			}
		}
		if episodeID > 0 {
			_ = client.ReportEpisodeHeartbeat(ctx, aid, cid, sec, seasonID, episodeID, seasonType)
		} else {
			_ = client.ReportHeartbeat(ctx, aid, cid, sec)
		}
	}()
}

// Reload only the selected mirrors. Keep the existing tracks, session,
// playback intent and timeline, including a paused playhead.
func (a *App) loadRoute(b *playback, pos time.Duration) error {
	src := a.ctrl.Source.Peek()
	if len(b.videoURLs) > 0 {
		src.PathOrURL = b.videoURLs[b.videoIdx]
	}
	if len(b.audioURLs) > 0 {
		src.AudioURL = b.audioURLs[b.audioIdx]
	}
	if b.isLive() {
		pos = 0
	} else if !cacheable(src) || a.cfg.Peek().Player.VideoCacheMB == 0 {
		src.Buffer = nil
	}
	src.StartAt = pos
	err := a.loadMedia(b.id, src)
	if err == nil {
		b.loadedAt = time.Now()
	}
	b.stream.Set(&streamInfo{options: b.qualities, label: b.stream.Peek().label, err: err})
	return err
}

func (a *App) switchRoute(b *playback, st *streamInfo, video, audio int) {
	if a.live.Peek() != b || b.ctx.Err() != nil || b.stream.Peek() != st || b.recovering ||
		a.tabs.PlayingID.Peek() != b.id || video == b.videoIdx && audio == b.audioIdx && !a.ctrl.Diag.Peek().Seeking {
		return
	}
	a.rememberEnd(b.id)
	if b.isVOD() && (video != b.videoIdx || audio != b.audioIdx) {
		b.vod.routeChosen = true
	}
	b.videoIdx, b.audioIdx = video, audio
	b.recovering = true
	err := a.loadRoute(b, a.ctrl.Position.Peek())
	b.recovering = false
	if err != nil {
		a.recoverStream(b, a.loadPart)
	}
}

// A synchronous Load error may leave Status unchanged, so exhaust failed
// loads here instead of waiting for another Error transition.
func (a *App) recoverStream(b *playback, load func(*playback, int, float64, int)) {
	if b == nil || b.recovering || b.ctx.Err() != nil || b.stream.Peek() == nil || a.ctrl.Status.Peek() != player.Error {
		return
	}
	if errors.Is(b.stream.Peek().err, player.ErrEngineUnavailable) {
		return
	}
	b.recovering = true
	src := a.ctrl.Source.Peek()
	pos := a.ctrl.Position.Peek()
	if b.stream.Peek().err != nil {
		pos = src.StartAt
	}
	expired := b.isVOD() && !b.refreshed && (b.vod.resolved.reused || !b.loadedAt.IsZero() && time.Since(b.loadedAt) > 20*time.Minute)
	missingAudio := errors.Is(a.ctrl.PlaybackError(), player.ErrAudioUnavailable)
	audioStream := missingAudio || a.backgroundAudio() && src.AudioURL != ""
	for !expired {
		video := b.videoIdx
		if !audioStream {
			video = b.videoAttempts.next(b.videoURLs, b.videoIdx)
		}
		if video != b.videoIdx {
			if b.isVOD() {
				a.avoidHost(b.videoURLs[b.videoIdx])
			}
			b.videoIdx = video
		} else if audio := b.audioAttempts.next(b.audioURLs, b.audioIdx); audio != b.audioIdx {
			a.avoidHost(b.audioURLs[b.audioIdx])
			b.audioIdx = audio
		} else {
			break
		}
		if err := a.loadRoute(b, pos); err == nil {
			b.recovering = false
			if missingAudio {
				a.toast("音轨加载失败，已切换音频线路")
			} else {
				a.toast("当前线路异常，已切换播放线路")
			}
			return
		}
	}
	if !expired && b.isVOD() && b.vod.audioKind != "" && b.vod.audioKind != "standard" && b.vod.audioChoice != "standard" {
		for _, track := range b.vod.audioTracks {
			if track.Kind == "standard" {
				b.vod.audioChoice = "standard"
				a.toast("当前音轨无法播放，已切换到标准音轨")
				load(b, a.video(b.id).PartIndex, pos.Seconds(), b.qn)
				return
			}
		}
	}
	if !b.refreshed {
		b.refreshed = true
		if missingAudio {
			a.toast("音轨加载失败，正在重新获取播放地址…")
		} else {
			a.toast("播放链接已失效，正在自动刷新…")
		}
		if b.isLive() {
			a.loadLiveStream(b, b.qn)
		} else {
			load(b, a.video(b.id).PartIndex, pos.Seconds(), b.qn)
		}
		return
	}
	// Mark an exhausted stream as failed so reactivating its tab retries it.
	failed := *b.stream.Peek()
	if missingAudio {
		failed.err = player.ErrAudioUnavailable
		b.stream.Set(&failed)
		b.recovering = false
		return
	}
	if failed.err == nil {
		failed.err = errors.New("播放线路不可用")
		b.stream.Set(&failed)
	}
	a.stepDownStream(b, pos.Seconds(), load)
}

func (a *App) stepDownStream(b *playback, pos float64, load func(*playback, int, float64, int)) {
	if b.isLive() || b.stepDowns >= 2 {
		b.recovering = false
		return
	}
	var lower bili.QualityOption
	for _, q := range b.qualities {
		if q.QN < b.qn && q.QN > lower.QN {
			lower = q
		}
	}
	if lower.QN > 0 {
		a.toast("当前清晰度加载失败，已切换到 " + lower.Label)
		b.stepDowns++
		b.recovering = true
		load(b, a.video(b.id).PartIndex, pos, lower.QN)
		return
	}
	b.recovering = false
}
