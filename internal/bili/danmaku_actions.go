package bili

import (
	"context"
	"errors"
	"net/url"
	"strconv"
)

func (c *Client) LikeDanmaku(ctx context.Context, cid, id int64, on bool) error {
	op := "2"
	if on {
		op = "1"
	}
	err := c.postInteraction(ctx, "/x/v2/dm/thumbup/add", url.Values{"oid": {num(cid)}, "dmid": {num(id)}, "op": {op}, "platform": {"web_player"}}, nil)
	var api *APIError
	if errors.As(err, &api) && (on && api.Code == 65006 || !on && api.Code == 65004) {
		return nil
	}
	return err
}

func (c *Client) ReportDanmaku(ctx context.Context, cid, id int64, reason int) error {
	return c.postInteraction(ctx, "/x/dm/report/add", url.Values{"cid": {num(cid)}, "dmid": {num(id)}, "reason": {strconv.Itoa(reason)}}, nil)
}
