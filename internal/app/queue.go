package app

import (
	"cmp"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo/ui"
)

type queueController struct {
	continuousTab          tabs.TabID
	continuousVideos       []media.Video
	wheelUntil             time.Time
	nextLoad               *nextLoad // owned only during the countdown's play command
	pendingTabClose        *ui.Signal[map[tabs.TabID]tabCloseTimer]
	watchLaterCount        *ui.Signal[int]
	queue                  *ui.Signal[[]media.Video]
	queueSource, queueSort *ui.Signal[string]
	queueOriginal          []media.Video
	queueAudio             bool
	savedQueue             *store.SavedQueue
	shuffleOrder           []int
	shuffleCurrent         string
	watchLater             *ui.Signal[[]media.Video]
	history                []media.Video
	historyUID             string
	parts                  map[int64]store.PartProgress
	historyVersion         *ui.Signal[int]
	startedTab             tabs.TabID
	opened                 *ui.Signal[map[string][]store.OpenedVideo]
	historyKind            *ui.Signal[int]
	openedQuery            *ui.Signal[string]
	unfinished             *ui.Signal[bool]
	onlyUnwatched          *ui.Signal[bool]
	latestProgress         *ui.Signal[media.Video]
}

func newQueueController() queueController {
	return queueController{
		pendingTabClose: ui.NewSignalFunc(make(map[tabs.TabID]tabCloseTimer), nil),
		watchLaterCount: ui.NewSignal(-1),
		watchLater:      ui.NewSignalFunc([]media.Video(nil), nil),
		queue:           ui.NewSignalFunc([]media.Video(nil), nil),
		queueSource:     ui.NewSignal(""),
		queueSort:       ui.NewSignal("default"),
		historyVersion:  ui.NewSignal(0),
		opened:          ui.NewSignalFunc(map[string][]store.OpenedVideo{}, nil),
		historyKind:     ui.NewSignal(0),
		openedQuery:     ui.NewSignal(""),
		onlyUnwatched:   ui.NewSignal(false),
		unfinished:      ui.NewSignal(false),
		latestProgress:  ui.NewSignal(media.Video{}),
	}
}

func (a *queueController) setWatchLater(v []media.Video) {
	a.watchLater.Set(v)
	a.watchLaterCount.Set(len(v))
}

func (a *App) startDynamicQueue() {
	f := a.feeds[tabs.SectionDynamic]
	if f == nil || f.state.Peek() == nil {
		return
	}
	var videos []media.Video
	seen := make(map[string]bool)
	for _, post := range f.state.Peek().posts {
		if v := post.Video; v != nil && !seen[v.BVID] && !a.blockedDynamic(post) && !a.hiddenByProgress(*v) {
			videos = append(videos, snapshot(*v))
			seen[v.BVID] = true
		}
	}
	if len(videos) == 0 {
		a.toast("当前动态中没有可连播的视频")
		return
	}
	a.setQueue("动态连播", videos)
	a.playQueued(videos[0], true)
}

func (a *queueController) setQueue(source string, videos []media.Video) {
	a.resetShuffle()
	a.savedQueue = nil
	a.queueAudio = false
	a.queueOriginal = videos
	a.queueSource.Set(source)
	a.queueSort.Set("default")
	a.queue.Set(videos)
}

func (a *App) playQueued(v media.Video, open bool) {
	startAudio := a.queueAudio && queueIndex(a.queue.Peek(), v.ID) >= 0 && !a.tabs.HasVideo(v)
	id := a.openVideoTab(v)
	if startAudio {
		a.tabs.SetAudioOnly(id, true)
	}
	a.playQueueTab(id, open)
}

func (a *App) playQueueTab(id tabs.TabID, open bool) {
	a.tabs.SetDrawer(id, open, tabs.DrawerTabQueue)
	a.playTab(id, true)
}

// An explicit play/next command may reuse a paused or completed tab.
// Plain tab navigation goes through activate and preserves its intent.
func (a *App) playTab(id tabs.TabID, restart bool) {
	restart = restart || a.playIntent[id] == finished
	if restart {
		a.tabs.UpdateVideo(id, func(v *media.Video) { v.PositionSec = 0 })
	}
	a.playIntent[id] = resumeOnReturn
	a.focusTab(id, true)
	if id != a.tabs.PlayingID.Peek() {
		return
	}
	if restart && !(a.nextLoad != nil && a.nextLoad.media == nil && a.nextLoad.restart) {
		a.seek(0)
	}
	if a.playIntent[id] != resumeOnReturn || a.ctrl.Status.Peek() == player.Ended || a.ctrl.Status.Peek() == player.Paused {
		a.userPlay()
	}
}

func queueIndex(q []media.Video, id string) int {
	return slices.IndexFunc(q, func(v media.Video) bool { return v.ID == id })
}

// Keep a manually composed queue intact while an unrelated series plays.
func (a *App) defaultEpisodes(id tabs.TabID) []media.Video {
	if q := a.seasonQueue(id); len(q) > 0 && queueIndex(a.queue.Get(), a.video(id).ID) < 0 {
		return q
	}
	return nil
}

func (a *App) queueVideos() []media.Video {
	return a.queueForTab(a.tabs.PlayingID.Get())
}

func (a *App) queueForTab(id tabs.TabID) []media.Video {
	if q := a.defaultEpisodes(id); len(q) > 0 {
		return q
	}
	if q := a.queue.Get(); len(q) > 0 {
		return q
	}
	var q []media.Video
	for _, t := range a.tabs.Tabs.Get() {
		if t.Video != nil && !t.Sequence {
			q = append(q, *t.Video)
		}
	}
	return q
}

func (a *App) editableQueue() ([]media.Video, int) {
	q := a.queueVideos()
	if len(a.defaultEpisodes(a.tabs.PlayingID.Peek())) > 0 {
		a.setQueue("正片", q)
	} else if len(a.queue.Peek()) == 0 {
		a.setQueue("标签连播", q)
	}
	return slices.Clone(q), queueIndex(q, a.video(a.tabs.PlayingID.Peek()).ID) + 1
}

func (a *queueController) resetShuffle() { a.shuffleCurrent = ""; a.shuffleOrder = nil }

func (a *App) sortQueue(mode string) {
	q, start := a.editableQueue()
	a.resetShuffle()
	order := make(map[string]int, len(a.queueOriginal))
	for i, v := range a.queueOriginal {
		order[v.ID] = i
	}
	slices.SortStableFunc(q[start:], func(x, y media.Video) int {
		switch mode {
		case "short":
			return cmp.Compare(x.DurationSec, y.DurationSec)
		case "long":
			return cmp.Compare(y.DurationSec, x.DurationSec)
		case "reverse":
			return order[y.ID] - order[x.ID]
		default:
			return order[x.ID] - order[y.ID]
		}
	})
	a.queueSort.Set(mode)
	a.setEditedQueue(q)
}

func (a *App) playNextInQueue(videoID string) {
	q, start := a.editableQueue()
	a.resetShuffle()
	i := queueIndex(q, videoID)
	if i <= start {
		return
	}
	v := q[i]
	copy(q[start+1:i+1], q[start:i])
	q[start] = v
	a.queueSort.Set("default")
	a.setEditedQueue(q)
}

func (a *App) moveQueueItem(idx, delta int) {
	q, start := a.editableQueue()
	a.resetShuffle()
	j := idx + delta
	if idx < start || idx >= len(q) || j < start || j >= len(q) {
		return
	}
	q[idx], q[j] = q[j], q[idx]
	a.queueSort.Set("default")
	a.setEditedQueue(q)
}

func (a *App) removeQueueItem(idx int) {
	q, start := a.editableQueue()
	a.resetShuffle()
	if idx < start || idx >= len(q) {
		return
	}
	a.setEditedQueue(slices.Delete(q, idx, idx+1))
}

type nextVideo struct {
	video     media.Video
	tab       tabs.TabID
	leftCount int // Remaining unstarted tabs when wrapping back to the left.
}

func (a *App) tabFinished(t tabs.Tab) bool {
	v := t.Video
	return v != nil && !v.IsLive && (a.playIntent[t.ID] == finished || v.DurationSec > 0 && v.PositionSec >= v.DurationSec)
}

func (a *App) firstUnstartedTab() tabs.TabID {
	playing := a.tabs.PlayingID.Get()
	for _, t := range a.tabs.Tabs.Get() {
		if t.Video == nil || t.Sequence || t.ID == playing || t.Video.IsLive || t.Video.PositionSec > 0 || a.playIntent[t.ID] != resumeOnReturn {
			continue
		}
		return t.ID
	}
	return ""
}

// Explicit Next can resume a paused tab. Only auto-advance wraps to the left.
func (a *App) nextAt(id tabs.TabID, skip int, automatic bool) nextVideo {
	list := a.tabs.Tabs.Get()
	index := slices.IndexFunc(list, func(t tabs.Tab) bool { return t.ID == id })
	if index < 0 || list[index].Video == nil || skip < 0 {
		return nextVideo{}
	}
	t := list[index]
	if id == a.continuousTab {
		i := queueIndex(a.continuousVideos, t.Video.ID)
		if i >= 0 && i+1+skip < len(a.continuousVideos) {
			return nextVideo{video: a.continuousVideos[i+1+skip]}
		}
		return nextVideo{}
	}
	q := a.queue.Get()
	episodes := a.defaultEpisodes(id)
	if len(episodes) > 0 {
		q = episodes
	}
	mode := a.cfg.Get().Player.LoopMode
	if len(q) == 0 && (mode == "list" || mode == "shuffle") {
		q = a.queueVideos()
	}
	current := queueIndex(q, t.Video.ID)
	if current >= 0 {
		switch mode {
		case "list":
			if skip >= len(q) {
				return nextVideo{}
			}
			return nextVideo{video: q[(current+1+skip)%len(q)]}
		case "shuffle":
			// Keep the candidate stable across countdown reads.
			if len(q) < 2 || skip >= len(q)-1 {
				return nextVideo{}
			}
			if a.shuffleCurrent != t.Video.ID || len(a.shuffleOrder) != len(q)-1 {
				a.shuffleCurrent = t.Video.ID
				a.shuffleOrder = rand.Perm(len(q) - 1)
			}
			i := a.shuffleOrder[skip]
			if i >= current {
				i++
			}
			return nextVideo{video: q[i]}
		}
		upcoming := q[current+1:]
		if skip < len(upcoming) {
			return nextVideo{video: upcoming[skip]}
		}
		skip -= len(upcoming)
	}
	if len(episodes) > 0 {
		return nextVideo{}
	}
	var left nextVideo
	for step := 1; step < len(list); step++ {
		i := (index + step) % len(list)
		if i < index && !automatic {
			break
		}
		tab := list[i]
		if tab.Sequence || tab.Video == nil {
			continue
		}
		if automatic && (a.playIntent[tab.ID] == stayPaused || a.tabFinished(tab)) {
			continue
		}
		// A partially watched tab to the left is a stopping point the user left behind.
		if i < index && (tab.Video.IsLive || tab.Video.PositionSec > 0) {
			continue
		}
		// Reusing existing tabs can put already played items after the queue tail.
		if current >= 0 && queueIndex(a.queueOriginal, tab.Video.ID) >= 0 {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		if i > index {
			return nextVideo{video: *tab.Video, tab: tab.ID}
		}
		if left.leftCount == 0 {
			left.video, left.tab = *tab.Video, tab.ID
		}
		left.leftCount++
	}
	if left.leftCount > 0 {
		return left
	}
	if a.cfg.Get().Player.AutoPlayNext == "related" {
		v, _ := a.relatedNext(id, skip, automatic)
		return nextVideo{video: v}
	}
	return nextVideo{}
}

func (a *App) playNext(id tabs.TabID, n nextVideo) {
	if n.video.ID != "" && n.video.ID == a.video(id).ID {
		a.seek(0)
		a.userPlay()
		return
	}
	if id == a.continuousTab {
		a.replaceContinuous(n.video)
		return
	}
	if n.tab != "" {
		a.playTab(n.tab, false)
	} else if queueIndex(a.queue.Peek(), n.video.ID) >= 0 {
		a.playQueued(n.video, a.tabs.Drawer(id).Open)
	} else {
		a.playTab(a.openVideoTab(n.video), false)
	}
}

func durationLabel(v media.Video) string {
	return stamp(time.Duration(v.DurationSec * float64(time.Second)))
}
