package bili

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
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

func (c *Client) GenerateQR(ctx context.Context) (QRCode, error) {
	var d struct {
		URL string
		Key string `json:"qrcode_key"`
	}
	_, err := c.call(ctx, passport+"generate", nil, nil, &d)
	if err != nil {
		return QRCode{}, err
	}
	if d.Key == "" || d.URL == "" {
		return QRCode{}, errors.New("bili: incomplete QR code")
	}
	return QRCode{d.URL, d.Key}, nil
}

func (c *Client) PollQR(ctx context.Context, key string) (QRStatus, AuthCookies, error) {
	var d struct{ Code *int }
	cookies, err := c.call(ctx, passport+"poll", url.Values{"qrcode_key": {key}}, nil, &d)
	if err != nil {
		return QRWaiting, AuthCookies{}, err
	}
	if d.Code == nil {
		return QRWaiting, AuthCookies{}, errors.New("bili: missing QR status")
	}
	switch *d.Code {
	case 86101:
		return QRWaiting, AuthCookies{}, nil
	case 86090:
		return QRScanned, AuthCookies{}, nil
	case 86038:
		return QRExpired, AuthCookies{}, nil
	case 0:
		a, err := c.acceptLogin(cookies)
		if err != nil {
			return QRWaiting, AuthCookies{}, err
		}
		return QRConfirmed, a, nil
	default:
		return QRWaiting, AuthCookies{}, fmt.Errorf("bili: unknown QR status %d", *d.Code)
	}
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
