package app

import (
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ZiyuZ/PiliFlow/internal/dev"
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

func (a *App) previewLogin() {
	a.auth.Set(AuthSnapshot{Status: AuthSignedIn, Account: accountInfo{Name: "星河漫游者", UID: "1024086", Level: 6, VIP: "大会员", Following: 128, Followers: 3520, Coins: 246}})
}

func accountAvatar(p theme.Palette, auth AuthSnapshot, size s.Length) {
	info := auth.Account
	circle := ui.Row().Style(s.Size(size), s.Overflow(s.Clip), s.Radius(theme.RadiusPill), s.Align(s.Center), s.Justify(s.Center), s.Background(p.TabHoverBg))
	if auth.IsSignedIn() {
		circle.Style(s.Background(p.AccentSoft), s.BorderWidth(1.5), s.BorderColor(p.Accent))
	}
	circle.Children(func() {
		if !auth.IsSignedIn() {
			ui.Icon(w.User).Style(s.Size(19), s.TextColor(p.TextSecondary))
			return
		}
		if info.AvatarURL != "" {
			w.RemoteImage(info.AvatarURL, 128)
			return
		}
		r, _ := utf8.DecodeRuneInString(info.Name)
		ui.Text(string(r)).Style(theme.SectionTitle, s.TextColor(p.AccentText))
	})
}

func (a *App) logoutButton(p theme.Palette) {
	actionButton(ui.Button(""), w.LogOut, "退出登录").Style(s.TextColor(p.Danger), s.Hover(s.Background(p.DangerHover), s.TextColor(p.OnAccent))).OnClick(a.logout)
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
				actionButton(ui.PrimaryButton(""), w.LogIn, "立即登录").OnClick(func() { a.loginOpen.Set(true) })
				return
			}
			ui.Column().Style(s.Gap(4)).Children(func() {
				ui.Text(info.displayName()).Style(theme.Body, s.FontWeight(600))
				ui.Text("UID "+info.UID).Style(theme.Caption, s.TextColor(p.TextMuted))
			})
			ui.Spacer()
			a.logoutButton(p)
		})
	})
}

func (a *App) accountDialog(p theme.Palette) {
	ui.Dialog(a.loginOpen, func(panel ui.Element) {
		panel.Label("哔哩哔哩账号").Style(s.Width(420), s.When(func() bool { return a.auth.Get().IsSignedIn() }, s.Width(380)), s.Padding(22), s.Gap(16), s.Background(p.Surface), s.BorderWidth(1), s.BorderColor(p.Hairline), s.Radius(theme.RadiusLG), theme.OverlayShadow)
		closeButton := func() {
			w.IconButton(w.X, "关闭账号弹窗", func() { a.loginOpen.Set(false) }, s.TextColor(p.TextMuted), s.Radius(theme.RadiusSM))
		}
		ui.DynamicOn(a.auth.Get, func(auth AuthSnapshot) {
			if auth.IsSignedIn() {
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
				actionCard(p, w.User, "账号信息读取失败", "请检查网络连接。若登录已过期，请退出后重新扫码。", "重试", func() { a.loadAccount(true) })
				a.logoutButton(p)
				return
			}
			method := ui.NewSignal(0)
			smsLabel := "短信登录"
			if a.bili == nil {
				smsLabel = "手机验证码"
			}
			w.SegmentedControl(p, []string{"扫码登录", smsLabel, "Cookie 登录"}, method.Get, method.Set, 374)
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
					if a.bili != nil {
						a.liveQR(p)
					} else {
						qrLogin(p)
					}
				} else {
					a.smsLogin(p)
				}
			})
			ui.Row().Style(s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Gap(3)).Children(func() {
					if a.bili != nil {
						ui.Text("登录凭据保存在本机系统凭据库").Style(theme.Micro, s.TextColor(p.TextMuted))
						return
					}
					ui.Text("原型预览 · 不发送短信或保存凭据").Style(theme.Micro, s.TextColor(p.TextMuted))
					ui.Text("计划：登录态仅加密保存于本机系统凭据库").Style(theme.Micro, s.TextColor(p.TextMuted))
				})
				if a.bili == nil && dev.Enabled() {
					ui.Spacer()
					ui.ButtonBase().Label("模拟登录预览").OnClick(a.previewLogin).Style(s.Padding(4), s.Cursor(s.CursorPointer), s.TextColor(p.AccentText)).Children(func() { ui.Text("模拟登录预览").Style(theme.Caption) })
				}
			})
		})
	})
}

// Each timer belongs to its mounted form and stops when the form disappears.
func countdown(seconds int, running bool) (*ui.Signal[int], func()) {
	ctx := ui.Current()
	initial := 0
	if running {
		initial = seconds
	}
	left := ui.NewSignal(initial)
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
	if running {
		start()
	}
	return left, func() { left.Set(seconds); start() }
}

func qrLogin(p theme.Palette) {
	left, restart := countdown(180, true)
	seed := ui.NewSignal(uint64(1))
	ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(9)).Children(func() {
		ui.DynamicOn(seed.Get, func(n uint64) { qrPreview(p, n) })
		ui.Text("请使用哔哩哔哩 App 扫码登录").Style(theme.Body)
		ui.Text(func() string {
			if left.Get() == 0 {
				return "二维码已过期，请刷新"
			}
			return fmt.Sprintf("等待扫码 · 剩余 %d 秒", left.Get())
		}).Style(theme.Caption, theme.Tabular, s.TextColor(p.TextMuted))
		actionButton(ui.Button(""), w.RefreshCw, "刷新二维码").OnClick(func() { seed.Set(seed.Peek() + 1); restart() })
	})
}

// Decorative preview only. No credentials or login URL are encoded.
func qrPreview(p theme.Palette, seed uint64) {
	white, ink := s.Hex("#ffffff"), s.Hex("#14171f")
	canvas := ui.NewCanvas(155, 155)
	drawn := false
	ui.Row().Style(s.Size(184), s.Align(s.Center), s.Justify(s.Center), s.Background(white), s.BorderWidth(1), s.BorderColor(p.Hairline), s.Radius(theme.RadiusMD), theme.CardShadow).Children(func() {
		ui.Box().Style(s.Size(155)).Draw(func(painter *ui.Painter, r ui.Rect) {
			if !drawn {
				drawn = true
				canvas.Draw(painter, func(cp *ui.Painter) {
					rng := rand.New(rand.NewPCG(seed, 17))
					square := func(x, y, n int, color s.Color) {
						cp.Fill(ui.Rect{X: float32(x * 5), Y: float32(y * 5), W: float32(n * 5), H: float32(n * 5)}, color, 0)
					}
					square(0, 0, 31, white)
					for y := range 31 {
						for x := range 31 {
							if (x < 8 || x >= 23) && y < 8 || x < 8 && y >= 23 {
								continue
							}
							if rng.IntN(2) == 0 {
								square(x, y, 1, ink)
							}
						}
					}
					for _, pt := range [][2]int{{0, 0}, {24, 0}, {0, 24}} {
						for i, c := range []s.Color{ink, white, ink} {
							square(pt[0]+i, pt[1]+i, 7-2*i, c)
						}
					}
					square(12, 12, 7, white)
					cp.Fill(ui.Rect{X: 65, Y: 65, W: 25, H: 25}, p.Accent, theme.RadiusXS)
					for _, x := range []float32{72, 81} {
						cp.Line(x, 74, x, 81, 3, white)
					}
				})
			}
			painter.Image(canvas.Bitmap(), r, ui.FillBox)
		})
	})
}

func digits(v string, n int) bool { return len(v) == n && strings.Trim(v, "0123456789") == "" }

func validPhone(country, number string) bool {
	n := map[string]int{"+86": 11, "+852": 8, "+886": 9, "+1": 10}[country]
	return n > 0 && digits(number, n) && (country != "+86" || strings.HasPrefix(number, "1"))
}

func (a *App) smsLogin(p theme.Palette) {
	live := a.bili != nil
	busy := ui.NewSignal(false)
	var sms *smsAttempt
	country, phone, code := ui.NewSignal("+86"), ui.NewSignal(""), ui.NewSignal("")
	hint := "请输入测试号码，验证码为 123456"
	if live {
		hint = "请先完成安全验证，再接收短信验证码"
		sms = a.newSMSAttempt()
	}
	msg := ui.NewSignal(hint)
	recipient, captchaKey := "", ""
	cid := func() int { v, _ := strconv.Atoi(strings.TrimPrefix(country.Peek(), "+")); return v }
	fail := func(reason string) { busy.Set(false); msg.Set(reason) }
	number := func() string { return strings.TrimSpace(phone.Peek()) }
	validate := func() bool {
		if !validPhone(country.Peek(), number()) {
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
			msg.Set("请先获取验证码")
			return
		}
		if live {
			value := strings.TrimSpace(code.Peek())
			if !digits(value, 6) {
				msg.Set("请输入 6 位短信验证码")
				return
			}
			busy.Set(true)
			msg.Set("正在登录…")
			sms.login(cid(), number(), value, captchaKey, fail)
			return
		}
		if code.Peek() != "123456" {
			msg.Set("验证码错误，请输入预览码 123456")
			return
		}
		a.previewLogin()
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		ui.Select(country, []string{"+86", "+852", "+886", "+1"}).Label("区号").Style(s.Width(92))
		ui.TextInput(phone).Label("手机号").Placeholder("请输入手机号").Style(s.Width(s.Fill))
	})
	ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		ui.TextInput(code).OnSubmit(login).Label("验证码").Placeholder("6 位验证码").Style(s.Width(s.Fill))
		left, start := countdown(60, false)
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
			if live {
				busy.Set(true)
				msg.Set("请在安全验证窗口中完成验证…")
				sms.send(cid(), number(), func(key string) {
					busy.Set(false)
					recipient, captchaKey = target, key
					code.Set("")
					msg.Set("验证码已发送")
					start()
				}, fail)
				return
			}
			recipient = target
			code.Set("")
			msg.Set("模拟发送成功 · 请输入 123456")
			start()
		})
	})
	ui.Text(msg.Get).Style(theme.Caption, s.TextColor(p.TextMuted))
	actionButton(ui.PrimaryButton(""), w.LogIn, "登录").Style(s.Width(s.Fill)).Disabled(busy.Get).OnClick(login)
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
			ui.ButtonBase().Label(label).Style(s.Width(s.Fill), s.Height(40), s.Justify(s.Start), s.Gap(10), s.Padding(0, 10), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.TabHoverBg))).OnClick(func() {
				a.loginOpen.Set(false)
				if sec == tabs.SectionSettings {
					a.settingsPage.Set(4)
				}
				a.jump(sec)
			}).Children(func() { ui.Icon(sections[sec].icon).Style(s.Size(17)); ui.Text(label).Style(theme.Body) })
		}
	})
	a.logoutButton(p)
}
