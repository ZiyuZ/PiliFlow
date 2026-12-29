package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var configFilters = []mygo.FileFilter{{Name: "PiliFlow 配置", Extensions: []string{"toml"}}}

func (a *App) configTransfer(p theme.Palette) {
	open, busy := ui.NewSignal(false), ui.NewSignal(false)
	var source string
	var incoming store.Config
	mounted := true
	ui.OnCleanup(func() { mounted = false })

	load := func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "导入配置", Filters: configFilters})
		if err != nil {
			a.toast("无法打开文件选择窗口")
			return
		}
		if len(paths) == 0 {
			return
		}
		busy.Set(true)
		session := a.session
		go func() {
			cfg, err := store.LoadImport(paths[0])
			a.post(func() {
				if !mounted {
					return
				}
				busy.Set(false)
				if session != a.session || a.lifetime.Err() != nil {
					return
				}
				if err != nil {
					a.toast("无法导入，请选择有效的 PiliFlow 配置文件")
					return
				}
				source, incoming = filepath.Base(paths[0]), cfg
				open.Set(true)
			})
		}()
	}
	a.settingRow("导入与导出", "迁移外观、播放偏好、快捷键和屏蔽规则等设置。不会迁移标签页、书签或观看历史。", func() {
		ui.Button("导入配置").Disabled(busy.Get).OnClick(load)
		ui.Button("导出配置").Disabled(busy.Get).OnClick(func() {
			source = ""
			open.Set(true)
		})
	})
	w.DialogFrame(p, open, "配置迁移", 442, 14, func(_ ui.Element, p theme.Palette) {
		close := func() { open.Set(false) }
		importing := source != ""
		title, action := "导出配置", "选择保存位置"
		if importing {
			title, action = "导入配置", "应用配置"
		}
		w.DialogTitle(title, "关闭", close, nil)
		accounts := ui.NewSignal(false)
		if importing {
			ui.Text(source).TooltipTruncated().Style(theme.Body, s.Width(s.Fill), s.MaxLines(1), s.FontWeight(600))
			ui.Text("将替换当前设置，包括快捷键和屏蔽规则。保留本机账号、登录状态和观看记录。").Style(theme.Body, s.Width(s.Fill))
			if a.cfg.Peek().Player.Incognito && !incoming.Player.Incognito {
				ui.Text("此配置会关闭无痕模式。").Style(theme.Body, s.TextColor(p.Danger))
			}
			if len(incoming.Profiles)+len(incoming.FavoriteRules) > 0 {
				accounts.Set(true)
				ui.Checkbox(accounts, fmt.Sprintf("合并 %d 个账号和 %d 条收藏夹整理规则", len(incoming.Profiles), len(incoming.FavoriteRules)))
				ui.Text("同一收藏夹使用导入的规则。新设备上需要重新登录。").Style(theme.Caption, s.Width(s.Fill), s.TextColor(p.TextMuted))
			}
		} else {
			ui.Text("配置文件中会保留你的屏蔽列表和自定义规则，分享前请留意个人信息。").Style(theme.Body, s.Width(s.Fill))
			ui.Checkbox(accounts, "包含账号信息")
			ui.Text("勾选后包含账号昵称、UID 和收藏夹整理规则。登录凭据与第三方令牌始终留在本机。").Style(theme.Caption, s.Width(s.Fill), s.TextColor(p.TextMuted))
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Spacer()
			ui.Button("取消").OnClick(close)
			ui.PrimaryButton(action).OnClick(func() {
				include := accounts.Peek()
				if importing {
					close()
					a.applyImportedConfig(incoming, include)
				} else if a.exportConfig(include) {
					close()
				}
			})
		})
	})
}

func (a *App) exportConfig(accounts bool) bool {
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: "导出配置", DefaultPath: "PiliFlow.toml", Filters: configFilters})
	if err != nil {
		a.toast("无法打开保存窗口")
		return false
	}
	if path == "" {
		return false
	}
	if filepath.Ext(path) == "" {
		path += ".toml"
	}
	if strings.EqualFold(filepath.Clean(path), filepath.Clean(a.path)) {
		a.toast("请选择其他文件，避免覆盖正在使用的配置")
		return false
	}
	cfg := a.cfg.Peek().Clone()
	if !accounts {
		cfg.Profiles, cfg.FavoriteRules = nil, nil
	} else if auth := a.auth.Peek(); auth.IsSignedIn() {
		saveAccountInfo(&cfg, auth.Account)
	}
	a.finish(func() {
		err := store.Save(path, cfg)
		a.post(func() {
			if a.lifetime.Err() != nil {
				return
			}
			if err != nil {
				a.toast("导出配置失败 · " + err.Error())
				return
			}
			a.toast("已导出配置 · " + filepath.Base(path))
		})
	})
	return true
}

func (a *App) applyImportedConfig(incoming store.Config, accounts bool) {
	a.change(func(c *store.Config) {
		if accounts {
			for _, profile := range incoming.Profiles {
				uid, err := strconv.ParseInt(profile.UID, 10, 64)
				if err == nil && uid > 0 && !slices.ContainsFunc(c.Profiles, func(p store.Profile) bool { return p.UID == profile.UID }) {
					c.Profiles = append(c.Profiles, profile)
				}
			}
			for _, rule := range incoming.FavoriteRules {
				if rule.UID != "" && rule.FolderID > 0 {
					replaceFolderRule(c, rule)
				}
			}
		}
		incoming.Profiles, incoming.FavoriteRules = c.Profiles, c.FavoriteRules
		*c = incoming
	})
	a.resetRate()
	a.toast("已应用配置")
}
