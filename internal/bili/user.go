package bili

import (
	"context"
	"encoding/json"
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

type spaceVideosData struct {
	List struct {
		VList []struct {
			chargingMeta
			BVID, Title, Author, Pic, Length, Description string
			AID, MID, Created                             int64
			Play                                          flexInt64
			PlaybackPercent                               float64 `json:"playback_position"`
			VideoReview                                   int64   `json:"video_review"`
		}
	}
	Page struct{ PN, PS, Count int }
}

func (c *Client) FetchUserVideos(ctx context.Context, mid int64, order, keyword string, page int) (UserVideosPage, error) {
	if order != "click" && order != "stow" {
		order = "pubdate"
	}
	page = max(1, page)
	q := url.Values{
		"mid": {num(mid)}, "order": {order}, "pn": {strconv.Itoa(page)}, "ps": {"30"},
		"tid": {"0"}, "keyword": {keyword}, "platform": {"web"}, "web_location": {"1550101"},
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
		if !retryableWBIError(err) {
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
			ChargingExclusive: v.exclusive(),
			BVID:              v.BVID, AID: v.AID, Title: v.Title, Author: v.Author, AuthorMID: v.MID, CoverURL: mediaURL(v.Pic),
			DurationSec: duration(v.Length), PlaybackPercent: v.PlaybackPercent,
			Views: int64(v.Play), Danmaku: v.VideoReview, PubDate: v.Created, Desc: v.Description,
		})
	}
	return result, nil
}

type UserCollection struct {
	ID     int64
	Title  string
	Series bool
	Count  int
}

func (c *Client) UserCollections(ctx context.Context, mid int64, page int) ([]UserCollection, bool, error) {
	type entry struct {
		Meta struct {
			Season int64 `json:"season_id"`
			Series int64 `json:"series_id"`
			Name   string
			Total  int
		}
	}
	var d struct {
		Lists struct {
			Seasons []entry `json:"seasons_list"`
			Series  []entry `json:"series_list"`
			Page    struct{ Total int }
		} `json:"items_lists"`
	}
	q := url.Values{"mid": {num(mid)}, "page_num": {strconv.Itoa(page)}, "page_size": {"20"}}
	if err := c.signed(ctx, "/x/polymer/web-space/seasons_series_list", q, &d); err != nil {
		return nil, false, err
	}
	var rows []UserCollection
	for _, v := range append(d.Lists.Seasons, d.Lists.Series...) {
		m := v.Meta
		id := m.Season
		if id == 0 {
			id = m.Series
		}
		if id > 0 {
			rows = append(rows, UserCollection{ID: id, Title: m.Name, Series: m.Season == 0, Count: m.Total})
		}
	}
	return rows, page*20 < d.Lists.Page.Total, nil
}

func (c *Client) CollectionVideos(ctx context.Context, mid int64, v UserCollection, page int) ([]VideoItem, bool, error) {
	q := url.Values{"mid": {num(mid)}}
	path := "/x/polymer/web-space/seasons_archives_list"
	if v.Series {
		path = "/x/series/archives"
		q.Set("series_id", num(v.ID))
		q.Set("pn", strconv.Itoa(page))
		q.Set("ps", "30")
		q.Set("sort", "asc")
	} else {
		q.Set("season_id", num(v.ID))
		q.Set("page_num", strconv.Itoa(page))
		q.Set("page_size", "30")
	}
	var d struct {
		Archives []archive
		Page     struct{ Total int }
		Meta     struct{ Total int }
	}
	if err := c.signed(ctx, path, q, &d); err != nil {
		return nil, false, err
	}
	return videos(d.Archives), page*30 < max(d.Page.Total, d.Meta.Total, v.Count), nil
}
