// Package bili provides a client for Bilibili's web endpoints.
package bili

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	site      = "https://www.bilibili.com"
	api       = "https://api.bilibili.com"
	passport  = "https://passport.bilibili.com/x/passport-tv-login/qrcode/"
	userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36"
)

type AuthCookies struct {
	AccessToken  string `json:"access_token,omitempty"`
	RefreshToken string `json:"refresh_token,omitempty"`
	ExpiresAt    int64  `json:"expires_at,omitempty"`
	SESSDATA     string `json:"SESSDATA"`
	BiliJCT      string `json:"bili_jct"`
	DedeUserID   string `json:"DedeUserID"`
	Buvid3       string `json:"buvid3"`
	Buvid4       string `json:"buvid4"`
	BNut         string `json:"b_nut"`
}

type Client struct {
	http    *http.Client
	mu      sync.RWMutex
	auth    AuthCookies
	jar     *cookiejar.Jar
	spiMu   sync.Mutex
	wbiMu   sync.Mutex
	mixin   string
	expires time.Time

	liveWebID   string
	liveWebIDAt time.Time

	cdMu      sync.Mutex
	cooldowns map[string]time.Time
}

// riskCooldownDuration controls how long a path stays skipped after a
// Bilibili risk-control response.
const riskCooldownDuration = 10 * time.Second

// ErrRateLimited is returned while an endpoint is in risk-control cooldown.
var ErrRateLimited = &APIError{Code: -352, Message: "请求过于频繁，请稍后重试"}

func isRiskCode(code int) bool {
	switch code {
	case -352, -412, -429, -509:
		return true
	}
	return false
}

func isRiskStatus(status int) bool {
	return status == http.StatusPreconditionFailed || status == http.StatusTooManyRequests
}

func retryableWBIError(err error) bool {
	if err == nil || errors.Is(err, ErrRateLimited) {
		return false
	}
	var apiErr *APIError
	var httpErr *HTTPError
	return errors.As(err, &apiErr) && apiErr.Code == -352 ||
		errors.As(err, &httpErr) && httpErr.Status == http.StatusPreconditionFailed
}

func (c *Client) inCooldown(path string) bool {
	c.cdMu.Lock()
	defer c.cdMu.Unlock()
	until, ok := c.cooldowns[path]
	if !ok {
		return false
	}
	if !time.Now().Before(until) {
		delete(c.cooldowns, path)
		return false
	}
	return true
}

func (c *Client) markCooldown(path string) {
	if path == "" {
		return
	}
	c.cdMu.Lock()
	defer c.cdMu.Unlock()
	if c.cooldowns == nil {
		c.cooldowns = make(map[string]time.Time)
	}
	c.cooldowns[path] = time.Now().Add(riskCooldownDuration)
}

func (c *Client) clearCooldown(path string) {
	c.cdMu.Lock()
	defer c.cdMu.Unlock()
	delete(c.cooldowns, path)
}

func NewClient() *Client {
	return NewClientWithTransport(nil)
}

// NewClientWithTransport scopes the HTTP transport to this client.
func NewClientWithTransport(transport http.RoundTripper) *Client {
	c := &Client{http: &http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	c.SetCookies(AuthCookies{})
	return c
}

func (c *Client) SetCookies(a AuthCookies) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.setLocked(a)
}

// Replace the jar so in-flight responses cannot restore a logged-out session.
func (c *Client) setLocked(a AuthCookies) {
	jar, _ := cookiejar.New(nil)
	u, _ := url.Parse(site)
	for name, v := range map[string]string{"SESSDATA": a.SESSDATA, "bili_jct": a.BiliJCT, "DedeUserID": a.DedeUserID, "buvid3": a.Buvid3, "buvid4": a.Buvid4, "b_nut": a.BNut} {
		if v != "" {
			jar.SetCookies(u, []*http.Cookie{{Name: name, Value: v, Domain: "bilibili.com", Path: "/", Secure: true}})
		}
	}
	c.jar, c.auth = jar, a
}

func (c *Client) Cookies() AuthCookies { c.mu.RLock(); defer c.mu.RUnlock(); return c.auth }

func (c *Client) IsLoggedIn() bool { return c.Cookies().SESSDATA != "" }

func (c *Client) HasAppLogin() bool {
	if c == nil {
		return false
	}
	a := c.Cookies()
	return a.AccessToken != "" && (a.ExpiresAt == 0 || time.Now().Unix() < a.ExpiresAt)
}

func (c *Client) Logout() { c.SetCookies(AuthCookies{}) }

func (c *Client) StreamHeaders() map[string]string {
	return map[string]string{"Referer": site + "/", "User-Agent": userAgent}
}

// Media metadata is unwrapped JSON and never needs account cookies.
func (c *Client) mediaJSON(ctx context.Context, target string, limit int64, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	for k, v := range c.StreamHeaders() {
		req.Header.Set(k, v)
	}
	req.Header.Set("Origin", site)
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return &HTTPError{Path: req.URL.Path, Status: res.StatusCode}
	}
	return json.NewDecoder(io.LimitReader(res.Body, limit)).Decode(out)
}

func (c *Client) EnsureBuvid(ctx context.Context) error {
	c.spiMu.Lock()
	defer c.spiMu.Unlock()
	if a := c.Cookies(); a.Buvid3 != "" && a.Buvid4 != "" {
		return nil
	}
	var d struct {
		B3 string `json:"b_3"`
		B4 string `json:"b_4"`
	}
	if err := c.get(ctx, "/x/frontend/finger/spi", nil, &d); err != nil {
		return err
	}
	if d.B3 == "" || d.B4 == "" {
		return errors.New("bili: missing browser identifiers")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	a := c.auth
	if a.Buvid3 == "" {
		a.Buvid3 = d.B3
	}
	if a.Buvid4 == "" {
		a.Buvid4 = d.B4
	}
	if a.BNut == "" {
		a.BNut = num(time.Now().Unix())
	}
	c.setLocked(a)
	return nil
}

func num(n int64) string { return strconv.FormatInt(n, 10) }

type requestOptions struct {
	jsonBody []byte
	cookies  bool
	headers  map[string]string
}

func (c *Client) request(ctx context.Context, endpoint string, q, form url.Values) ([]byte, []*http.Cookie, error) {
	return c.doRequest(ctx, endpoint, q, form, requestOptions{cookies: true})
}

func (c *Client) doRequest(ctx context.Context, endpoint string, q, form url.Values, opts requestOptions) ([]byte, []*http.Cookie, error) {
	method := http.MethodGet
	var body io.Reader
	if opts.jsonBody != nil {
		method = http.MethodPost
		body = bytes.NewReader(opts.jsonBody)
	} else if form != nil {
		method = http.MethodPost
		body = strings.NewReader(form.Encode())
	}
	if len(q) > 0 {
		endpoint += "?" + encodeQuery(q)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, nil, err
	}
	if c.inCooldown(req.URL.Path) {
		return nil, nil, ErrRateLimited
	}
	for k, v := range c.StreamHeaders() {
		req.Header.Set(k, v)
	}
	req.Header.Set("Origin", site)
	req.Header.Set("Accept-Encoding", "gzip")
	for k, v := range opts.headers {
		req.Header.Set(k, v)
	}
	if opts.jsonBody != nil {
		req.Header.Set("Content-Type", "application/json")
	} else if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if opts.cookies {
		c.mu.RLock()
		cookies := c.jar.Cookies(req.URL)
		c.mu.RUnlock()
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
	}
	res, err := c.http.Do(req)
	if err != nil {
		if u, ok := err.(*url.Error); ok && q.Has("access_key") {
			return nil, nil, u.Err
		}
		return nil, nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		if isRiskStatus(res.StatusCode) {
			c.markCooldown(req.URL.Path)
		}
		return nil, nil, &HTTPError{Path: req.URL.Path, Status: res.StatusCode}
	}
	var r io.Reader = res.Body
	if strings.EqualFold(res.Header.Get("Content-Encoding"), "gzip") {
		z, err := gzip.NewReader(r)
		if err != nil {
			return nil, nil, err
		}
		defer z.Close()
		r = z
	}
	const limit = 32 << 20
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if len(b) > limit {
		return nil, nil, errors.New("bili: response exceeds 32 MiB")
	}
	return b, res.Cookies(), err
}

type HTTPError struct {
	Path   string
	Status int
}

func (e *HTTPError) Error() string { return fmt.Sprintf("bili %s: HTTP %d", e.Path, e.Status) }

type APIError struct {
	Code    int
	Message string
}

func (e *APIError) Error() string { return fmt.Sprintf("bili: %d %s", e.Code, e.Message) }

func (c *Client) call(ctx context.Context, endpoint string, q, form url.Values, out any) ([]*http.Cookie, error) {
	return c.callWithOptions(ctx, endpoint, q, form, out, requestOptions{cookies: true})
}

func (c *Client) callWithOptions(ctx context.Context, endpoint string, q, form url.Values, out any, opts requestOptions) ([]*http.Cookie, error) {
	b, cookies, err := c.doRequest(ctx, endpoint, q, form, opts)
	if err != nil {
		return nil, err
	}
	var env struct {
		Code    *int
		Message string
		Data    json.RawMessage
		Result  json.RawMessage
	}
	if err = json.Unmarshal(b, &env); err != nil {
		return nil, err
	}
	if env.Code == nil {
		return nil, errors.New("bili: missing response code")
	}
	// Guest navigation still supplies valid WBI images.
	if *env.Code != 0 && !(*env.Code == -101 && endpoint == api+navPath && isKeyRequest(out)) {
		if isRiskCode(*env.Code) {
			if u, err := url.Parse(endpoint); err == nil {
				c.markCooldown(u.Path)
			}
		}
		return nil, &APIError{*env.Code, env.Message}
	}
	if out != nil {
		if strings.HasPrefix(endpoint, api+"/pgc/") && len(env.Result) > 0 && string(env.Result) != "null" {
			env.Data = env.Result
		}
		if len(env.Data) == 0 || string(env.Data) == "null" {
			return nil, errors.New("bili: missing data")
		}
		if err = json.Unmarshal(env.Data, out); err != nil {
			return nil, fmt.Errorf("bili %s: %w", endpoint, err)
		}
	}
	return cookies, nil
}

func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	_, err := c.call(ctx, api+path, q, nil, out)
	return err
}

func (c *Client) signed(ctx context.Context, path string, q url.Values, out any) error {
	if err := c.EnsureBuvid(ctx); err != nil {
		return err
	}
	return c.signedRequest(ctx, path, q, out, true)
}

func (c *Client) signedRequest(ctx context.Context, path string, q url.Values, out any, sendCookies bool) error {
	return c.signedRequestWithHeaders(ctx, path, q, out, sendCookies, nil)
}

func (c *Client) signedRequestWithHeaders(ctx context.Context, path string, q url.Values, out any, sendCookies bool, headers map[string]string) error {
	if c.inCooldown(path) {
		return ErrRateLimited
	}
	params, err := c.SignWBI(ctx, q)
	if err != nil {
		return err
	}
	_, err = c.callWithOptions(ctx, api+path, params, nil, out, requestOptions{cookies: sendCookies, headers: headers})
	return err
}

// signedGuest signs a guest-safe WBI request without browser identifiers;
// logged-in sessions keep the regular signed path.
func (c *Client) signedGuest(ctx context.Context, path string, q url.Values, out any) error {
	if c.IsLoggedIn() {
		return c.signed(ctx, path, q, out)
	}
	return c.signedRequest(ctx, path, q, out, false)
}
