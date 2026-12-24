package app

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/danmaku"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo/ui"
)

type playback struct {
	room         *ui.Signal[bili.LiveRoom]
	liveOnline   *ui.Signal[int64]
	liveChat     *ui.Signal[[]bili.LiveMessage]
	liveStart    time.Time
	chatSequence int64
	cancelChat   context.CancelFunc
	chatError    *ui.Signal[bool]
	interactionState
	processed            *bulletCache
	airdrops             *ui.Signal[[]danmaku.AirdropPoint]
	dismissedDrops       *ui.Signal[map[float64]bool]
	dmSize               *ui.Signal[int]
	dmColor              *ui.Signal[uint32]
	chapters             *ui.Signal[[]bili.VideoChapter]
	threads              map[int64]*replyThread
	replyRoot            int64
	commentPending       bool
	videoURLs, audioURLs []string
	videoIdx, audioIdx   int
	qualities            []bili.QualityOption
	failedOver           bool
	subtitles            *ui.Signal[[]bili.SubtitleTrack]
	activeSub            *ui.Signal[int64]
	subCues              *ui.Signal[[]bili.SubtitleCue]
	cancelSub            context.CancelFunc
	resumePromptSec      *ui.Signal[float64]
	lastBeat             time.Time
	lastSec              int64
	lastCID              int64
	id                   tabs.TabID
	ctx                  context.Context
	cancel               context.CancelFunc
	cancelStream         context.CancelFunc
	cancelComments       context.CancelFunc
	cancelDanmaku        context.CancelFunc
	dmCtx                context.Context
	dmCID                int64
	dmDuration           float64
	segments             map[int]bool
	retryAfter           map[int]time.Time
	detail               *ui.Signal[*bili.VideoDetail]
	stream               *ui.Signal[*streamInfo]
	related              *ui.Signal[*result[bili.VideoItem]]
	comments             *ui.Signal[*commentList]
	dm                   *ui.Signal[*result[bili.DanmakuItem]]
	qn                   int
}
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
	result[bili.Comment]
	order, total int
	next         int64
	loading      bool
}

func onlineID(v tabs.VideoSnapshot) string {
	if v.LocalPath != "" {
		return ""
	}
	if v.BVID != "" {
		return v.BVID
	}
	if strings.HasPrefix(v.ID, "BV") {
		return v.ID
	}
	return ""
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

func newPlayback(ctx context.Context, cancel context.CancelFunc, id tabs.TabID) *playback {
	return &playback{
		interactionState: newInteractionState(),
		airdrops:         ui.NewSignalFunc([]danmaku.AirdropPoint(nil), nil),
		dismissedDrops:   ui.NewSignalFunc(map[float64]bool{}, nil),
		dmSize:           ui.NewSignal(25), dmColor: ui.NewSignal(uint32(0xffffff)),
		chapters:        ui.NewSignalFunc([]bili.VideoChapter(nil), nil),
		threads:         make(map[int64]*replyThread),
		subtitles:       ui.NewSignalFunc([]bili.SubtitleTrack(nil), nil),
		activeSub:       ui.NewSignal(int64(0)),
		subCues:         ui.NewSignalFunc([]bili.SubtitleCue(nil), nil),
		resumePromptSec: ui.NewSignal(0.0),
		id:              id, ctx: ctx, cancel: cancel,
		detail:   ui.NewSignal((*bili.VideoDetail)(nil)),
		stream:   ui.NewSignal((*streamInfo)(nil)),
		related:  ui.NewSignal((*result[bili.VideoItem])(nil)),
		comments: ui.NewSignal((*commentList)(nil)),
		dm:       ui.NewSignal((*result[bili.DanmakuItem])(nil)),
	}
}

func (a *App) startPlayback(id tabs.TabID, v tabs.VideoSnapshot) {
	a.endPlayback()
	a.ctrl.Stop()
	ctx, cancel := context.WithCancel(a.session)
	b := newPlayback(ctx, cancel, id)
	a.live.Set(b)
	client, bvid := a.bili, onlineID(v)
	fetchPlayback(a, ctx, func(ctx context.Context) (bili.VideoDetail, error) { return client.FetchVideoDetail(ctx, bvid) }, func(d bili.VideoDetail, err error) {
		if err != nil {
			b.stream.Set(&streamInfo{err: err})
			return
		}
		b.detail.Set(&d)
		a.fetchRelations(b)
		part := v.PartIndex
		for i, page := range d.Pages {
			if page.CID == v.CID {
				part = i
				break
			}
		}
		a.loadPart(b, part, v.PositionSec, 0)
		a.loadComments(b, commentList{})
	})
	fetchPlayback(a, ctx, func(ctx context.Context) ([]bili.VideoItem, error) { return client.RelatedVideos(ctx, bvid) }, func(items []bili.VideoItem, err error) { b.related.Set(&result[bili.VideoItem]{items, err}) })
}

func seconds(n float64) time.Duration { return time.Duration(n * float64(time.Second)) }

func (a *App) loadPart(b *playback, part int, pos float64, qn int) {
	if b.ctx.Err() != nil {
		return
	}
	d := b.detail.Peek()
	v := a.video(b.id)
	cid, duration := d.CID, d.DurationSec
	if v.CID != 0 {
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
	bvid := onlineID(v)
	a.heartbeat(b, true)
	if b.cancelStream != nil {
		b.cancelStream()
	}
	ctx, cancel := context.WithCancel(b.ctx)
	b.cancelStream = cancel
	b.failedOver = false
	b.videoIdx, b.audioIdx = 0, 0
	b.qn = qn
	b.stream.Set(nil)
	a.ctrl.Stop()
	a.tabs.UpdateVideo(b.id, func(t *tabs.VideoSnapshot) {
		t.AuthorMID = d.AuthorMID
		t.BVID, t.AID, t.CID, t.PartIndex = bvid, d.AID, cid, part
		t.Title, t.Author, t.CoverURL = d.Title, d.Author, d.CoverURL
		t.PositionSec, t.DurationSec = pos, float64(duration)
	})
	client := a.bili
	prefs := a.cfg.Peek().Player
	if qn == 0 {
		qn = prefs.PreferredQuality
	}
	b.resumePromptSec.Set(0)
	changed := b.dmCID != cid
	checkResume := changed || b.dmCtx == nil || b.qn == 0
	if changed {
		a.selectSubtitle(b, bili.SubtitleTrack{})
		b.subtitles.Set(nil)
		a.chapterLoop.Set(-1)
		b.chapters.Set(nil)
	}
	var resume time.Duration
	applyResume := func() {
		if resume == 0 || b.stream.Peek() == nil || b.stream.Peek().err != nil {
			return
		}
		if a.cfg.Peek().Player.AutoResume {
			a.seek(resume)
			a.toast("已从上次进度 " + stamp(resume) + " 续播")
		} else {
			b.resumePromptSec.Set(resume.Seconds())
			time.AfterFunc(8*time.Second, func() {
				if ctx.Err() == nil {
					a.post(func() {
						if ctx.Err() == nil {
							b.resumePromptSec.Set(0)
						}
					})
				}
			})
		}
	}
	fetchPlayback(a, ctx, func(ctx context.Context) (bili.PlayerInfo, error) { return client.FetchPlayerInfo(ctx, bvid, cid) }, func(info bili.PlayerInfo, err error) {
		if err != nil {
			return
		}
		b.chapters.Set(info.Chapters)
		b.subtitles.Set(info.Subtitles)
		if t := preferredSubtitle(info.Subtitles, a.cfg.Peek().Player.SubtitlePref); changed && t.ID != 0 && b.activeSub.Peek() == 0 {
			a.selectSubtitle(b, t)
		}
		if checkResume {
			resume = cloudResume(info, cid, pos, duration)
			applyResume()
		}
	})
	fetchPlayback(a, ctx, func(ctx context.Context) (bili.PlayStream, error) {
		return client.FetchPlayStreamWithPrefs(ctx, bvid, cid, qn, prefs.PreferredCodec)
	}, func(s bili.PlayStream, err error) {
		if err != nil {
			b.stream.Set(&streamInfo{err: err})
			return
		}
		ratio := float32(16.0 / 9)
		if s.Width > 0 && s.Height > 0 {
			ratio = float32(s.Width) / float32(s.Height)
		}
		b.videoURLs, b.audioURLs, b.qualities = s.VideoURLs, s.AudioURLs, s.Qualities
		b.qn = s.Quality
		a.tabs.UpdateVideo(b.id, func(t *tabs.VideoSnapshot) { t.Quality = s.QualityLabel })
		err = a.ctrl.Load(player.MediaSource{
			ID: bvid, Title: d.Title, Author: d.Author,
			PathOrURL: s.VideoURL, AudioURL: s.AudioURL, Headers: s.Headers,
			Duration: seconds(float64(duration)), StartAt: seconds(pos), AspectRatio: ratio,
		})
		b.stream.Set(&streamInfo{s.Qualities, s.QualityLabel, err})
		if err == nil {
			b.lastBeat = time.Now()
			a.ctrl.Play()
			applyResume()
			if a.tabs.ActiveID.Peek() != b.id {
				a.background()
			}
		}
	})
	if b.dmCtx != nil && b.dmCID == cid {
		a.fetchSegments(b, pos)
		return
	}
	if b.cancelDanmaku != nil {
		b.cancelDanmaku()
		a.resetRate()
	}
	b.dmCtx, b.cancelDanmaku = context.WithCancel(b.ctx)
	b.airdrops.Set(nil)
	b.dismissedDrops.Set(map[float64]bool{})
	b.dmCID, b.dmDuration = cid, float64(duration)
	b.segments = make(map[int]bool)
	b.retryAfter = make(map[int]time.Time)
	b.sending.Set(false)
	b.dm.Set(nil)
	a.fetchSegments(b, pos)
}

func (a *App) retryDanmaku(b *playback) {
	if b.dmCtx == nil || b.dmCtx.Err() != nil {
		return
	}
	seg := int(a.ctrl.Position.Peek().Seconds()/360) + 1
	delete(b.retryAfter, seg)
	b.dm.Set(nil)
	a.fetchSegment(b, seg)
}

func (a *App) fetchSegments(b *playback, pos float64) {
	if b.dmCtx == nil || b.dmCtx.Err() != nil {
		return
	}
	seg := int(pos/360) + 1
	a.fetchSegment(b, seg)
	if pos >= float64(seg*360)-30 && (b.dmDuration <= 0 || float64(seg*360) < b.dmDuration) {
		a.fetchSegment(b, seg+1)
	}
	// A seek just after a boundary can still show the previous segment's last bullets.
	if seg > 1 && pos < float64((seg-1)*360)+10 {
		a.fetchSegment(b, seg-1)
	}
}

func (a *App) fetchSegment(b *playback, seg int) {
	if b.segments[seg] || time.Now().Before(b.retryAfter[seg]) {
		return
	}
	b.segments[seg] = true
	client, cid := a.bili, b.dmCID
	fetchPlayback(a, b.dmCtx, func(ctx context.Context) ([]bili.DanmakuItem, error) {
		return client.FetchDanmaku(ctx, cid, seg)
	}, func(items []bili.DanmakuItem, err error) {
		old := b.dm.Peek()
		if err != nil {
			delete(b.segments, seg)
			b.retryAfter[seg] = time.Now().Add(15 * time.Second)
			if old == nil {
				b.dm.Set(&result[bili.DanmakuItem]{err: err})
			}
			return
		}
		if old != nil {
			items = mergeDanmaku(old.items, items)
		} else {
			items = mergeDanmaku(nil, items)
		}
		b.dm.Set(&result[bili.DanmakuItem]{items: items})
	})
}

func mergeDanmaku(old, added []bili.DanmakuItem) []bili.DanmakuItem {
	out := make([]bili.DanmakuItem, 0, len(old)+len(added))
	seen := make(map[int64]bool, cap(out))
	for _, batch := range [][]bili.DanmakuItem{old, added} {
		for _, item := range batch {
			if item.ID != 0 && seen[item.ID] {
				continue
			}
			seen[item.ID] = true
			out = append(out, item)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].TimeSec < out[j].TimeSec })
	return out
}

func (a *App) loadComments(b *playback, list commentList) {
	if b.comments.Peek() != nil && b.commentsBusy() {
		return
	}
	if list.next == 0 {
		clear(b.threads)
		b.replying.Set(nil)
	}
	if b.cancelComments != nil {
		b.cancelComments()
	}
	ctx, cancel := context.WithCancel(b.ctx)
	b.cancelComments = cancel
	list.loading = true
	list.err = nil
	b.comments.Set(&list)
	aid, client, hot, cursor := b.detail.Peek().AID, a.bili, list.order == 0, list.next
	fetchPlayback(a, ctx, func(ctx context.Context) (commentList, error) {
		rows, total, next, err := client.FetchComments(ctx, aid, hot, cursor)
		out := list
		if err == nil {
			out.items = append(out.items[:len(out.items):len(out.items)], rows...)
			out.next, out.total = next, total
		}
		return out, err
	}, func(out commentList, err error) {
		out.loading = false
		out.err = err
		b.comments.Set(&out)
	})
}

func (a *App) relatedNext(id tabs.TabID, skip int) (tabs.VideoSnapshot, bool) {
	if b := a.live.Get(); b != nil && b.id == id {
		if r := b.related.Get(); r != nil {
			for _, item := range r.items {
				v := snapshot(item)
				if a.blocked(v) {
					continue
				}
				if skip == 0 {
					return v, true
				}
				skip--
			}
		}
		return tabs.VideoSnapshot{}, false
	}
	if skip < len(catalog)-1 {
		return catalog[a.relatedIndex(id, skip+1)].snapshot(), true
	}
	return tabs.VideoSnapshot{}, false
}

func cloudResume(info bili.PlayerInfo, cid int64, pos float64, duration int) time.Duration {
	if pos != 0 || info.LastPlayTimeMS <= 5000 || info.LastPlayCID != 0 && info.LastPlayCID != cid || duration > 0 && float64(info.LastPlayTimeMS)/1000 >= float64(duration)-10 {
		return 0
	}
	return time.Duration(info.LastPlayTimeMS) * time.Millisecond
}

func (a *App) heartbeat(b *playback, flush bool) {
	if a.cfg.Peek().Player.Incognito || b == nil || b.room != nil || b.ctx.Err() != nil || !a.auth.Peek().IsSignedIn() || !a.cfg.Peek().Player.ReportHistory {
		return
	}
	st, d := b.stream.Peek(), b.detail.Peek()
	if st == nil || st.err != nil || d == nil || d.AID <= 0 || b.dmCID <= 0 {
		return
	}
	if !flush && (a.ctrl.Status.Peek() != player.Playing || time.Since(b.lastBeat) < 15*time.Second) {
		return
	}
	sec := int64(a.ctrl.Position.Peek() / time.Second)
	if sec <= 0 || b.lastCID == b.dmCID && b.lastSec == sec {
		return
	}
	b.lastCID, b.lastSec, b.lastBeat = b.dmCID, sec, time.Now()
	// A final report must survive cancellation of the outgoing stream.
	session, client, aid, cid := a.session, a.bili, d.AID, b.dmCID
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
		_ = client.ReportHeartbeat(ctx, aid, cid, sec)
	}()
}

// A synchronous Load error may leave Status unchanged, so exhaust failed
// loads here instead of waiting for another Error transition.
func (a *App) recoverStream(b *playback, load func(*playback, int, float64, int)) {
	if b == nil || b.ctx.Err() != nil || b.stream.Peek() == nil || a.ctrl.Status.Peek() != player.Error {
		return
	}
	src := a.ctrl.Source.Peek()
	pos := a.ctrl.Position.Peek()
	if b.stream.Peek().err != nil {
		pos = src.StartAt
	}
	for b.videoIdx+1 < len(b.videoURLs) || b.audioIdx+1 < len(b.audioURLs) {
		if b.videoIdx+1 < len(b.videoURLs) {
			b.videoIdx++
			src.PathOrURL = b.videoURLs[b.videoIdx]
		}
		if b.audioIdx+1 < len(b.audioURLs) {
			b.audioIdx++
			src.AudioURL = b.audioURLs[b.audioIdx]
		}
		if b.room != nil {
			pos = 0
		}
		src.StartAt = pos
		if err := a.ctrl.Load(src); err == nil {
			b.stream.Set(&streamInfo{options: b.qualities, label: b.stream.Peek().label})
			a.toast("主线路异常，已自动切换备用线路")
			return
		}
	}
	if b.room != nil || b.failedOver {
		return
	}
	var lower bili.QualityOption
	for _, q := range b.qualities {
		if q.QN < b.qn && q.QN > lower.QN {
			lower = q
		}
	}
	if lower.QN > 0 {
		a.toast("当前清晰度加载失败，已自动降级为 " + lower.Label)
		load(b, a.video(b.id).PartIndex, pos.Seconds(), lower.QN)
		b.failedOver = true
	}
}
