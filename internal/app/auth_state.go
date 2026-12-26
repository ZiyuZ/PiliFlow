package app

import (
	"errors"
	"sync/atomic"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
)

type AuthStatus uint8

const (
	AuthBooting AuthStatus = iota
	AuthGuest
	AuthSignedIn
	AuthExpired
)

type AuthSnapshot struct {
	Status  AuthStatus
	Account accountInfo
	Reason  string
}

func (s AuthSnapshot) IsSignedIn() bool     { return s.Status == AuthSignedIn }
func (s AuthSnapshot) IsBooting() bool      { return s.Status == AuthBooting }
func (s AuthSnapshot) CanWatchLater() bool  { return s.IsSignedIn() }
func (s AuthSnapshot) CanDynamic() bool     { return s.IsSignedIn() }
func (s AuthSnapshot) CanFavorites() bool   { return s.IsSignedIn() }
func (s AuthSnapshot) CanSyncHistory() bool { return s.IsSignedIn() }

func (s AuthSnapshot) canBrowse(sec tabs.BrowseSection) bool {
	switch sec {
	case tabs.SectionMessages:
		return s.IsSignedIn()
	case tabs.SectionDynamic:
		return s.CanDynamic()
	case tabs.SectionFavorites:
		return s.CanFavorites()
	case tabs.SectionWatchLater:
		return s.CanWatchLater()
	case tabs.SectionHistory:
		return s.CanSyncHistory()
	}
	return true
}

func (a *App) expireAuth(err error) bool {
	var api *bili.APIError
	if !errors.As(err, &api) || api.Code != -101 {
		return false
	}
	a.article.Set(bili.LinkTarget{})
	a.dynamicMarks = nil
	a.stopDynamicUpdates()
	a.inbox.reset()
	a.resetCloudRules()
	a.social.reset()
	a.closeDynamicComments()
	for _, sec := range []tabs.BrowseSection{tabs.SectionHistory, tabs.SectionFavorites, tabs.SectionDynamic, tabs.SectionWatchLater} {
		if f := a.feeds[sec]; f != nil {
			f.reset()
		}
	}
	a.libraryGen++
	a.pauseGen++
	a.libraryBusy.Set(false)
	if a.folderRequest != nil {
		a.folderRequest()
		a.folderRequest = nil
	}
	a.setWatchLater(nil)
	a.watchLaterCount.Set(-1)
	a.favoritesCount.Set(-1)
	a.selectHistoryOwner("")
	a.libraryFeed.reset()
	a.libraryKind.Set(0)
	if a.bili != nil && a.bili.IsLoggedIn() {
		atomic.AddUint64(&a.authGen, 1)
		c := a.bili.Cookies()
		a.bili.SetCookies(bili.AuthCookies{Buvid3: c.Buvid3, Buvid4: c.Buvid4, BNut: c.BNut})
	}
	a.auth.Set(AuthSnapshot{Status: AuthExpired, Reason: "登录已过期，请重新登录"})
	return true
}
