package bili

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func (a *AuthCookies) set(name, value string) {
	switch name {
	case "SESSDATA":
		a.SESSDATA = value
	case "bili_jct":
		a.BiliJCT = value
	case "DedeUserID":
		a.DedeUserID = value
	case "buvid3":
		a.Buvid3 = value
	case "buvid4":
		a.Buvid4 = value
	case "b_nut":
		a.BNut = value
	}
}

// Only browser identifiers survive a login. Account cookies must all come
// from the current response, even if another account was signed in before.
func (c *Client) acceptLogin(cookies []*http.Cookie) (AuthCookies, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	a := AuthCookies{Buvid3: c.auth.Buvid3, Buvid4: c.auth.Buvid4, BNut: c.auth.BNut}
	for _, cookie := range cookies {
		a.set(cookie.Name, cookie.Value)
	}
	if a.SESSDATA == "" {
		return AuthCookies{}, errors.New("bili: login missing session")
	}
	c.setLocked(a)
	return a, nil
}

// ParseCookieString extracts Bilibili auth cookies from a Cookie header line
// such as "SESSDATA=abc; bili_jct=def; DedeUserID=123; buvid3=...".
func ParseCookieString(raw string) (AuthCookies, error) {
	s := strings.TrimSpace(raw)
	for {
		trimmed := strings.TrimSpace(strings.Trim(s, "\"'"))
		if len(trimmed) >= len("cookie:") && strings.EqualFold(trimmed[:len("cookie:")], "cookie:") {
			s = strings.TrimSpace(trimmed[len("cookie:"):])
			continue
		}
		s = trimmed
		break
	}
	var a AuthCookies
	for _, part := range strings.Split(s, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		name, value, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		name = strings.TrimSpace(strings.Trim(name, "\"'"))
		value = strings.TrimSpace(strings.Trim(value, "\"'"))
		a.set(name, value)
	}
	if a.SESSDATA == "" {
		return AuthCookies{}, errors.New("bili: cookie string missing SESSDATA")
	}
	return a, nil
}

type QRCode struct{ URL, Key string }

type QRStatus int

const (
	QRWaiting QRStatus = iota
	QRScanned
	QRExpired
	QRConfirmed
)

// QR login and authenticated App recommendations must use the same client key.
func signAppRequest(q url.Values) {
	q.Set("appkey", "dfca71928277209b")
	q.Set("ts", num(time.Now().Unix()))
	sum := md5.Sum([]byte(encodeQuery(q) + "b5475a8825547a4fc26c7d518eaaa02e"))
	q.Set("sign", hex.EncodeToString(sum[:]))
}

func (c *Client) qrRequest(ctx context.Context, action string, form url.Values, out any) error {
	form.Set("local_id", "0")
	signAppRequest(form)
	_, err := c.callWithOptions(ctx, passport+action, nil, form, out, requestOptions{})
	return err
}

func (c *Client) GenerateQR(ctx context.Context) (QRCode, error) {
	var d struct {
		URL string
		Key string `json:"auth_code"`
	}
	if err := c.qrRequest(ctx, "auth_code", url.Values{"platform": {"android"}, "mobi_app": {"android_hd"}}, &d); err != nil {
		return QRCode{}, err
	}
	if d.Key == "" || d.URL == "" {
		return QRCode{}, errors.New("bili: incomplete QR code")
	}
	return QRCode{d.URL, d.Key}, nil
}

func (c *Client) PollQR(ctx context.Context, key string) (QRStatus, AuthCookies, error) {
	var d struct {
		Mid      int64
		Access   string `json:"access_token"`
		Refresh  string `json:"refresh_token"`
		Lifetime int64  `json:"expires_in"`
		Cookies  struct {
			Cookies []struct{ Name, Value string }
		} `json:"cookie_info"`
	}
	if err := c.qrRequest(ctx, "poll", url.Values{"auth_code": {key}}, &d); err != nil {
		var api *APIError
		if errors.As(err, &api) {
			switch api.Code {
			case 86039:
				return QRWaiting, AuthCookies{}, nil
			case 86090:
				return QRScanned, AuthCookies{}, nil
			case 86038:
				return QRExpired, AuthCookies{}, nil
			}
		}
		return QRWaiting, AuthCookies{}, err
	}
	a := AuthCookies{AccessToken: d.Access, RefreshToken: d.Refresh}
	if d.Lifetime > 0 {
		a.ExpiresAt = time.Now().Unix() + d.Lifetime
	}
	for _, cookie := range d.Cookies.Cookies {
		a.set(cookie.Name, cookie.Value)
	}
	if a.SESSDATA == "" || a.AccessToken == "" || a.RefreshToken == "" || d.Mid <= 0 || a.DedeUserID != num(d.Mid) {
		return QRWaiting, AuthCookies{}, errors.New("bili: incomplete QR credentials")
	}
	return QRConfirmed, a, nil
}

// RevokeLogin uses an isolated client so account switches cannot change the
// cookies sent in either request. Never attach a web cookie to the App call.
func RevokeLogin(a AuthCookies) error {
	c := NewClient()
	c.SetCookies(a)
	post := func(path string, form url.Values, web bool) error {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, err := c.callWithOptions(ctx, "https://passport.bilibili.com"+path, nil, form, nil, requestOptions{cookies: web})
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.Code == -101 {
			return nil
		}
		return err
	}
	var appErr error
	if a.AccessToken != "" {
		form := url.Values{"access_token": {a.AccessToken}, "mid": {a.DedeUserID}, "session": {a.SESSDATA}, "local_id": {"0"}, "device_platform": {"android"}}
		signAppRequest(form)
		appErr = post("/x/passport-login/revoke", form, false)
	}
	if a.SESSDATA == "" {
		return appErr
	}
	if a.BiliJCT == "" {
		return errors.New("bili: cannot revoke a web session without bili_jct")
	}
	return errors.Join(appErr, post("/login/exit/v2", url.Values{"biliCSRF": {a.BiliJCT}}, true))
}

type Account struct {
	UID                                int64
	Name, AvatarURL                    string
	Level                              int
	VIP                                string
	Coins                              float64
	Following, Followers, DynamicCount int
}

func (c *Client) FetchAccount(ctx context.Context) (Account, error) {
	var d struct {
		Mid         int64
		Uname, Face string
		Money       float64
		Level       struct {
			Current int `json:"current_level"`
		} `json:"level_info"`
		VIP      struct{ Label struct{ Text string } }
		VipLabel struct{ Text string }
	}
	if err := c.get(ctx, navPath, nil, &d); err != nil {
		return Account{}, err
	}
	var s struct{ Following, Follower, DynamicCount int }
	if err := c.get(ctx, navPath+"/stat", nil, &s); err != nil {
		return Account{}, err
	}
	return Account{
		UID:          d.Mid,
		Name:         d.Uname,
		AvatarURL:    mediaURL(d.Face),
		Level:        d.Level.Current,
		VIP:          first(d.VIP.Label.Text, d.VipLabel.Text),
		Coins:        d.Money,
		Following:    s.Following,
		Followers:    s.Follower,
		DynamicCount: s.DynamicCount,
	}, nil
}
