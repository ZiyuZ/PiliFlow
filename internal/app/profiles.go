package app

import (
	"errors"
	"slices"
	"strconv"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) accountSwitcher(p theme.Palette, auth AuthSnapshot) {
	if auth.IsSignedIn() {
		a.settingRow("添加账号", "切换账号会保留当前登录状态。退出登录会移除该账号的本机凭据。", func() {
			ui.Button("添加账号").Disabled(a.profileBusy.Get).OnClick(func() { a.switchProfile("") })
		})
	}
	ui.Dynamic(func() {
		for _, profile := range a.cfg.Get().Profiles {
			if profile.UID == "" || profile.UID == auth.Account.UID {
				continue
			}
			a.settingRow(profile.Name, "UID "+profile.UID, func() {
				ui.Button("切换").Disabled(a.profileBusy.Get).OnClick(func() { a.switchProfile(profile.UID) })
				ui.Button("移除").Disabled(a.profileBusy.Get).Style(s.TextColor(p.Danger)).OnClick(w.ConfirmDialog(p, "移除账号", "将退出「"+profile.Name+"」并移除本机凭据。共用此 Cookie 的浏览器也可能退出。", func() { a.removeProfile(profile.UID) }))
			})
		}
	})
}

func (a *App) removeProfile(uid string) {
	profiles := a.cfg.Peek().Profiles
	if uid == "" || !slices.ContainsFunc(profiles, func(p store.Profile) bool { return p.UID == uid }) {
		return
	}
	// logout handles the active session. A saved profile can be a copy of it.
	active := a.auth.Peek().Account.UID == uid
	a.profileBusy.Set(true)
	a.finish(func() {
		var saved bili.AuthCookies
		var readErr error
		if !active {
			saved, _, readErr = bili.LoadProfile(uid)
		}
		// A damaged credential must still be removable.
		err := bili.ClearProfile(uid)
		a.post(func() {
			a.profileBusy.Set(false)
			if a.lifetime.Err() != nil {
				return
			}
			if readErr != nil && readErr != bili.ErrLoginUpgrade {
				a.toast("无法读取旧凭据，未能通知哔哩哔哩退出登录")
			} else if !active {
				a.revokeLogin(saved)
			}
			if err != nil {
				a.toast("未能删除本机保存的登录凭据，请重试")
				return
			}
			a.change(func(c *store.Config) {
				c.Profiles = slices.DeleteFunc(c.Profiles, func(p store.Profile) bool { return p.UID == uid })
			})
		})
	})
}

func (a *App) switchProfile(uid string) {
	if a.profileBusy.Peek() || a.bili == nil {
		return
	}
	current, ctx, cookies := a.auth.Peek(), a.session, a.bili.Cookies()
	a.profileBusy.Set(true)
	go func() {
		var next, expired bili.AuthCookies
		var info bili.Account
		var err error
		if uid != "" {
			var ok bool
			next, ok, err = bili.LoadProfile(uid)
			if err == bili.ErrLoginUpgrade {
				expired = next
				err = bili.ClearProfile(uid)
			}
			if err == nil && !ok {
				// Imported profiles carry a display name and UID only.
				uid = ""
			}
			if err == nil && ok {
				client := bili.NewClient()
				client.SetCookies(next)
				info, err = client.FetchAccount(ctx)
				if err == nil && strconv.FormatInt(info.UID, 10) != uid {
					err = errors.New("账号不匹配")
				}
			}
		}
		if err == nil && current.IsSignedIn() && ctx.Err() == nil {
			err = bili.SaveProfile(current.Account.UID, cookies)
		}
		a.post(func() {
			a.profileBusy.Set(false)
			if expired.SESSDATA != "" {
				a.revokeLogin(expired)
			}
			if ctx.Err() != nil || a.auth.Peek().Account.UID != current.Account.UID {
				return
			}
			if err != nil {
				a.toast("无法切换账号，请检查网络或重新登录")
				return
			}
			if current.IsSignedIn() {
				a.change(func(c *store.Config) {
					saveAccountInfo(c, current.Account)
				})
			}
			if uid == "" {
				a.addingAccount.Set(true)
				a.loginOpen.Set(true)
				return
			}
			a.changeSession(next)
			a.showAccount(info)
			a.toast("已切换至 " + info.Name)
		})
	}()
}

func saveAccountInfo(c *store.Config, account accountInfo) {
	entry := store.Profile{UID: account.UID, Name: account.Name}
	if i := slices.IndexFunc(c.Profiles, func(p store.Profile) bool { return p.UID == entry.UID }); i >= 0 {
		c.Profiles[i] = entry
	} else {
		c.Profiles = append(c.Profiles, entry)
	}
}
