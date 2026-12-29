package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/bangumi"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const bangumiSecret = "bangumi.auth"

func bangumiSecrets() mygo.SecretsModule { return mygo.Secrets.Service("io.github.ziyuz.piliflow") }

func loadBangumiAccount(context.Context) (*bangumi.Account, error) {
	data, err := bangumiSecrets().Get(bangumiSecret)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return nil, nil
	}
	var account bangumi.Account
	if err != nil || json.Unmarshal(data, &account) != nil || account.Username == "" || account.Token == "" {
		return nil, errors.New("无法读取 Bangumi 令牌，请重新连接")
	}
	return &account, nil
}

func disconnectBangumi(context.Context) (*bangumi.Account, error) {
	err := bangumiSecrets().Delete(bangumiSecret)
	if err != nil && !errors.Is(err, mygo.ErrSecretNotFound) {
		return nil, errors.New("未能删除本机保存的 Bangumi 令牌")
	}
	return nil, nil
}

func (a *App) updateBangumiAccount(run func(context.Context) (*bangumi.Account, error)) {
	g := a.bgm
	if g.busy.Peek() {
		return
	}
	g.busy.Set(true)
	fetchPlayback(a, a.lifetime, run, func(account *bangumi.Account, err error) {
		g.busy.Set(false)
		if err != nil {
			a.toast(err.Error())
		} else {
			if account == nil && a.cfg.Peek().Bangumi.AutoMark {
				a.change(func(c *store.Config) { c.Bangumi.AutoMark = false })
			}
			g.cached = nil
			g.account.Set(account)
		}
		g.ready.Set(true)
	})
}

func (a *App) bangumiSettings(p theme.Palette) {
	g := a.bgm
	a.settingsToggle("启用 Bangumi", "在番剧和国创简介中显示评分与排名。向 Bangumi 查询片名或条目编号，无痕模式下暂停查询和同步。", func(c *store.Config) *bool { return &c.Bangumi.Enabled })
	conditionalSettings(func() bool { return a.cfg.Get().Bangumi.Enabled }, func() {
		ui.DynamicOn(g.account.Get, func(account *bangumi.Account) {
			if account != nil {
				name := account.Nickname
				if name == "" {
					name = account.Username
				}
				a.settingRow("已连接 · "+name, "断开连接将删除本机保存的令牌。", func() {
					ui.Button("断开连接").Disabled(g.busy.Get).OnClick(w.ConfirmDialog(p, "断开连接", "将删除本机保存的 Bangumi 访问令牌。", func() { a.updateBangumiAccount(disconnectBangumi) }))
				})
				a.settingsToggle("看完后自动标记", "仅为「在看」的番剧标记已看完的正片。集数不明确时跳过，整季状态保持不变。", func(c *store.Config) *bool { return &c.Bangumi.AutoMark })
				return
			}
			open := ui.NewSignal(false)
			a.settingRow("Bangumi 账号", "无需登录即可查看评分。连接后可标记「想看」「在看」和「看过」。", func() {
				ui.Button("连接账号").Disabled(g.busy.Get).OnClick(func() { open.Set(true) })
			})
			w.DialogFrame(p, open, "连接 Bangumi 账号", 430, 16, func(panel ui.Element, p theme.Palette) {
				panel.Style(s.TextColor(p.Text))
				w.DialogTitle("连接 Bangumi", "关闭连接窗口", func() { open.Set(false) }, nil)
				ui.Text("在 Bangumi 生成个人访问令牌，粘贴到下方。令牌仅保存在 Windows 凭据管理器中。").Style(theme.Body, s.TextColor(p.TextSecondary))
				token := ui.NewSignal("")
				ui.TextInput(token).Password(true).Label("Bangumi 访问令牌").Placeholder("个人访问令牌").Style(s.Width(s.Fill))
				ui.Row().Style(s.Align(s.Center), s.Width(s.Fill)).Children(func() {
					ui.Button("获取令牌").OnClick(func() {
						if mygo.Shell.OpenExternal("https://next.bgm.tv/demo/access-token") != nil {
							a.toast("无法打开浏览器")
						}
					})
					ui.Spacer()
					ui.PrimaryButton("验证并连接").Disabled(func() bool { return g.busy.Get() || strings.TrimSpace(token.Get()) == "" }).OnClick(func() {
						raw := strings.TrimSpace(token.Peek())
						token.Set("")
						client := g.client
						a.updateBangumiAccount(func(ctx context.Context) (*bangumi.Account, error) {
							user, err := client.Me(ctx, raw)
							if err != nil {
								return nil, err
							}
							data, err := json.Marshal(user)
							if err != nil || bangumiSecrets().Set(bangumiSecret, data) != nil {
								return nil, errors.New("无法保存 Bangumi 令牌")
							}
							return &user, nil
						})
					})
				})
			})
		})
	})
}
