package app

import (
	"maps"
	"slices"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
)

const openedLimit = 500

// Explicit opens include reused tabs. Restoring a session or just switching
// tabs must not move a video to the front.
func (a *App) openVideoTab(v media.Video) tabs.TabID {
	id := a.tabs.OpenVideo(v, false)
	a.recordOpened(a.video(id))
	return id
}

func (a *App) reopenClosed() {
	if id, ok := a.tabs.ReopenClosed(); ok {
		a.recordOpened(a.video(id))
		a.activate(id)
	}
}

func openedIndex(list []store.OpenedVideo, id string) int {
	return slices.IndexFunc(list, func(x store.OpenedVideo) bool {
		return x.VideoID() == id
	})
}

// Never mutate a published slice or map. The session writer can still be
// serializing the previous snapshot on another thread.
func (a *App) replaceOpened(uid string, entries []store.OpenedVideo) {
	if auth := a.auth.Peek(); auth.IsBooting() || auth.Account.UID != uid || a.cfg.Peek().Player.Incognito {
		return
	}
	all := maps.Clone(a.opened.Peek())
	if len(entries) == 0 {
		delete(all, uid)
	} else {
		all[uid] = entries[:min(len(entries), openedLimit)]
	}
	a.opened.Set(all)
}

func (a *App) recordOpened(v media.Video) {
	if !a.canRecordHistory() || v.IsLive || v.LocalPath != "" || !v.IsOnlineVideo() {
		return
	}
	uid := a.historyUID
	list := a.opened.Peek()[uid]
	entry := store.OpenedVideo{RecentVideo: store.NewRecentVideo(v), OpenedAt: time.Now().Unix()}
	key := entry.VideoID()
	if key == "" {
		return
	}
	entry.Watched = queueIndex(a.history, key) >= 0
	next := make([]store.OpenedVideo, 1, min(len(list)+1, openedLimit))
	if i := openedIndex(list, key); i >= 0 {
		old := list[i]
		entry.Watched = entry.Watched || old.Watched
		if entry.Title == "" || entry.Title == key && old.Title != "" {
			entry.RecentVideo = old.RecentVideo
		}
		next = append(next, list[:i]...)
		list = list[i+1:]
	}
	next[0] = entry
	next = append(next, list[:min(len(list), openedLimit-len(next))]...)
	a.replaceOpened(uid, next)
}

// Resolve a season link to its actual episode in place. Loading details must
// neither mark it watched nor recreate a row removed while the request ran.
func (a *App) refreshOpened(v media.Video, original string, played bool) {
	if !a.canRecordHistory() || v.IsLive || !v.IsOnlineVideo() {
		return
	}
	uid := a.historyUID
	list := a.opened.Peek()[uid]
	i := openedIndex(list, original)
	if i < 0 {
		return
	}
	entry := list[i]
	entry.RecentVideo = store.NewRecentVideo(v)
	entry.Watched = entry.Watched || played
	key := entry.VideoID()
	if entry == list[i] {
		return
	}
	next := slices.Clone(list)
	if key != original {
		if j := openedIndex(list, key); j >= 0 {
			entry.Watched = entry.Watched || list[j].Watched
			entry.OpenedAt = max(entry.OpenedAt, list[j].OpenedAt)
			k := max(i, j)
			next = slices.Delete(next, k, k+1)
			i = min(i, j)
		}
	}
	next[i] = entry
	a.replaceOpened(uid, next)
}

func (a *App) deleteOpened(uid, key string) {
	list := a.opened.Peek()[uid]
	if i := openedIndex(list, key); i >= 0 {
		a.replaceOpened(uid, slices.Delete(slices.Clone(list), i, i+1))
	}
}
