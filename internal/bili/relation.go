package bili

import (
	"context"
	"net/url"
	"strconv"
	"strings"
)

type Following struct {
	MID        int64
	Name       string `json:"uname"`
	Face, Sign string
}
type FollowGroup struct {
	ID    int64 `json:"tagid"`
	Name  string
	Count int
}

func (c *Client) FollowGroups(ctx context.Context) ([]FollowGroup, error) {
	var groups []FollowGroup
	err := c.get(ctx, "/x/relation/tags", nil, &groups)
	return groups, err
}

const followingSize = 50

func (c *Client) Followings(ctx context.Context, uid int64, page int, search string) ([]Following, bool, error) {
	q := url.Values{"vmid": {num(uid)}, "pn": {strconv.Itoa(page)}, "ps": {"50"}, "order": {"desc"}, "order_type": {""}}
	var d struct {
		List  []Following
		Total int
	}
	var err error
	if name := strings.TrimSpace(search); name != "" {
		q.Set("name", name)
		q.Set("order_type", "attention")
		q.Set("gaia_source", "main_web")
		q.Set("web_location", "333.999")
		err = c.signed(ctx, "/x/relation/followings/search", q, &d)
	} else {
		err = c.get(ctx, "/x/relation/followings", q, &d)
	}
	return d.List, len(d.List) > 0 && (page*followingSize < d.Total || d.Total == 0 && len(d.List) >= followingSize), err
}
func (c *Client) GroupMembers(ctx context.Context, uid, tag int64, page int) ([]Following, bool, error) {
	q := url.Values{"mid": {num(uid)}, "tagid": {num(tag)}, "pn": {strconv.Itoa(page)}, "ps": {"50"}, "order_type": {""}}
	var rows []Following
	err := c.get(ctx, "/x/relation/tag", q, &rows)
	return rows, len(rows) >= followingSize, err
}
