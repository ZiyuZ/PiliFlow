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
		a.settingRow("添加账号", "切换前将当前登录保存在 Windows 凭据管理器。退出登录会移除当前账号。", func() {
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
				ui.Button("移除").Disabled(a.profileBusy.Get).Style(s.TextColor(p.Danger)).OnClick(w.ConfirmDialog(p, "移除账号", "将移除「"+profile.Name+"」在本机保存的登录凭据。", func() { a.removeProfile(profile.UID) }))
			})
		}
	})
}

func (a *App) removeProfile(uid string) {
	profiles := a.cfg.Peek().Profiles
	if uid == "" || !slices.ContainsFunc(profiles, func(p store.Profile) bool { return p.UID == uid }) {
		return
	}
	a.change(func(c *store.Config) {
		c.Profiles = slices.DeleteFunc(c.Profiles, func(p store.Profile) bool { return p.UID == uid })
	})
	a.finish(func() {
		if err := bili.ClearProfile(uid); err != nil {
			a.post(func() { a.toast("系统凭据移除失败") })
		}
	})
}

func (a *App) switchProfile(uid string) {
	if a.profileBusy.Peek() || a.bili == nil {
		return
	}
	current, ctx, cookies := a.auth.Peek(), a.session, a.bili.Cookies()
	a.profileBusy.Set(true)
	go func() {
		var next bili.AuthCookies
		var info bili.Account
		var err error
		if uid != "" {
			var ok bool
			next, ok, err = bili.LoadProfile(uid)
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
