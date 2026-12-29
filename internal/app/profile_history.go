package app

import (
	"maps"
	"slices"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
)

// The active history stays in the session's top-level fields. Inactive
// histories are immutable until that identity becomes active again.
func (a *App) selectHistoryOwner(uid string) {
	if a.historyUID == uid {
		return
	}
	histories := maps.Clone(a.otherHistories)
	if histories == nil {
		histories = make(map[string]store.SessionHistory)
	}
	histories[a.historyUID] = a.saveHistory()
	next := histories[uid]
	next.RecentUID = uid
	delete(histories, uid)
	a.otherHistories = histories
	a.restoreHistory(next)
}

func (a *App) saveHistory() store.SessionHistory {
	if a.cfg.Peek().Player.Incognito {
		return a.savedHistory
	}
	h := store.SessionHistory{
		Parts: maps.Clone(a.parts), DynamicBaseline: a.dynamicBaseline,
		DynamicMarks:  slices.Clone(a.dynamicMarks),
		SearchHistory: a.searchHistory.Peek(),
	}
	a.captureRecent(&h)
	if q := a.savedQueue; q != nil && a.startedTab != a.continuousTab && a.startedTab != "" && a.startedTab == a.tabs.PlayingID.Peek() && !a.paused.Peek() {
		v := a.video(a.startedTab)
		if v.ID != "" && (q.Current == v.ID || queueIndex(a.queue.Peek(), v.ID) >= 0) {
			cursor := store.QueueCursor{Current: v.ID, CID: v.CID, PartIndex: v.PartIndex}
			if a.ctrl.Status.Peek() != player.Ended {
				cursor.PositionSec = a.ctrl.Position.Peek().Seconds()
			}
			if cursor != q.QueueCursor {
				// The writer may still be encoding the last cursor. Share only immutable items.
				updated := *q
				updated.QueueCursor = cursor
				a.savedQueue = &updated
			}
		}
	}
	h.Queue = a.savedQueue
	a.savedHistory = h
	return h
}

func (a *App) restoreHistory(h store.SessionHistory) {
	a.savedHistory = h
	a.startedTab = ""
	a.openedQuery.Set("")
	a.onlyUnwatched.Set(false)
	a.unfinished.Set(false)
	a.dynamicBaseline = h.DynamicBaseline
	a.dynamicMarks = slices.Clone(h.DynamicMarks)
	a.searchHistory.Set(h.SearchHistory)
	a.parts = maps.Clone(h.Parts)
	a.restoreRecent(h)
	if q := h.Queue; q != nil && !a.cfg.Peek().Player.Incognito {
		videos := make([]tabs.VideoSnapshot, 0, len(q.Videos))
		for _, item := range q.Videos {
			videos = append(videos, savedSnapshot(item))
		}
		a.setQueue("临时队列", videos)
		a.savedQueue = q
	} else {
		a.setQueue("", nil)
	}
}

func savedVideo(v tabs.VideoSnapshot) store.SavedVideo {
	return store.SavedVideo{RecentVideo: recentMetadata(v), ID: v.ID, LocalPath: v.LocalPath, RoomID: v.RoomID}
}

func savedSnapshot(item store.SavedVideo) tabs.VideoSnapshot {
	v := recentSnapshot(item.RecentVideo)
	v.ID, v.LocalPath, v.RoomID, v.IsLive = item.ID, item.LocalPath, item.RoomID, item.RoomID > 0
	return v
}

// Only an explicit edit makes a list persistent. Tab order, live feeds
// and untouched server playlists should keep following their own sources.
func (a *App) setEditedQueue(videos []tabs.VideoSnapshot) {
	if len(videos) == 0 {
		a.setQueue("", nil)
		return
	}
	if a.queueSource.Peek() == "标签连播" {
		a.queueSource.Set("临时队列")
	}
	saved := &store.SavedQueue{}
	for _, v := range videos {
		if v.ID == "" || strings.Contains(v.LocalPath, "://") || strings.Contains(v.ID, "://") {
			continue
		}
		saved.Videos = append(saved.Videos, savedVideo(v))
	}
	if len(saved.Videos) == 0 || a.cfg.Peek().Player.Incognito {
		a.savedQueue = nil
	} else {
		if prev := a.savedQueue; prev != nil && queueIndex(videos, prev.Current) >= 0 {
			saved.QueueCursor = prev.QueueCursor
		}
		a.savedQueue = saved
	}
	a.queue.Set(videos)
}

func (a *App) openQueue(q []tabs.VideoSnapshot) {
	if len(q) == 0 {
		return
	}
	id := a.tabs.PlayingID.Peek()
	var jump bili.LinkTarget
	if id == "" || queueIndex(q, a.video(id).ID) < 0 {
		v := q[0]
		if saved := a.savedQueue; saved != nil && saved.Current != "" {
			if i := queueIndex(q, saved.Current); i >= 0 {
				v = q[i]
				v.PartIndex, v.CID, v.PositionSec = saved.PartIndex, saved.CID, saved.PositionSec
			}
		}
		id = a.openVideoTab(v)
		// OpenVideo reuses an existing tab even when it shows a different part.
		if v.BVID != "" && !v.IsPGC && a.video(id).PartIndex != v.PartIndex {
			jump = bili.LinkTarget{Part: v.PartIndex + 1, Seconds: int(v.PositionSec), Timed: true}
		}
	}
	a.tabs.UpdateVideo(id, func(v *tabs.VideoSnapshot) { v.DrawerOpen = true; v.DrawerTab = tabs.DrawerTabQueue })
	if jump.Timed {
		a.activateLinkedVideo(id, jump)
		return
	}
	a.focusTab(id, true)
}
