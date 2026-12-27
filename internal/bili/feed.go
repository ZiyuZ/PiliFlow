package bili

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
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
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "//") {
		return "https:" + s
	}
	if len(s) >= 7 && strings.EqualFold(s[:7], "http://") {
		if secure := "https://" + s[7:]; IsAllowedMediaHost(secure) {
			return secure
		}
	}
	return s
}

// AllowedMediaURL upgrades legacy Bilibili links before validating the target.
func AllowedMediaURL(raw string) string {
	target := mediaURL(raw)
	if !IsAllowedMediaHost(target) {
		return ""
	}
	return target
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

// List endpoints expose different markers for the same content category.
// None of these say whether the current viewer has access.
type chargingMeta struct {
	Exclusive   bool                 `json:"is_upower_exclusive"`
	ChargingArc bool                 `json:"is_charging_arc"`
	ChargingPay struct{ Level *int } `json:"charging_pay"`
}

func (m chargingMeta) exclusive() bool {
	return m.Exclusive || m.ChargingArc || m.ChargingPay.Level != nil
}

type archive struct {
	chargingMeta
	ID, Aid, Cid           int64
	Bvid, Title, Pic, Desc string
	Duration               int
	Progress               int
	PlaybackPercent        float64 `json:"playback_position"`
	Pubdate                int64
	Owner                  owner
	Stat                   struct {
		View, Danmaku, Coin, Favorite, Share int64
		Like                                 *int64
	}
	RcmdReason reason `json:"rcmd_reason"`
}

func (a archive) item() VideoItem {
	aid := a.Aid
	if aid == 0 {
		aid = a.ID
	}
	return VideoItem{
		ChargingExclusive: a.exclusive(),
		BVID:              a.Bvid,
		AID:               aid,
		CID:               a.Cid,
		Title:             a.Title,
		Author:            a.Owner.Name,
		AuthorMID:         a.Owner.Mid,
		AuthorFace:        mediaURL(a.Owner.Face),
		CoverURL:          mediaURL(a.Pic),
		DurationSec:       a.Duration,
		ProgressSec:       a.Progress,
		PlaybackPercent:   a.PlaybackPercent,
		Views:             a.Stat.View,
		Danmaku:           a.Stat.Danmaku,
		PubDate:           a.Pubdate,
		Desc:              a.Desc,
		Reason:            string(a.RcmdReason),
	}
}

func videos(rows []archive) []VideoItem {
	return archiveItems(rows, false)
}

func archiveItems(rows []archive, home bool) []VideoItem {
	items := make([]VideoItem, 0, len(rows))
	for _, r := range rows {
		if r.Bvid == "" {
			continue
		}
		v := r.item()
		if home && v.Views > 0 && r.Stat.Like != nil && *r.Stat.Like >= 0 {
			pct := 100 * float64(*r.Stat.Like) / float64(v.Views)
			v.HomeLikePct = &pct
		}
		items = append(items, v)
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
	return archiveItems(d.Item, true), nil
}

// The ranking is a single snapshot. Only the legacy archive listing has pages.
func (c *Client) RegionFeed(ctx context.Context, rid, page int) ([]VideoItem, bool, error) {
	if page <= 1 {
		var d struct{ List []archive }
		err := c.signed(ctx, "/x/web-interface/ranking/v2", url.Values{"rid": {strconv.Itoa(rid)}, "type": {"all"}}, &d)
		if err == nil {
			return videos(d.List), false, nil
		}
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.Code != -400 && apiErr.Code != -404 {
			return nil, false, err
		}
	}
	q := paging(page)
	q.Set("rid", strconv.Itoa(rid))
	var d struct{ Archives []archive }
	if err := c.get(ctx, "/x/web-interface/newlist", q, &d); err != nil {
		return nil, false, err
	}
	return videos(d.Archives), len(d.Archives) >= 20, nil
}

func (c *Client) archiveList(ctx context.Context, path string, q url.Values) ([]VideoItem, error) {
	var d struct{ List []archive }
	if err := c.get(ctx, path, q, &d); err != nil {
		return nil, err
	}
	return videos(d.List), nil
}

func (c *Client) Popular(ctx context.Context, page int) ([]VideoItem, error) {
	return c.archiveList(ctx, "/x/web-interface/popular", paging(page))
}

func (c *Client) WatchLater(ctx context.Context) ([]VideoItem, error) {
	return c.archiveList(ctx, "/x/v2/history/toview/web", nil)
}

func (c *Client) AddWatchLater(ctx context.Context, bvid string) error {
	return c.postInteraction(ctx, "/x/v2/history/toview/add", url.Values{"bvid": {bvid}}, nil)
}

func (c *Client) FavFolders(ctx context.Context, mid int64) ([]FavFolder, error) {
	var d struct{ List []FavFolder }
	err := c.get(ctx, "/x/v3/fav/folder/created/list-all", url.Values{"up_mid": {num(mid)}}, &d)
	return d.List, err
}

func (c *Client) History(ctx context.Context, maxID, viewAt int64) ([]VideoItem, int64, int64, error) {
	q := url.Values{"max": {num(maxID)}, "view_at": {num(viewAt)}, "type": {"archive"}, "ps": {"20"}}
	var d historyResult
	if err := c.get(ctx, "/x/web-interface/history/cursor", q, &d); err != nil {
		return nil, 0, 0, err
	}
	return d.videos(), d.Cursor.Max, d.Cursor.ViewAt, nil
}

func (c *Client) SearchHistory(ctx context.Context, keyword string, page int) ([]VideoItem, bool, error) {
	q := url.Values{"pn": {strconv.Itoa(max(1, page))}, "keyword": {strings.TrimSpace(keyword)}, "business": {"archive"}}
	var d historyResult
	if err := c.get(ctx, "/x/web-interface/history/search", q, &d); err != nil {
		return nil, false, err
	}
	items := d.videos()
	return items, len(items) > 0 && (d.HasMore == nil || *d.HasMore), nil
}

type historyResult struct {
	HasMore *bool `json:"has_more"`
	Cursor  struct {
		Max    int64
		ViewAt int64 `json:"view_at"`
	}
	List []struct {
		Title, Cover string
		Duration     int
		Progress     int
		ViewAt       int64  `json:"view_at"`
		Author       string `json:"author_name"`
		Mid          int64  `json:"author_mid"`
		Face         string `json:"author_face"`
		History      struct {
			Bvid     string
			Oid, Cid int64
		}
	}
}

func (d historyResult) videos() []VideoItem {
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
			ProgressSec: v.Progress,
			ViewedAt:    v.ViewAt,
		})
	}
	return items
}
