package bili

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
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

func (c *Client) FetchUserVideos(ctx context.Context, mid int64, order string, page int) (UserVideosPage, error) {
	if order != "click" && order != "stow" {
		order = "pubdate"
	}
	page = max(1, page)
	q := url.Values{"mid": {num(mid)}, "order": {order}, "pn": {strconv.Itoa(page)}, "ps": {"30"}, "tid": {"0"}}
	var d struct {
		List struct {
			VList []struct {
				BVID, Title, Author, Pic, Length, Description string
				AID, MID, Created                             int64
				Play                                          playCount
				VideoReview                                   int64 `json:"video_review"`
			}
		}
		Page struct{ PN, PS, Count int }
	}
	d.Page.PN, d.Page.PS = page, 30
	if err := c.signed(ctx, "/x/space/wbi/arc/search", q, &d); err != nil {
		return UserVideosPage{}, err
	}
	result := UserVideosPage{Total: d.Page.Count, HasMore: d.Page.PN*d.Page.PS < d.Page.Count}
	for _, v := range d.List.VList {
		result.Items = append(result.Items, VideoItem{
			BVID: v.BVID, AID: v.AID, Title: v.Title, Author: v.Author, AuthorMID: v.MID, CoverURL: mediaURL(v.Pic),
			DurationSec: duration(v.Length), Views: int64(v.Play), Danmaku: v.VideoReview, PubDate: v.Created, Desc: v.Description,
		})
	}
	return result, nil
}
