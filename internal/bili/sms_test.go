package bili

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type rewriteTransport struct{ base *url.URL }

func (t rewriteTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	clone := r.Clone(r.Context())
	clone.URL.Scheme = t.base.Scheme
	clone.URL.Host = t.base.Host
	clone.Host = t.base.Host
	return http.DefaultTransport.RoundTrip(clone)
}

func smsTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	c := NewClient()
	c.http.Transport = rewriteTransport{base: u}
	return c
}

func TestFetchLoginCaptcha(t *testing.T) {
	c := smsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/x/passport-login/captcha" || r.URL.Query().Get("source") != "main_web" {
			t.Errorf("unexpected request %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
		}
		io.WriteString(w, `{"code":0,"message":"0","data":{"type":"geetest","token":"captcha-token","geetest":{"gt":"gt-value","challenge":"challenge-value"}}}`)
	})
	got, err := c.FetchLoginCaptcha(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := CaptchaChallenge{Token: "captcha-token", GT: "gt-value", Challenge: "challenge-value"}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestSendLoginSMS(t *testing.T) {
	c := smsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/x/passport-login/web/sms/send" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/x-www-form-urlencoded") {
			t.Errorf("unexpected content type %q", ct)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		want := url.Values{
			"cid":       {"86"},
			"tel":       {"13800138000"},
			"source":    {"main_web"},
			"token":     {"captcha-token"},
			"challenge": {"challenge-value"},
			"validate":  {"validate-value"},
			"seccode":   {"seccode-value"},
		}
		if r.PostForm.Encode() != want.Encode() {
			t.Errorf("form = %q, want %q", r.PostForm.Encode(), want.Encode())
		}
		io.WriteString(w, `{"code":0,"message":"0","data":{"captcha_key":"sms-key"}}`)
	})
	got, err := c.SendLoginSMS(t.Context(), 86, "13800138000", SMSChallengeResult{
		Token:     "captcha-token",
		Challenge: "challenge-value",
		Validate:  "validate-value",
		Seccode:   "seccode-value",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.CaptchaKey != "sms-key" {
		t.Fatalf("captcha key = %q", got.CaptchaKey)
	}
}

func TestLoginBySMS(t *testing.T) {
	c := smsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/x/passport-login/web/login/sms" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		want := url.Values{
			"cid":         {"86"},
			"tel":         {"13800138000"},
			"code":        {"123456"},
			"source":      {"main_web"},
			"captcha_key": {"sms-key"},
			"keep":        {"true"},
		}
		if r.PostForm.Encode() != want.Encode() {
			t.Errorf("form = %q, want %q", r.PostForm.Encode(), want.Encode())
		}
		for _, ck := range []string{
			"SESSDATA=sess-value; Path=/; Domain=.bilibili.com; HttpOnly",
			"bili_jct=jct-value; Path=/; Domain=.bilibili.com",
			"DedeUserID=10001; Path=/; Domain=.bilibili.com",
			"b_nut=1700000000; Path=/; Domain=.bilibili.com",
			"buvid3=b3-value; Path=/; Domain=.bilibili.com",
		} {
			w.Header().Add("Set-Cookie", ck)
		}
		io.WriteString(w, `{"code":0,"message":"0","data":{"is_new":false,"status":0,"url":"https://www.bilibili.com"}}`)
	})
	got, err := c.LoginBySMS(t.Context(), 86, "13800138000", "123456", "sms-key")
	if err != nil {
		t.Fatal(err)
	}
	want := AuthCookies{
		SESSDATA:   "sess-value",
		BiliJCT:    "jct-value",
		DedeUserID: "10001",
		Buvid3:     "b3-value",
		BNut:       "1700000000",
	}
	if got != want {
		t.Fatalf("cookies = %+v, want %+v", got, want)
	}
	if c.Cookies() != want || !c.IsLoggedIn() {
		t.Fatalf("client cookies = %+v, logged in = %v", c.Cookies(), c.IsLoggedIn())
	}
}
