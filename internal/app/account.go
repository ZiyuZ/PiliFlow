package app

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type accountInfo struct {
	Name, UID            string
	AvatarURL            string
	Level                int
	VIP                  string
	Following, Followers int
	Coins                float64
}

func (info accountInfo) displayName() string { return fmt.Sprintf("%s · Lv%d", info.Name, info.Level) }

func accountAvatar(p theme.Palette, auth AuthSnapshot, size s.Length) {
	if auth.IsSignedIn() {
		w.Avatar(p, auth.Account.AvatarURL, auth.Account.Name, size, s.BorderWidth(1.5), s.BorderColor(p.Accent))
		return
	}
	w.Avatar(p, "", "", size, s.Background(p.TabHoverBg))
}

func (a *App) logoutButton(p theme.Palette) {
	w.ActionButton(ui.Button(""), w.LogOut, "退出登录").Disabled(a.profileBusy.Get).Style(s.TextColor(p.Danger), s.Hover(s.Background(p.DangerHover), s.TextColor(p.OverlayText))).OnClick(w.ConfirmDialog(p, "退出登录", "将注销本次登录并删除本机凭据。共用此 Cookie 的浏览器也可能退出。", a.logout))
}

func (a *App) accountSettings(p theme.Palette) {
	ui.DynamicOn(a.auth.Get, func(auth AuthSnapshot) {
		info := auth.Account
		ui.Row().Style(s.Width(s.Fill), s.Padding(16), s.Gap(12)).Children(func() {
			accountAvatar(p, auth, 44)
			if auth.IsBooting() {
				ui.Text("正在读取账号…")
				return
			}
			if !auth.IsSignedIn() {
				label := "尚未登录"
				if auth.Reason != "" {
					label = auth.Reason
				}
				ui.Text(label).Style(theme.Body)
				ui.Spacer()
				w.ActionButton(ui.PrimaryButton(""), w.LogIn, "立即登录").Disabled(a.profileBusy.Get).OnClick(func() { a.loginOpen.Set(true) })
				return
			}
			ui.Column().Style(s.Gap(4)).Children(func() {
				ui.Text(info.displayName()).Style(theme.Body, s.FontWeight(600))
				ui.Text("UID "+info.UID).Style(theme.Caption, s.TextColor(p.TextMuted))
			})
			ui.Spacer()
			a.logoutButton(p)
		})
		if !auth.IsBooting() {
			a.accountSwitcher(p, auth)
		}
	})
}

func (a *App) accountDialog(p theme.Palette) {
	w.DialogFrame(p, a.loginOpen, "哔哩哔哩账号", 420, 16, func(panel ui.Element, p theme.Palette) {
		ui.OnCleanup(func() { a.addingAccount.Set(false) })
		window := ui.Current().Size()
		panel.Style(s.MaxHeight(s.Percent(94)), s.When(func() bool { return window.Get().Height < 540 }, s.Padding(14, 22)), s.When(func() bool { return a.auth.Get().IsSignedIn() && !a.addingAccount.Get() }, s.Width(380)))
		closeButton := func() {
			w.IconButton(w.X, "关闭账号弹窗", func() { a.loginOpen.Set(false) }, s.TextColor(p.TextMuted), s.Radius(theme.RadiusSM))
		}
		ui.ScrollView().Style(s.Width(s.Fill), s.MinHeight(0), s.Gap(16), s.When(func() bool { return window.Get().Height < 540 }, s.Gap(9))).Children(func() {
			ui.DynamicOn(a.auth.Get, func(auth AuthSnapshot) {
				if auth.IsSignedIn() && !a.addingAccount.Peek() {
					a.profile(p, auth, closeButton)
					return
				}
				ui.Row().Style(s.Width(s.Fill)).Children(func() {
					ui.Text("登录哔哩哔哩").Style(s.FontSize(18), s.FontWeight(700), s.TextColor(p.Text))
					ui.Spacer()
					closeButton()
				})
				if auth.IsBooting() {
					ui.Text("正在读取账号…").Style(theme.Body, s.TextColor(p.TextMuted))
					return
				}
				if auth.Status == AuthExpired {
					ui.Text(auth.Reason).Style(theme.Body, s.TextColor(p.Danger))
				} else if auth.Reason != "" {
					w.StateCard(p, w.User, "账号信息读取失败", "请检查网络连接。若登录已过期，请退出后重新扫码。", "重试", func() { a.loadAccount(true) })
					a.logoutButton(p)
					return
				}
				method := ui.NewSignal(0)
				w.SegmentedControl(p, []string{"扫码登录", "短信登录", "Cookie 登录"}, method.Get, method.Set, 374)
				ui.DynamicOn(method.Get, func(i int) {
					if i == 2 {
						raw := ui.NewSignal("")
						ui.TextInput(raw).Password(true).Label("Cookie").Placeholder("粘贴浏览器 Cookie（需包含 SESSDATA）…").Style(s.Width(s.Fill))
						ui.PrimaryButton("验证并登录").OnClick(func() {
							if a.cookieLogin(raw.Peek()) {
								raw.Set("")
							}
						})
						return
					}
					if i == 0 {
						a.liveQR(p)
					} else {
						a.smsLogin(p)
					}
				})
				ui.Text("登录凭据保存在 Windows 凭据管理器中").Style(theme.Micro, s.TextColor(p.TextMuted))
			})
		})
	})
}

// Each timer belongs to its mounted form and stops when the form disappears.
func countdown(seconds int) (*ui.Signal[int], func()) {
	ctx := ui.Current()
	left := ui.NewSignal(0)
	var stop func()
	cancel := func() {
		if stop != nil {
			stop()
			stop = nil
		}
	}
	ui.OnCleanup(cancel)
	start := func() {
		cancel()
		deadline := ctx.Now().Add(time.Duration(seconds) * time.Second)
		var tick func()
		tick = func() {
			remaining := max(0, int((deadline.Sub(ctx.Now())+time.Second-1)/time.Second))
			left.Set(remaining)
			if remaining > 0 {
				stop = ctx.After(time.Second, tick)
			}
		}
		stop = ctx.After(time.Second, tick)
	}
	return left, func() { left.Set(seconds); start() }
}

func digits(v string, n int) bool { return len(v) == n && strings.Trim(v, "0123456789") == "" }

func validPhone(country, number string) bool {
	n := map[string]int{"+86": 11, "+852": 8, "+886": 9, "+1": 10}[country]
	return n > 0 && digits(number, n) && (country != "+86" || strings.HasPrefix(number, "1"))
}

func (a *App) smsLogin(p theme.Palette) {
	busy := ui.NewSignal(false)
	sms := a.newSMSAttempt()
	country, phone, code := ui.NewSignal("+86"), ui.NewSignal(""), ui.NewSignal("")
	msg := ui.NewSignal("完成安全验证后即可接收短信验证码")
	problem := ui.NewSignal(false)
	recipient, captchaKey := "", ""
	cid := func() int { v, _ := strconv.Atoi(strings.TrimPrefix(country.Peek(), "+")); return v }
	fail := func(reason string) { busy.Set(false); problem.Set(true); msg.Set(reason) }
	number := func() string { return strings.TrimSpace(phone.Peek()) }
	validate := func() bool {
		if !validPhone(country.Peek(), number()) {
			problem.Set(true)
			msg.Set("请检查区号和手机号")
			return false
		}
		return true
	}
	login := func() {
		if busy.Peek() || !validate() {
			return
		}
		if recipient != country.Peek()+number() {
			problem.Set(true)
			msg.Set("请先获取验证码")
			return
		}
		value := strings.TrimSpace(code.Peek())
		if !digits(value, 6) {
			problem.Set(true)
			msg.Set("请输入 6 位短信验证码")
			return
		}
		busy.Set(true)
		problem.Set(false)
		msg.Set("正在登录…")
		sms.login(cid(), number(), value, captchaKey, fail)
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		w.Select(country, []string{"+86", "+852", "+886", "+1"}).Label("区号").Style(s.Width(92))
		ui.TextInput(phone).Label("手机号").Placeholder("请输入手机号").Style(s.Width(s.Fill))
	})
	ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		ui.TextInput(code).OnSubmit(login).Label("验证码").Placeholder("6 位验证码").Style(s.Width(s.Fill))
		left, start := countdown(60)
		ui.Button(func() string {
			if left.Get() > 0 {
				return fmt.Sprintf("%d 秒后重发", left.Get())
			}
			return "获取验证码"
		}).Disabled(func() bool { return busy.Get() || left.Get() > 0 }).OnClick(func() {
			if busy.Peek() || left.Peek() > 0 || !validate() {
				return
			}
			target := country.Peek() + number()
			busy.Set(true)
			problem.Set(false)
			msg.Set("请在弹出的窗口中完成安全验证")
			sms.send(cid(), number(), func(key string) {
				busy.Set(false)
				recipient, captchaKey = target, key
				code.Set("")
				msg.Set("验证码已发送")
				start()
			}, fail)
		})
	})
	ui.Text(msg.Get).Style(theme.Caption, s.TextColor(p.TextMuted), s.When(problem.Get, s.TextColor(p.Danger)))
	w.ActionButton(ui.PrimaryButton(""), w.LogIn, "登录").Style(s.Width(s.Fill)).Disabled(busy.Get).OnClick(login)
}

func (a *App) profile(p theme.Palette, auth AuthSnapshot, closeButton func()) {
	info := auth.Account
	ui.Row().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		accountAvatar(p, auth, 52)
		ui.Column().Style(s.Gap(5)).Children(func() {
			ui.Row().Style(s.Gap(6)).Children(func() {
				ui.Text(info.Name).Style(theme.SectionTitle)
				for _, label := range []string{fmt.Sprintf("Lv%d", info.Level), info.VIP} {
					if label == "" {
						continue
					}
					ui.Text(label).Style(theme.Micro, s.TextColor(p.AccentText), s.Background(p.AccentSoft), s.Radius(theme.RadiusXS), s.Padding(3, 5))
				}
			})
			ui.Text("UID "+info.UID).Style(theme.Caption, s.TextColor(p.TextMuted))
		})
		ui.Spacer()
		closeButton()
	})
	ui.Box().Style(s.Columns(s.Repeat(3, s.Fr(1))), s.Width(s.Fill), s.Padding(14, 0), s.Background(p.Bg), s.Radius(theme.RadiusMD)).Children(func() {
		for i, v := range []any{info.Following, info.Followers, info.Coins} {
			ui.Column().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
				ui.Text(fmt.Sprint(v)).Style(theme.SectionTitle, theme.Tabular)
				ui.Text([]string{"关注", "粉丝", "硬币"}[i]).Style(theme.Caption, s.TextColor(p.TextMuted))
			})
		}
	})
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		for i, sec := range []tabs.BrowseSection{tabs.SectionFavorites, tabs.SectionHistory, tabs.SectionSettings} {
			label := []string{"我的收藏", "观看历史", "账号设置"}[i]
			ui.ButtonBase().Label(label).Style(theme.HoverMotion(), s.Width(s.Fill), s.Height(40), s.Justify(s.Start), s.Gap(10), s.Padding(0, 10), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.TabHoverBg))).OnClick(func() {
				a.loginOpen.Set(false)
				if sec == tabs.SectionSettings {
					a.settingsPage.Set(6)
				}
				a.jump(sec)
			}).Children(func() { ui.Icon(sections[sec].icon).Style(s.Size(17)); ui.Text(label).Style(theme.Body) })
		}
	})
	a.logoutButton(p)
}
