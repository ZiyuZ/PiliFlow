package bili

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// RegionIDs uses the web archive partition IDs.
var RegionIDs = map[string]int{"番剧": 13, "国创": 167, "科技": 188, "知识": 36, "游戏": 4, "动画": 1, "音乐": 3, "影视": 181, "生活": 160, "美食": 211, "汽车": 223}

func first(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func mediaURL(s string) string {
	if strings.HasPrefix(s, "//") {
		return "https:" + s
	}
	return s
}

func paging(page int) url.Values { return url.Values{"pn": {strconv.Itoa(max(1, page))}, "ps": {"20"}} }

func duration(s string) int {
	total := 0
	for _, part := range strings.Split(s, ":") {
		n, err := strconv.Atoi(part)
		if err != nil {
			return 0
		}
		total = total*60 + n
	}
	return total
}

type owner struct {
	Mid        int64
	Name, Face string
}

type reason string

func (r *reason) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		return json.Unmarshal(b, (*string)(r))
	}
	var d struct{ Content string }
	if err := json.Unmarshal(b, &d); err != nil {
		return err
	}
	*r = reason(d.Content)
	return nil
}

type archive struct {
	ID, Aid, Cid           int64
	Bvid, Title, Pic, Desc string
	Duration               int
	Pubdate                int64
	Owner                  owner
	Stat                   struct{ View, Danmaku, Like, Coin, Favorite, Share int64 }
	RcmdReason             reason `json:"rcmd_reason"`
}

func (a archive) item() VideoItem {
	aid := a.Aid
	if aid == 0 {
		aid = a.ID
	}
	return VideoItem{
		BVID:        a.Bvid,
		AID:         aid,
		CID:         a.Cid,
		Title:       a.Title,
		Author:      a.Owner.Name,
		AuthorMID:   a.Owner.Mid,
		AuthorFace:  mediaURL(a.Owner.Face),
		CoverURL:    mediaURL(a.Pic),
		DurationSec: a.Duration,
		Views:       a.Stat.View,
		Danmaku:     a.Stat.Danmaku,
		PubDate:     a.Pubdate,
		Desc:        a.Desc,
		Reason:      string(a.RcmdReason),
	}
}

func videos(rows []archive) []VideoItem {
	items := make([]VideoItem, 0, len(rows))
	for _, a := range rows {
		if a.Bvid != "" {
			items = append(items, a.item())
		}
	}
	return items
}

func (c *Client) HomeFeed(ctx context.Context, freshIdx int) ([]VideoItem, error) {
	idx := strconv.Itoa(freshIdx)
	op := "0"
	if freshIdx > 0 {
		op = "4"
	}
	q := url.Values{"fresh_idx": {idx}, "fresh_type": {op}, "brush": {idx}, "ps": {"20"}, "version": {"1"}, "homepage_ver": {"1"}, "feed_version": {"V8"}}
	var d struct{ Item []archive }
	if err := c.signed(ctx, "/x/web-interface/wbi/index/top/feed/rcmd", q, &d); err != nil {
		return nil, err
	}
	return videos(d.Item), nil
}

func (c *Client) RegionFeed(ctx context.Context, rid, page int) ([]VideoItem, error) {
	page = max(1, page)
	// ranking/v2 rejects these PGC partitions with -400; newlist returns their
	// regular BV archives directly.
	if rid == 13 || rid == 167 {
		return c.regionArchives(ctx, rid, page)
	}
	items, err := c.archiveListSigned(ctx, "/x/web-interface/ranking/v2", url.Values{"rid": {strconv.Itoa(rid)}, "type": {"all"}})
	if err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && (apiErr.Code == -400 || apiErr.Code == -404) {
			return c.regionArchives(ctx, rid, page)
		}
		return nil, err
	}
	if page > (len(items)+19)/20 {
		return nil, nil
	}
	start := (page - 1) * 20
	return items[start:min(start+20, len(items))], nil
}

func (c *Client) archiveList(ctx context.Context, path string, q url.Values) ([]VideoItem, error) {
	var d struct{ List []archive }
	if err := c.get(ctx, path, q, &d); err != nil {
		return nil, err
	}
	return videos(d.List), nil
}

func (c *Client) archiveListSigned(ctx context.Context, path string, q url.Values) ([]VideoItem, error) {
	var d struct{ List []archive }
	if err := c.signed(ctx, path, q, &d); err != nil {
		return nil, err
	}
	return videos(d.List), nil
}

func (c *Client) regionArchives(ctx context.Context, rid, page int) ([]VideoItem, error) {
	q := paging(page)
	q.Set("rid", strconv.Itoa(rid))
	var d struct{ Archives []archive }
	if err := c.get(ctx, "/x/web-interface/newlist", q, &d); err != nil {
		return nil, err
	}
	items := videos(d.Archives)
	if page == 1 {
		ids := make([]string, len(items))
		for i, item := range items {
			ids[i] = item.BVID
		}
		c.mu.Lock()
		if c.regionFirst == nil {
			c.regionFirst = make(map[int][]string)
		}
		c.regionFirst[rid] = ids
		c.mu.Unlock()
		return items, nil
	}
	c.mu.RLock()
	first := c.regionFirst[rid]
	c.mu.RUnlock()
	if len(first) == len(items) && len(items) > 0 {
		same := true
		for i, item := range items {
			if item.BVID != first[i] {
				same = false
				break
			}
		}
		// newlist can ignore pn for some partitions; stop instead of repeating page 1.
		if same {
			return nil, nil
		}
	}
	return items, nil
}

func (c *Client) Popular(ctx context.Context, page int) ([]VideoItem, error) {
	return c.archiveList(ctx, "/x/web-interface/popular", paging(page))
}

func (c *Client) WatchLater(ctx context.Context) ([]VideoItem, error) {
	return c.archiveList(ctx, "/x/v2/history/toview/web", nil)
}

func (c *Client) AddWatchLater(ctx context.Context, bvid string) error {
	csrf := c.Cookies().BiliJCT
	if csrf == "" {
		return errors.New("bili: missing CSRF cookie")
	}
	_, err := c.call(ctx, api+"/x/v2/history/toview/add", nil, url.Values{"bvid": {bvid}, "csrf": {csrf}}, nil)
	return err
}

var highlight = regexp.MustCompile(`(?i)</?em\b[^>]*>`)

func (c *Client) SearchVideos(ctx context.Context, keyword string, page int) ([]VideoItem, error) {
	q := url.Values{"keyword": {keyword}, "page": {strconv.Itoa(max(1, page))}, "search_type": {"video"}}
	var d struct {
		Result []struct {
			Bvid, Title, Author, Pic, Description, Duration string
			Aid, Mid, Play, Pubdate                         int64
			VideoReview                                     int64  `json:"video_review"`
			Face                                            string `json:"upic"`
		}
	}
	if err := c.signed(ctx, "/x/web-interface/wbi/search/type", q, &d); err != nil {
		return nil, err
	}
	var items []VideoItem
	for _, v := range d.Result {
		if v.Bvid == "" {
			continue
		}
		items = append(items, VideoItem{
			BVID:        v.Bvid,
			AID:         v.Aid,
			Title:       html.UnescapeString(highlight.ReplaceAllString(v.Title, "")),
			Author:      v.Author,
			AuthorMID:   v.Mid,
			AuthorFace:  mediaURL(v.Face),
			CoverURL:    mediaURL(v.Pic),
			DurationSec: duration(v.Duration),
			Views:       v.Play,
			Danmaku:     v.VideoReview,
			PubDate:     v.Pubdate,
			Desc:        v.Description,
		})
	}
	return items, nil
}

func (c *Client) FavFolders(ctx context.Context, mid int64) ([]FavFolder, error) {
	var d struct{ List []FavFolder }
	err := c.get(ctx, "/x/v3/fav/folder/created/list-all", url.Values{"up_mid": {num(mid)}}, &d)
	return d.List, err
}

func (c *Client) FavVideos(ctx context.Context, mediaID int64, page int) ([]VideoItem, error) {
	q := paging(page)
	q.Set("media_id", num(mediaID))
	q.Set("order", "mtime")
	var d struct {
		Medias []struct {
			ID, Pubtime               int64
			Bvid, Title, Cover, Intro string
			Duration                  int
			Upper                     owner
			Counts                    struct{ Play, Danmaku int64 } `json:"cnt_info"`
		}
	}
	if err := c.get(ctx, "/x/v3/fav/resource/list", q, &d); err != nil {
		return nil, err
	}
	var items []VideoItem
	for _, v := range d.Medias {
		if v.Bvid == "" {
			continue
		}
		items = append(items, VideoItem{
			BVID:        v.Bvid,
			AID:         v.ID,
			Title:       v.Title,
			Author:      v.Upper.Name,
			AuthorMID:   v.Upper.Mid,
			AuthorFace:  mediaURL(v.Upper.Face),
			CoverURL:    mediaURL(v.Cover),
			DurationSec: v.Duration,
			Views:       v.Counts.Play,
			Danmaku:     v.Counts.Danmaku,
			PubDate:     v.Pubtime,
			Desc:        v.Intro,
		})
	}
	return items, nil
}

func (c *Client) History(ctx context.Context, maxID, viewAt int64) ([]VideoItem, int64, int64, error) {
	q := url.Values{"max": {num(maxID)}, "view_at": {num(viewAt)}, "type": {"archive"}, "ps": {"20"}}
	var d struct {
		Cursor struct {
			Max    int64
			ViewAt int64 `json:"view_at"`
		}
		List []struct {
			Title, Cover string
			Duration     int
			Author       string `json:"author_name"`
			Mid          int64  `json:"author_mid"`
			Face         string `json:"author_face"`
			History      struct {
				Bvid     string
				Oid, Cid int64
			}
		}
	}
	if err := c.get(ctx, "/x/web-interface/history/cursor", q, &d); err != nil {
		return nil, 0, 0, err
	}
	var items []VideoItem
	for _, v := range d.List {
		if v.History.Bvid == "" {
			continue
		}
		items = append(items, VideoItem{
			BVID:        v.History.Bvid,
			AID:         v.History.Oid,
			CID:         v.History.Cid,
			Title:       v.Title,
			Author:      v.Author,
			AuthorMID:   v.Mid,
			AuthorFace:  mediaURL(v.Face),
			CoverURL:    mediaURL(v.Cover),
			DurationSec: v.Duration,
		})
	}
	return items, d.Cursor.Max, d.Cursor.ViewAt, nil
}
