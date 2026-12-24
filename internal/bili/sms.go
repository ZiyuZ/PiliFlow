package bili

import (
	"context"
	"errors"
	"net/url"
	"strconv"
)

const (
	loginCaptchaURL = "https://passport.bilibili.com/x/passport-login/captcha"
	loginSMSSendURL = "https://passport.bilibili.com/x/passport-login/web/sms/send"
	// Bilibili's web SMS login path is /web/login/sms (send is /web/sms/send).
	loginSMSLoginURL = "https://passport.bilibili.com/x/passport-login/web/login/sms"
	loginSource      = "main_web"
)

type CaptchaChallenge struct {
	Token     string
	GT        string
	Challenge string
}

type SMSChallengeResult struct {
	Token     string
	Challenge string
	Validate  string
	Seccode   string
}

type SMSSendResult struct {
	CaptchaKey string
}

// FetchLoginCaptcha fetches the GeeTest parameters to display in the user-operated
// verification window. It never solves the challenge itself.
func (c *Client) FetchLoginCaptcha(ctx context.Context) (CaptchaChallenge, error) {
	var d struct {
		Token   string `json:"token"`
		Geetest struct {
			GT        string `json:"gt"`
			Challenge string `json:"challenge"`
		} `json:"geetest"`
	}
	if _, err := c.call(ctx, loginCaptchaURL, url.Values{"source": {loginSource}}, nil, &d); err != nil {
		return CaptchaChallenge{}, err
	}
	if d.Token == "" || d.Geetest.GT == "" || d.Geetest.Challenge == "" {
		return CaptchaChallenge{}, errors.New("bili: incomplete login captcha")
	}
	return CaptchaChallenge{Token: d.Token, GT: d.Geetest.GT, Challenge: d.Geetest.Challenge}, nil
}

// SendLoginSMS submits the tokens produced by the user's completed GeeTest
// verification to Bilibili's official SMS send endpoint.
func (c *Client) SendLoginSMS(ctx context.Context, cid int, tel string, captcha SMSChallengeResult) (SMSSendResult, error) {
	form := url.Values{
		"cid":       {strconv.Itoa(cid)},
		"tel":       {tel},
		"source":    {loginSource},
		"token":     {captcha.Token},
		"challenge": {captcha.Challenge},
		"validate":  {captcha.Validate},
		"seccode":   {captcha.Seccode},
	}
	var d struct {
		CaptchaKey string `json:"captcha_key"`
	}
	if _, err := c.call(ctx, loginSMSSendURL, nil, form, &d); err != nil {
		return SMSSendResult{}, err
	}
	if d.CaptchaKey == "" {
		return SMSSendResult{}, errors.New("bili: missing SMS captcha key")
	}
	return SMSSendResult{CaptchaKey: d.CaptchaKey}, nil
}

// LoginBySMS completes web SMS login and stores the issued cookies on the client.
func (c *Client) LoginBySMS(ctx context.Context, cid int, tel, code, captchaKey string) (AuthCookies, error) {
	form := url.Values{
		"cid":         {strconv.Itoa(cid)},
		"tel":         {tel},
		"code":        {code},
		"source":      {loginSource},
		"captcha_key": {captchaKey},
		"keep":        {"true"},
	}
	cookies, err := c.call(ctx, loginSMSLoginURL, nil, form, nil)
	if err != nil {
		return AuthCookies{}, err
	}
	prev := c.Cookies()
	a := AuthCookies{Buvid3: prev.Buvid3, Buvid4: prev.Buvid4, BNut: prev.BNut}
	for _, v := range cookies {
		switch v.Name {
		case "SESSDATA":
			a.SESSDATA = v.Value
		case "bili_jct":
			a.BiliJCT = v.Value
		case "DedeUserID":
			a.DedeUserID = v.Value
		case "buvid3":
			a.Buvid3 = v.Value
		case "buvid4":
			a.Buvid4 = v.Value
		case "b_nut":
			a.BNut = v.Value
		}
	}
	if a.SESSDATA == "" {
		return AuthCookies{}, errors.New("bili: SMS login missing session")
	}
	c.SetCookies(a)
	return a, nil
}
