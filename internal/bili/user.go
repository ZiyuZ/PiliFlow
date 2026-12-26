package bili

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

func (c *Client) FetchUserCard(ctx context.Context, mid int64) (UserCard, error) {
	var d struct {
		Card struct {
			MID              json.Number
			Name, Face, Sign string
			Fans, Attention  int64
		}
		ArchiveCount int64 `json:"archive_count"`
		Follower     *int64
		Following    bool
	}
	if err := c.get(ctx, "/x/web-interface/card", url.Values{"mid": {num(mid)}, "photo": {"false"}}, &d); err != nil {
		return UserCard{}, err
	}
	if d.Card.MID != "" {
		id, err := d.Card.MID.Int64()
		if err != nil {
			return UserCard{}, err
		}
		mid = id
	}
	followers := d.Card.Fans
	if d.Follower != nil {
		followers = *d.Follower
	}
	return UserCard{MID: mid, Name: d.Card.Name, Face: mediaURL(d.Card.Face), Sign: d.Card.Sign,
		Follower: followers, Following: d.Card.Attention, ArchiveCount: d.ArchiveCount, Followed: d.Following}, nil
}

// Space listings may hide a video's play count as "--".
type playCount int64

func (p *playCount) UnmarshalJSON(b []byte) error {
	if string(b) == `"--"` {
		*p = 0
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	if n == "" {
		*p = 0
		return nil
	}
	v, err := n.Int64()
	*p = playCount(v)
	return err
}

type spaceVideosData struct {
	List struct {
		VList []struct {
			BVID, Title, Author, Pic, Length, Description string
			AID, MID, Created                             int64
			Play                                          playCount
			PlaybackPercent                               float64 `json:"playback_position"`
			VideoReview                                   int64   `json:"video_review"`
		}
	}
	Page struct{ PN, PS, Count int }
}

func retryableSpaceError(err error) bool {
	if errors.Is(err, ErrRateLimited) {
		return false
	}
	var httpErr *HTTPError
	if errors.As(err, &httpErr) && httpErr.Status == http.StatusPreconditionFailed {
		return true
	}
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Code == -352
}

func (c *Client) FetchUserVideos(ctx context.Context, mid int64, order string, page int) (UserVideosPage, error) {
	if order != "click" && order != "stow" {
		order = "pubdate"
	}
	page = max(1, page)
	q := url.Values{
		"mid": {num(mid)}, "order": {order}, "pn": {strconv.Itoa(page)}, "ps": {"30"},
		"tid": {"0"}, "keyword": {""}, "platform": {"web"}, "web_location": {"1550101"},
		"order_avoided": {"true"}, "dm_img_list": {"[]"},
		"dm_img_str":       {"V2ViR0wgMS4wIChPcGVuR0wgRVMgMi4wIENocm9taXVtKQ"},
		"dm_cover_img_str": {"QU5HTEUgKE5WSURJQSkgRDMxMSk"},
		"dm_img_inter":     {`{"ds":[],"wh":[0,0,0],"of":[0,0,0]}`},
	}
	headers := map[string]string{"Referer": "https://space.bilibili.com/" + num(mid) + "/video"}
	if err := c.EnsureBuvid(ctx); err != nil {
		return UserVideosPage{}, err
	}
	var d spaceVideosData
	var err error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			// Let the single WBI-refresh retry through before honoring cooldown.
			c.clearCooldown("/x/space/wbi/arc/search")
			c.resetWBI()
			timer := time.NewTimer(400 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return UserVideosPage{}, ctx.Err()
			case <-timer.C:
			}
		}
		d = spaceVideosData{}
		d.Page.PN, d.Page.PS = page, 30
		err = c.signedRequestWithHeaders(ctx, "/x/space/wbi/arc/search", q, &d, true, headers)
		if err == nil || !retryableSpaceError(err) {
			break
		}
	}
	if err != nil {
		return UserVideosPage{}, err
	}
	result := UserVideosPage{Total: d.Page.Count, HasMore: d.Page.PN*d.Page.PS < d.Page.Count}
	for _, v := range d.List.VList {
		if v.MID == 0 {
			v.MID = mid
		}
		result.Items = append(result.Items, VideoItem{
			BVID: v.BVID, AID: v.AID, Title: v.Title, Author: v.Author, AuthorMID: v.MID, CoverURL: mediaURL(v.Pic),
			DurationSec: duration(v.Length), PlaybackPercent: v.PlaybackPercent,
			Views: int64(v.Play), Danmaku: v.VideoReview, PubDate: v.Created, Desc: v.Description,
		})
	}
	return result, nil
}
