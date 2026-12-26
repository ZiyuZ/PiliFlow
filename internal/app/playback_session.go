package app

import (
	"context"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/danmaku"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo/ui"
)

type playback struct {
	processed            *bulletCache
	processingBullets    bool
	videoURLs, audioURLs []string
	videoIdx, audioIdx   int
	qualities            []bili.QualityOption
	id                   tabs.TabID
	ctx                  context.Context
	cancel               context.CancelFunc
	cancelStream         context.CancelFunc
	stream               *ui.Signal[*streamInfo]
	dm                   *ui.Signal[*result[bili.DanmakuItem]]
	qn                   int
	recovering           bool
	refreshed            bool
	loadedAt             time.Time
	stepDowns            int
	vod                  *vodState
	live                 *liveState
	followed, sending    *ui.Signal[bool]
	bullet               *ui.Signal[string]
}

type vodState struct {
	season  *seasonPlayback
	preview bool
	ready   <-chan struct{}
	tags    *ui.Signal[[]string]
	*commentState
	interactionState
	airdrops        *ui.Signal[[]danmaku.AirdropPoint]
	dismissedDrops  *ui.Signal[map[float64]bool]
	dmSize          *ui.Signal[int]
	dmColor         *ui.Signal[uint32]
	chapters        *ui.Signal[[]bili.VideoChapter]
	subtitles       *ui.Signal[[]bili.SubtitleTrack]
	activeSub       *ui.Signal[int64]
	subCues         *ui.Signal[[]bili.SubtitleCue]
	cancelSub       context.CancelFunc
	resumePromptSec *ui.Signal[float64]
	skipCloudResume bool
	lastBeat        time.Time
	lastSec         int64
	lastCID         int64
	cancelDanmaku   context.CancelFunc
	dmCtx           context.Context
	dmBase          *result[bili.DanmakuItem] // immediate predecessor of a chronological append
	dmCID           int64
	dmDuration      float64
	segments        map[int]bool
	retryAfter      map[int]time.Time
	detail          *ui.Signal[*bili.VideoDetail]
	related         *ui.Signal[*result[bili.VideoItem]]
	relatedScroll   *ui.ScrollState
	authorVideos    *feed
	authorScroll    *ui.ScrollState
	airdropGen      uint64
}

type liveState struct {
	room         *ui.Signal[bili.LiveRoom]
	online       *ui.Signal[int64]
	chat         *ui.Signal[[]bili.LiveMessage]
	startedAt    time.Time
	chatSequence int64
	cancelChat   context.CancelFunc
	chatError    *ui.Signal[bool]
	dmColor      *ui.Signal[uint32]
}

func (b *playback) isLive() bool { return b != nil && b.live != nil }

func (b *playback) isVOD() bool { return b != nil && b.vod != nil }

func (b *playback) colorSignal() *ui.Signal[uint32] {
	if b.isLive() {
		return b.live.dmColor
	}
	return b.vod.dmColor
}

func playbackBase(ctx context.Context, cancel context.CancelFunc, id tabs.TabID) *playback {
	return &playback{
		id: id, ctx: ctx, cancel: cancel,
		stream:   ui.NewSignal((*streamInfo)(nil)),
		dm:       ui.NewSignal((*result[bili.DanmakuItem])(nil)),
		followed: ui.NewSignal(false), sending: ui.NewSignal(false), bullet: ui.NewSignal(""),
	}
}

func newPlayback(ctx context.Context, cancel context.CancelFunc, id tabs.TabID) *playback {
	b := playbackBase(ctx, cancel, id)
	b.vod = &vodState{
		commentState:     newCommentState(ctx, 0, 1),
		interactionState: newInteractionState(),
		airdrops:         ui.NewSignalFunc([]danmaku.AirdropPoint(nil), nil),
		dismissedDrops:   ui.NewSignalFunc(map[float64]bool{}, nil),
		dmSize:           ui.NewSignal(25),
		chapters:         ui.NewSignalFunc([]bili.VideoChapter(nil), nil),
		subtitles:        ui.NewSignalFunc([]bili.SubtitleTrack(nil), nil),
		activeSub:        ui.NewSignal(int64(0)),
		subCues:          ui.NewSignalFunc([]bili.SubtitleCue(nil), nil),
		resumePromptSec:  ui.NewSignal(0.0),
		detail:           ui.NewSignal((*bili.VideoDetail)(nil)),
		tags:             ui.NewSignalFunc([]string(nil), nil),
		related:          ui.NewSignal((*result[bili.VideoItem])(nil)),
		relatedScroll:    ui.NewScrollState(),
		authorVideos:     newFeed(),
		authorScroll:     ui.NewScrollState(),
		dmColor:          ui.NewSignal(uint32(0xffffff)),
	}
	return b
}
