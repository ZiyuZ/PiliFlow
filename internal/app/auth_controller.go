package app

import (
	"context"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/skip2/go-qrcode"
)

type authController struct {
	session       context.Context
	stopSession   context.CancelFunc
	auth          *ui.Signal[AuthSnapshot]
	loginOpen     *ui.Signal[bool]
	addingAccount *ui.Signal[bool]
	profileBusy   *ui.Signal[bool]
	lastWrite     <-chan struct{}
	authGen       uint64
}

func newAuthController() authController {
	return authController{
		auth:      ui.NewSignal(AuthSnapshot{Status: AuthGuest}),
		loginOpen: ui.NewSignal(false), addingAccount: ui.NewSignal(false), profileBusy: ui.NewSignal(false),
	}
}

func (a *App) restoreSession() {
	a.selectHistoryOwner("")
	ctx := a.session
	a.auth.Set(AuthSnapshot{Status: AuthBooting})
	a.feeds[tabs.SectionHome].state.Set(&feedData{loading: true})
	go func() {
		cookies, ok, err := bili.LoadAuth()
		a.post(func() {
			if ctx.Err() != nil {
				return
			}
			if err == bili.ErrLoginUpgrade {
				a.revokeLogin(cookies)
				a.persistAuth(bili.AuthCookies{})
			} else if err != nil {
				a.toast("无法读取登录凭据，请重新登录")
			}
			if ok {
				a.bili.SetCookies(cookies)
			}
			a.reload(tabs.SectionHome)
			if a.bili.IsLoggedIn() {
				a.loadAccount(false)
			} else {
				a.selectHistoryOwner("")
				if err == bili.ErrLoginUpgrade {
					a.auth.Set(AuthSnapshot{Status: AuthExpired, Reason: "登录方式已升级，请重新扫码登录。"})
					a.loginOpen.Set(true)
				} else {
					a.auth.Set(AuthSnapshot{Status: AuthGuest})
				}
			}
		})
	}()
}

func (a *App) cookieLogin(raw string) bool {
	cookies, err := bili.ParseCookieString(raw)
	if err != nil || a.bili == nil {
		a.toast("登录失败，请确认 Cookie 包含 SESSDATA，并检查网络连接")
		return false
	}
	a.changeSession(cookies)
	a.loadAccount(true)
	if cookies.BiliJCT == "" {
		a.toast("Cookie 缺少 bili_jct，可能无法点赞或发表评论")
	}
	return true
}
func (a *App) loadAccount(closeDialog bool) {
	a.stopDynamicUpdates()
	a.auth.Set(AuthSnapshot{Status: AuthBooting})
	ctx, write := a.session, a.lastWrite
	gen := atomic.LoadUint64(&a.authGen)
	go func() {
		if write != nil {
			<-write
		}
		if ctx.Err() != nil {
			return
		}
		before := a.bili.Cookies()
		_ = a.bili.EnsureBuvid(ctx)
		if after := a.bili.Cookies(); after.SESSDATA != "" && (after.Buvid3 != before.Buvid3 || after.Buvid4 != before.Buvid4) {
			a.post(func() {
				if ctx.Err() == nil && atomic.LoadUint64(&a.authGen) == gen {
					a.persistAuth(after)
				}
			})
		}
		info, err := a.bili.FetchAccount(ctx)
		a.post(func() {
			if ctx.Err() != nil || atomic.LoadUint64(&a.authGen) != gen {
				return
			}
			if err != nil {
				defer a.resumeAccountFeed()
				if a.expireAuth(err) {
					// Only clear the persisted login after the account endpoint confirms expiry.
					a.persistAuth(bili.AuthCookies{})
					return
				}
				a.selectHistoryOwner("")
				a.auth.Set(AuthSnapshot{Status: AuthGuest, Reason: "账号信息读取失败，请检查网络后重试"})
				if !a.loginOpen.Peek() {
					a.toast("账号信息读取失败，请点击头像重试")
				}
				return
			}
			a.showAccount(info)
			if closeDialog {
				a.loginOpen.Set(false)
			}
		})
	}()
}

func (a *App) resumeAccountFeed() {
	if a.waitHomeAuth {
		a.reload(tabs.SectionHome)
	}
}

func (a *App) showAccount(v bili.Account) {
	a.selectHistoryOwner(strconv.FormatInt(v.UID, 10))
	a.auth.Set(AuthSnapshot{Status: AuthSignedIn, Account: accountInfo{UID: strconv.FormatInt(v.UID, 10), Name: v.Name, AvatarURL: v.AvatarURL, Level: v.Level, VIP: v.VIP, Coins: v.Coins, Following: v.Following, Followers: v.Followers}})
	a.resumeAccountFeed()
	if b := a.live.Peek(); b != nil {
		if b.isLive() {
			a.fetchFollow(b, b.live.room.Peek().UID)
		} else {
			a.fetchRelations(b)
		}
	}
	for _, u := range a.users {
		a.loadUserCard(u)
	}
	a.fetchPause()
	a.refreshCloudRules(false)
	a.pollMessages(a.session)
	a.startDynamicPolling()
	a.reload(tabs.SectionHistory)
	if sec := a.tabs.BrowseSec.Peek(); sec == tabs.SectionFavorites || sec == tabs.SectionWatchLater {
		a.reload(sec)
	}
	a.loadBadgeCounts()
}

// Sequence secret writes in UI event order, even across rapid login/logout.
func (a *App) persistAuth(cookies bili.AuthCookies) {
	a.enqueueAuth(cookies, a.toast, a.post)
}

func (a *authController) enqueueAuth(cookies bili.AuthCookies, notify func(string), post func(func())) {
	prev := a.lastWrite
	done := make(chan struct{})
	a.lastWrite = done
	ctx := a.session
	gen := atomic.LoadUint64(&a.authGen)

	go func() {
		if prev != nil {
			<-prev
		}
		if ctx.Err() != nil || atomic.LoadUint64(&a.authGen) != gen {
			close(done)
			return
		}
		var err error
		msg := "登录凭据保存失败，重启后需重新登录"
		if cookies.SESSDATA == "" {
			err = bili.ClearAuth()
			msg = "本机凭据清除失败，重启后可能自动登录"
		} else {
			err = bili.SaveAuth(cookies)
		}
		close(done)

		if err != nil {
			post(func() {
				if ctx.Err() == nil && atomic.LoadUint64(&a.authGen) == gen {
					notify(msg)
				}
			})
		}
	}()
}

func (a *App) changeSession(cookies bili.AuthCookies) {
	a.rememberPosition()
	a.rememberDynamic()
	if cookies.SESSDATA != "" {
		a.auth.Set(AuthSnapshot{Status: AuthBooting})
	}
	clear(a.pendingComment)
	clear(a.linkJump)
	a.article.Set(bili.LinkTarget{})
	a.closeDynamicComments()
	a.stopDynamicUpdates()
	atomic.AddUint64(&a.authGen, 1)
	a.stopSession()
	a.clearWarm()
	clear(a.dismissedBVIDs)
	a.filterVersion.Set(a.filterVersion.Peek() + 1)
	a.selectHistoryOwner("")
	a.followedLive.reset()
	a.dynamicUnread.Set(0)
	a.inbox.reset()
	a.libraryFeed.reset()
	a.libraryKind.Set(0)
	a.historyKind.Set(0)
	a.openedQuery.Set("")
	a.onlyUnwatched.Set(false)
	a.startedTab = ""
	a.social.reset()
	a.resetCloudRules()
	a.session, a.stopSession = context.WithCancel(context.Background())
	if cookies.SESSDATA == "" {
		a.bili.Logout()
	} else {
		a.bili.SetCookies(cookies)
	}
	if b := a.live.Peek(); b != nil {
		if b.isLive() {
			a.startLivePlayback(b.id, a.video(b.id))
		} else if b.isVOD() {
			// A session change may race the shared native engine initialization.
			a.beginVOD(b.id, a.video(b.id), b.vod.ready)
		}
	}
	a.persistAuth(cookies)
	if page := a.reading.Peek(); page != nil {
		a.readVideo(page.id, a.video(page.id))
	}
	for _, u := range a.users {
		u.card.Set(nil)
		a.loadUserCard(u)
		a.loadUserVideos(u, false)
	}
	for _, f := range a.feeds {
		f.reset()
	}
	a.resetAccountSearches()
	a.libraryBusy.Set(false)
	a.setWatchLater(nil)
	a.watchLaterCount.Set(-1)
	a.favoritesCount.Set(-1)
	a.folderRequest = nil
	a.recommendations = homeBatches{}
	a.category.Set(0)
	a.watchQuery.Set("")
	a.reload(tabs.SectionHome)
	if a.tabs.BrowseSec.Peek() == tabs.SectionHot {
		a.reload(tabs.SectionHot)
	}
}

// Revocation outlives the session being closed, but cannot alter a later login.
func (a *App) revokeLogin(cookies bili.AuthCookies) {
	if cookies.SESSDATA == "" && cookies.AccessToken == "" {
		return
	}
	a.finish(func() {
		if bili.RevokeLogin(cookies) != nil {
			a.post(func() {
				if a.lifetime.Err() == nil {
					a.toast("未能确认哔哩哔哩已注销旧会话，可在设备管理中查看")
				}
			})
		}
	})
}

func (a *App) logout() {
	a.removeProfile(a.auth.Peek().Account.UID)
	a.loginOpen.Set(false)
	if a.bili != nil {
		a.revokeLogin(a.bili.Cookies())
		a.changeSession(bili.AuthCookies{})
	}
	a.auth.Set(AuthSnapshot{Status: AuthGuest})
}

// LoginBySMS installs cookies on its client. Keep them private until the
// mounted form confirms that this is still the active login attempt.
type smsAttempt struct {
	app    *App
	ctx    context.Context
	client *bili.Client
}

func (a *App) newSMSAttempt() *smsAttempt {
	ctx, cancel := context.WithCancel(a.session)
	ui.OnCleanup(cancel)
	client := bili.NewClient()
	if !a.addingAccount.Peek() {
		client.SetCookies(a.bili.Cookies())
	}
	return &smsAttempt{a, ctx, client}
}

func (s *smsAttempt) publish(fn func()) {
	s.app.post(func() {
		if s.ctx.Err() == nil && s.app.loginOpen.Peek() {
			fn()
		}
	})
}

func (s *smsAttempt) send(cid int, tel string, sent func(string), fail func(string)) {
	if !mygo.WebViewAvailable() {
		fail("当前系统未安装 WebView2，请使用扫码登录")
		return
	}
	go func() {
		challenge, err := s.client.FetchLoginCaptcha(s.ctx)
		if err != nil {
			s.publish(func() { fail("无法加载安全验证，请检查网络后重试") })
			return
		}
		result, err := s.app.verifySMS(s.ctx, challenge)
		if err != nil {
			s.publish(func() { fail(err.Error()) })
			return
		}
		if s.ctx.Err() != nil {
			return
		}
		sms, err := s.client.SendLoginSMS(s.ctx, cid, tel, result)
		s.publish(func() {
			if err != nil {
				fail("验证码发送失败，请检查手机号或稍后重试")
				return
			}
			sent(sms.CaptchaKey)
		})
	}()
}

func (s *smsAttempt) login(cid int, tel, code, key string, fail func(string)) {
	go func() {
		cookies, err := s.client.LoginBySMS(s.ctx, cid, tel, code, key)
		s.publish(func() {
			if err != nil {
				fail("登录失败，请检查验证码或稍后重试")
				return
			}
			s.app.changeSession(cookies)
			s.app.loadAccount(true)
		})
	}()
}

type qrView struct {
	bitmap                   [][]bool
	message                  string
	failed, scanned, expired bool
}

func (a *App) liveQR(p theme.Palette) {
	loading := &qrView{message: "正在生成二维码…"}
	state := ui.NewSignal(loading)
	var stop context.CancelFunc
	refresh := func() {
		if stop != nil {
			stop()
			state.Set(loading)
		}
		ctx, cancel := context.WithCancel(a.session)
		stop = cancel

		// Keep the previous account out of QR generation and polling.
		client := bili.NewClient()
		go func() {
			publish := func(v qrView) {
				a.post(func() {
					if ctx.Err() == nil && a.loginOpen.Peek() {
						state.Set(&v)
					}
				})
			}
			fail := func(msg string) { publish(qrView{failed: true, message: msg}) }
			qr, err := client.GenerateQR(ctx)
			if err != nil {
				fail("二维码加载失败，请检查网络连接")
				return
			}
			q, err := qrcode.New(qr.URL, qrcode.Medium)
			if err != nil {
				fail("二维码生成失败")
				return
			}
			bitmap := q.Bitmap()
			waiting := qrView{bitmap: bitmap, message: "请使用哔哩哔哩 App 扫码登录"}
			publish(waiting)
			ticker := time.NewTicker(2 * time.Second)
			defer ticker.Stop()
			last := bili.QRWaiting
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
				status, cookies, err := client.PollQR(ctx, qr.Key)
				if err != nil {
					fail("无法确认扫码状态，请检查网络后刷新二维码")
					return
				}
				if status == last {
					continue
				}
				last = status
				switch status {
				case bili.QRWaiting:
					publish(waiting)
				case bili.QRScanned:
					publish(qrView{bitmap: bitmap, message: "扫码成功，请在手机上确认登录", scanned: true})
				case bili.QRExpired:
					publish(qrView{expired: true, message: "二维码已过期，请刷新后重新扫码"})
					return
				case bili.QRConfirmed:
					a.post(func() {
						if ctx.Err() != nil || !a.loginOpen.Peek() {
							return
						}
						a.changeSession(cookies)
						a.loadAccount(true)
					})
					return
				}
			}
		}()
	}
	refresh()
	ui.OnCleanup(func() { stop() })
	ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
		ui.DynamicOn(state.Get, func(v *qrView) {
			window := ui.Current().Size()
			ui.DynamicOn(func() int {
				h := window.Get().Height
				if h < 440 {
					return 142
				}
				if h < 540 {
					return 182
				}
				return 216
			}, func(side int) {
				if v.expired || v.failed {
					w.ActionButton(ui.Button(""), w.RefreshCw, "刷新二维码").Style(s.Size(side), s.Justify(s.Center)).OnClick(refresh)
					return
				}
				ui.Box().Style(s.Size(side), s.Radius(theme.RadiusMD), s.Background(s.Hex("#ffffff")), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					if v.bitmap != nil {
						drawQR(v.bitmap, side-4)
					} else {
						ui.Spinner().Label("正在生成二维码").Style(s.Size(30), s.TextColor(theme.Light.AccentText))
					}
				})
			})
			color := p.Text
			if v.scanned {
				color = p.AccentText
			}
			if v.failed {
				color = p.Danger
			}
			ui.Row().Style(s.Align(s.Center), s.Gap(12), s.Wrap(true), s.Justify(s.Center)).Children(func() {
				ui.Text(v.message).Style(theme.Body, s.TextColor(color))
				if v != loading && !v.failed && !v.expired {
					w.ActionButton(ui.Button(""), w.RefreshCw, "刷新二维码").OnClick(refresh)
				}
			})
		})
	})
}

func drawQR(bits [][]bool, limit int) {
	// Bitmap already includes the required quiet zone. Use whole pixels per module.
	scale := max(1, limit/len(bits))
	side := len(bits) * scale
	w.QRCard(side, func(cp *ui.Painter) {
		cp.Fill(ui.Rect{W: float32(side), H: float32(side)}, s.Hex("#ffffff"), 0)
		for y, row := range bits {
			for x, black := range row {
				if black {
					cp.Fill(ui.Rect{X: float32(x * scale), Y: float32(y * scale), W: float32(scale), H: float32(scale)}, s.Hex("#000000"), 0)
				}
			}
		}
	})
}
