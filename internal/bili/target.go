package bili

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	bvID      = regexp.MustCompile(`^(?i:bv)1[0-9A-Za-z]{9}$`)
	avID      = regexp.MustCompile(`^(?i:av)[0-9]+$`)
	shortCode = regexp.MustCompile(`^[0-9A-Za-z_-]{1,64}$`)
)

func parseID(id string) (string, int64, bool) {
	if bvID.MatchString(id) {
		return "BV" + id[2:], 0, true
	}
	if avID.MatchString(id) {
		n, err := strconv.ParseInt(id[2:], 10, 64)
		if err == nil && n > 0 {
			return "", n, true
		}
	}
	return "", 0, false
}

// ParseVideoTarget resolves opaque short codes with a bounded, cookie-free request.
// Use ResolveVideoTarget when the caller needs cancellation.
func ParseVideoTarget(input string) (string, int64, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return resolveTarget(ctx, http.DefaultTransport, input)
}

func (c *Client) ResolveVideoTarget(ctx context.Context, input string) (string, int64, bool) {
	return resolveTarget(ctx, c.http.Transport, input)
}

func resolveTarget(ctx context.Context, transport http.RoundTripper, input string) (string, int64, bool) {
	input = strings.TrimSpace(input)
	if bv, aid, ok := parseID(input); ok {
		return bv, aid, true
	}
	if !strings.Contains(input, "://") {
		input = "https://" + strings.TrimPrefix(input, "//")
	}
	u, err := url.Parse(input)
	for hops := 0; err == nil && hops <= 3; hops++ {
		if u.User != nil || u.Port() != "" || (u.Scheme != "https" && u.Scheme != "http") {
			break
		}
		p := strings.Trim(u.Path, "/")
		switch strings.ToLower(u.Hostname()) {
		case "bilibili.com", "www.bilibili.com", "m.bilibili.com":
			if id, ok := strings.CutPrefix(p, "video/"); ok {
				return parseID(id)
			}
			return "", 0, false
		case "b23.tv", "bili2233.cn":
			if id, ok := strings.CutPrefix(p, "video/"); ok {
				return parseID(id)
			}
			if bv, aid, ok := parseID(p); ok {
				return bv, aid, true
			}
			if !shortCode.MatchString(p) || hops == 3 {
				return "", 0, false
			}
			req, e := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+u.Hostname()+"/"+p, nil)
			if e != nil {
				return "", 0, false
			}
			req.Header.Set("User-Agent", userAgent)
			client := http.Client{Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			res, e := client.Do(req)
			if e != nil {
				return "", 0, false
			}
			res.Body.Close()
			if res.StatusCode < 300 || res.StatusCode >= 400 {
				return "", 0, false
			}
			u, err = res.Location()
		default:
			return "", 0, false
		}
	}
	return "", 0, false
}
