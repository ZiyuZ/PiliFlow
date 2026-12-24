package app

import (
	"errors"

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
	a.stopDynamicUpdates()
	a.auth.Set(AuthSnapshot{Status: AuthExpired, Reason: "登录已过期，请重新登录"})
	return true
}
