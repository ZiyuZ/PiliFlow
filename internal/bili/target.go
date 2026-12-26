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

// BVIDForAID converts a numeric archive ID without a network lookup.
// Bilibili's public video ID format encodes the 51-bit aid in nine base58 digits.
func BVIDForAID(aid int64) string {
	if aid <= 0 || aid >= 1<<51 {
		return ""
	}
	const alphabet = "FcwAPNKTMug3GV5Lj7EJnHpWsx4tb8haYeviqBz6rkCy12mUSDQX9RdoZf"
	id := []byte("BV1000000000")
	n := (1<<51 | aid) ^ 23442827791579
	for _, pos := range []int{11, 10, 3, 8, 4, 6, 5, 7, 9} {
		id[pos] = alphabet[n%58]
		n /= 58
	}
	return string(id)
}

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

// ParseLiveTarget extracts a live room ID from a live.bilibili.com URL.
func ParseLiveTarget(input string) (int64, bool) {
	input = strings.TrimSpace(input)
	if input == "" {
		return 0, false
	}
	if !strings.Contains(input, "://") {
		input = "https://" + strings.TrimPrefix(input, "//")
	}
	u, err := url.Parse(input)
	if err != nil || u.User != nil || u.Port() != "" {
		return 0, false
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return 0, false
	}
	switch strings.ToLower(u.Hostname()) {
	case "live.bilibili.com", "www.live.bilibili.com", "m.live.bilibili.com":
	default:
		return 0, false
	}
	for _, seg := range strings.Split(strings.Trim(u.Path, "/"), "/") {
		if seg == "" {
			continue
		}
		n, err := strconv.ParseInt(seg, 10, 64)
		if err == nil {
			if n > 0 {
				return n, true
			}
			return 0, false
		}
	}
	return 0, false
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
