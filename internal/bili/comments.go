package bili

import (
	"context"
	"encoding/json"
	"net/url"
)

type reply struct {
	Rpid, Ctime, Like int64
	Member            struct{ Uname, Avatar string }
	Content           struct{ Message string }
	Replies           []reply
}

func comments(rows []reply) []Comment {
	var result []Comment
	for _, r := range rows {
		result = append(result, Comment{
			RPID:       r.Rpid,
			TimeUnix:   r.Ctime,
			Likes:      r.Like,
			Author:     r.Member.Uname,
			AuthorFace: mediaURL(r.Member.Avatar),
			Content:    r.Content.Message,
			Replies:    comments(r.Replies),
		})
	}
	return result
}

// Keep the opaque pagination string alongside the numeric cursor exposed to callers.
type commentPage struct {
	aid  int64
	hot  bool
	next int64
}

func (c *Client) FetchComments(ctx context.Context, aid int64, sortByHot bool, nextCursor int64) ([]Comment, int, int64, error) {
	mode := "2"
	if sortByHot {
		mode = "3"
	}
	c.mu.RLock()
	offset := c.offsets[commentPage{aid, sortByHot, nextCursor}]
	c.mu.RUnlock()
	pagination, _ := json.Marshal(map[string]string{"offset": offset})
	q := url.Values{"oid": {num(aid)}, "type": {"1"}, "mode": {mode}, "next": {num(nextCursor)}, "plat": {"1"}, "seek_rpid": {"0"}, "web_location": {"1315875"}, "pagination_str": {string(pagination)}}
	var d struct {
		Replies []reply
		Cursor  struct {
			Next       int64
			Total      int  `json:"all_count"`
			End        bool `json:"is_end"`
			Pagination struct {
				Offset string `json:"next_offset"`
			} `json:"pagination_reply"`
		}
	}
	if err := c.signedGuest(ctx, "/x/v2/reply/wbi/main", q, &d); err != nil {
		return nil, 0, 0, err
	}
	next := d.Cursor.Next
	if d.Cursor.End {
		next = 0
	} else if token := d.Cursor.Pagination.Offset; token != "" {
		if token == offset {
			next = 0
		} else {
			if next == 0 || next == nextCursor {
				next = nextCursor + 1
			}
			c.mu.Lock()
			if c.offsets == nil || len(c.offsets) >= 256 {
				c.offsets = make(map[commentPage]string)
			}
			c.offsets[commentPage{aid, sortByHot, next}] = token
			c.mu.Unlock()
		}
	}
	return comments(d.Replies), d.Cursor.Total, next, nil
}
