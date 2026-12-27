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
	t, ok := ParseLink(input)
	return t.RoomID, ok && t.RoomID > 0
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

// LinkTarget is a validated destination, never a URL to fetch directly.
type LinkTarget struct {
	CommentID, CommentRoot int64
	Part, Seconds          int
	Timed                  bool
	SeasonID, EpisodeID    int64
	ArticleID, OpusID      int64
	BVID                   string
	AID, RoomID, MID       int64
}

// Construct external reading links from typed IDs. Never launch a server-supplied URL.
func (t LinkTarget) ReadingURL() string {
	switch {
	case t.ArticleID > 0:
		return site + "/read/cv" + num(t.ArticleID)
	case t.OpusID > 0:
		return site + "/opus/" + num(t.OpusID)
	}
	return ""
}

func readingTarget(path string) (LinkTarget, bool) {
	kind, raw, ok := strings.Cut(path, "/")
	if !ok || strings.Contains(raw, "/") {
		return LinkTarget{}, false
	}
	switch kind {
	case "read":
		id := pathID(strings.TrimPrefix(raw, "cv"))
		return LinkTarget{ArticleID: id}, id > 0
	case "opus":
		id := pathID(raw)
		return LinkTarget{OpusID: id}, id > 0
	}
	return LinkTarget{}, false
}

func ParseLink(input string) (LinkTarget, bool) {
	return resolveLink(context.Background(), nil, input, false)
}
func (c *Client) ResolveLink(ctx context.Context, input string) (LinkTarget, bool) {
	return resolveLink(ctx, c.http.Transport, input, true)
}
func resolveTarget(ctx context.Context, transport http.RoundTripper, input string) (string, int64, bool) {
	t, ok := resolveLink(ctx, transport, input, true)
	return t.BVID, t.AID, ok && (t.BVID != "" || t.AID != 0)
}
func videoTarget(id string) (LinkTarget, bool) {
	bv, aid, ok := parseID(id)
	return LinkTarget{BVID: bv, AID: aid}, ok
}
func pathID(s string) int64 {
	first, _, _ := strings.Cut(s, "/")
	n, err := strconv.ParseInt(first, 10, 64)
	if err != nil || n <= 0 || strings.HasPrefix(first, "+") {
		return 0
	}
	return n
}
func pgcTarget(id string) (LinkTarget, bool) {
	if len(id) < 3 || strings.Contains(id, "/") {
		return LinkTarget{}, false
	}
	n := pathID(id[2:])
	switch strings.ToLower(id[:2]) {
	case "ep":
		return LinkTarget{EpisodeID: n}, n > 0
	case "ss":
		return LinkTarget{SeasonID: n}, n > 0
	}
	return LinkTarget{}, false
}
func playbackLink(u *url.URL, t LinkTarget, ok bool) (LinkTarget, bool) {
	if !ok {
		return LinkTarget{}, false
	}
	q := u.Query()
	if t.BVID != "" || t.AID > 0 {
		t.CommentID, _ = strconv.ParseInt(strings.TrimPrefix(u.Fragment, "reply"), 10, 64)
		if t.CommentID == 0 {
			t.CommentID, _ = strconv.ParseInt(q.Get("rpid"), 10, 64)
		}
		t.CommentRoot, _ = strconv.ParseInt(q.Get("root"), 10, 64)
		if p, e := strconv.ParseUint(q.Get("p"), 10, 31); e == nil {
			t.Part = int(p)
		}
	}
	if sec, e := strconv.ParseUint(q.Get("t"), 10, 31); e == nil {
		t.Seconds = int(sec)
		t.Timed = true
	}
	return t, true
}
func resolveLink(ctx context.Context, transport http.RoundTripper, input string, follow bool) (LinkTarget, bool) {
	input = strings.TrimSpace(input)
	if len(input) > 2 && strings.EqualFold(input[:2], "cv") && !strings.Contains(input, "/") {
		id := pathID(input[2:])
		return LinkTarget{ArticleID: id}, id > 0
	}
	if t, ok := pgcTarget(input); ok {
		return t, true
	}
	if bv, aid, ok := parseID(input); ok {
		return LinkTarget{BVID: bv, AID: aid}, true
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
		case "space.bilibili.com":
			mid := pathID(p)
			return LinkTarget{MID: mid}, mid > 0
		case "live.bilibili.com", "www.live.bilibili.com", "m.live.bilibili.com":
			for part := range strings.SplitSeq(p, "/") {
				if id, err := strconv.ParseInt(part, 10, 64); err == nil {
					if id > 0 {
						return LinkTarget{RoomID: id}, true
					}
					break
				}
			}
			return LinkTarget{}, false
		case "bilibili.com", "www.bilibili.com", "m.bilibili.com":
			if id, ok := strings.CutPrefix(p, "bangumi/play/"); ok {
				t, ok := pgcTarget(id)
				return playbackLink(u, t, ok)
			}
			if id, ok := strings.CutPrefix(p, "video/"); ok {
				t, ok := videoTarget(id)
				return playbackLink(u, t, ok)
			}
			return readingTarget(p)
		case "b23.tv", "bili2233.cn":
			if id, ok := strings.CutPrefix(p, "video/"); ok {
				t, ok := videoTarget(id)
				return playbackLink(u, t, ok)
			}
			if bv, aid, ok := parseID(p); ok {
				return playbackLink(u, LinkTarget{BVID: bv, AID: aid}, true)
			}
			if !follow || !shortCode.MatchString(p) || hops == 3 {
				return LinkTarget{}, false
			}
			req, e := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+u.Hostname()+"/"+p, nil)
			if e != nil {
				return LinkTarget{}, false
			}
			req.Header.Set("User-Agent", userAgent)
			client := http.Client{Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			res, e := client.Do(req)
			if e != nil {
				return LinkTarget{}, false
			}
			res.Body.Close()
			if res.StatusCode < 300 || res.StatusCode >= 400 {
				return LinkTarget{}, false
			}
			u, err = res.Location()
		default:
			return LinkTarget{}, false
		}
	}
	return LinkTarget{}, false
}
