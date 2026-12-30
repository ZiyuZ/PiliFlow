package app

import (
	"slices"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/filter"
	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
)

func (a *App) filterEngine() *filter.Engine {
	if a.compiledFilter == nil {
		return nil
	}
	return a.compiledFilter.Get()
}
func (a *App) filteredCard(scope filter.Scope, v media.Video, item bili.VideoItem, hideWatched bool) bool {
	if hideWatched && a.hiddenByProgress(item) {
		return true
	}
	if scope != filter.ScopeHome {
		return a.blockedIn(scope, v, item.HomeLikePct)
	}
	a.filterVersion.Get()
	followed := item.Followed
	if u := a.social.authors[v.AuthorMID]; u != nil {
		if u.version != 0 {
			followed = u.followed.Get()
		} else {
			followed = followed || u.followed.Get()
		}
	}
	return a.dismissedBVIDs[videoKey(v)] || a.filterEngine().MatchVideo(scope, filter.VideoInput{BVID: v.BVID, Title: v.Title, Author: v.Author, AuthorMID: v.AuthorMID, DurationSec: v.DurationSec, HomeLikePct: item.HomeLikePct, Views: item.Views, Region: item.Region, Followed: followed})
}

func (a *App) blockedIn(scope filter.Scope, v media.Video, likePct *float64) bool {
	a.filterVersion.Get()
	return a.dismissedBVIDs[videoKey(v)] || a.filterEngine().MatchVideo(scope, filter.VideoInput{BVID: v.BVID, Title: v.Title, Author: v.Author, AuthorMID: v.AuthorMID, DurationSec: v.DurationSec, HomeLikePct: likePct})
}

func (a *App) blocked(v media.Video) bool { return a.blockedIn(filter.ScopeHome, v, nil) }
func feedScope(sec tabs.BrowseSection) filter.Scope {
	switch sec {
	case tabs.SectionHome:
		return filter.ScopeHome
	case tabs.SectionHot:
		return filter.ScopeHot
	}
	return ""
}

func videoKey(v media.Video) string {
	if v.BVID != "" {
		return v.BVID
	}
	return v.ID
}

func (a *App) dismissVideo(v media.Video) {
	key := videoKey(v)
	if len(a.dismissedBVIDs) >= 500 && !a.dismissedBVIDs[key] {
		for old := range a.dismissedBVIDs {
			delete(a.dismissedBVIDs, old)
			break
		}
	}
	a.dismissedBVIDs[key] = true
	a.filterVersion.Set(a.filterVersion.Peek() + 1)
}

type authorField func(*store.FilterConfig) *[]store.BlockedAuthor

func videoAuthors(f *store.FilterConfig) *[]store.BlockedAuthor   { return &f.BlockedAuthors }
func commentUsers(f *store.FilterConfig) *[]store.BlockedAuthor   { return &f.CommentBlockUsers }
func dynamicAuthors(f *store.FilterConfig) *[]store.BlockedAuthor { return &f.DynamicBlockAuthors }

func (a *App) blockUser(mid int64, name string, field authorField, msg string) {
	if mid <= 0 {
		return
	}
	a.change(func(c *store.Config) {
		list := field(&c.Filter)
		if !slices.ContainsFunc(*list, func(u store.BlockedAuthor) bool { return u.MID == mid }) {
			*list = append(slices.Clip(*list), store.BlockedAuthor{MID: mid, Name: name})
		}
	})
	a.toast(msg)
}

func (a *App) blockAuthor(mid int64, name string) {
	a.blockUser(mid, name, videoAuthors, "已在本机屏蔽该 UP 主")
}

func (a *App) blockCommentUser(mid int64, name string) {
	a.blockUser(mid, name, commentUsers, "已屏蔽该用户的评论")
}

func (a *App) blockDynamicAuthor(mid int64, name string) {
	a.blockUser(mid, name, dynamicAuthors, "已在动态中屏蔽该 UP 主")
}

func addUnique(list *[]string, v string) {
	if !slices.ContainsFunc(*list, func(s string) bool { return strings.EqualFold(s, v) }) {
		*list = append(slices.Clip(*list), v)
	}
}

func (a *App) blockVideo(bvid string) {
	a.change(func(c *store.Config) { addUnique(&c.Filter.BlockedBVIDs, bvid) })
	a.toast("已屏蔽该视频")
}
