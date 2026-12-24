package bili

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
)

type reply struct {
	Rpid, Ctime, Like int64
	Rcount            int `json:"rcount"`
	Action            int `json:"action"`
	UpAction          struct {
		Like bool `json:"like"`
	} `json:"up_action"`
	Member struct {
		Mid           flexInt64 `json:"mid"`
		Uname, Avatar string
		LevelInfo     struct {
			CurrentLevel int `json:"current_level"`
		} `json:"level_info"`
	}
	Content struct {
		Message  string
		Pictures []struct {
			ImgSrc string `json:"img_src"`
		} `json:"pictures"`
		Emote map[string]struct {
			URL string `json:"url"`
		} `json:"emote"`
	}
	Replies []reply
}

func commentFromReply(r reply, pinned bool) Comment {
	c := Comment{
		RPID:        r.Rpid,
		TimeUnix:    r.Ctime,
		Likes:       r.Like,
		Author:      r.Member.Uname,
		AuthorFace:  mediaURL(r.Member.Avatar),
		AuthorMID:   int64(r.Member.Mid),
		AuthorLevel: r.Member.LevelInfo.CurrentLevel,
		Content:     r.Content.Message,
		Liked:       r.Action == 1,
		UpLiked:     r.UpAction.Like,
		Pinned:      pinned,
		ReplyCount:  r.Rcount,
		Replies:     comments(r.Replies),
	}
	for _, p := range r.Content.Pictures {
		if u := mediaURL(p.ImgSrc); u != "" {
			c.Pictures = append(c.Pictures, u)
		}
	}
	if len(r.Content.Emote) > 0 {
		c.Emotes = make(map[string]string, len(r.Content.Emote))
		for k, e := range r.Content.Emote {
			if u := mediaURL(e.URL); u != "" {
				c.Emotes[k] = u
			}
		}
	}
	return c
}

func comments(rows []reply) []Comment {
	var result []Comment
	for _, r := range rows {
		result = append(result, commentFromReply(r, false))
	}
	return result
}

// Keep the opaque pagination string alongside the numeric cursor exposed to callers.
type commentPage struct {
	oid  int64
	typ  int
	hot  bool
	next int64
}

func normalizeCommentType(typ int) int {
	if typ <= 0 {
		return 1
	}
	return typ
}

func (c *Client) FetchComments(ctx context.Context, aid int64, sortByHot bool, nextCursor int64) ([]Comment, int, int64, error) {
	return c.FetchCommentsByType(ctx, aid, 1, sortByHot, nextCursor)
}

func (c *Client) FetchCommentsByType(ctx context.Context, oid int64, commentType int, sortByHot bool, nextCursor int64) ([]Comment, int, int64, error) {
	commentType = normalizeCommentType(commentType)
	mode := "2"
	if sortByHot {
		mode = "3"
	}
	c.mu.RLock()
	offset := c.offsets[commentPage{oid, commentType, sortByHot, nextCursor}]
	c.mu.RUnlock()
	pagination, _ := json.Marshal(map[string]string{"offset": offset})
	q := url.Values{"oid": {num(oid)}, "type": {strconv.Itoa(commentType)}, "mode": {mode}, "next": {num(nextCursor)}, "plat": {"1"}, "seek_rpid": {"0"}, "web_location": {"1315875"}, "pagination_str": {string(pagination)}}
	var d struct {
		Top struct {
			Upper *reply `json:"upper"`
		} `json:"top"`
		TopReplies []reply `json:"top_replies"`
		Replies    []reply
		Cursor     struct {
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
			c.offsets[commentPage{oid, commentType, sortByHot, next}] = token
			c.mu.Unlock()
		}
	}

	var pinned []reply
	if d.Top.Upper != nil {
		pinned = append(pinned, *d.Top.Upper)
	}
	pinned = append(pinned, d.TopReplies...)

	seen := map[int64]bool{}
	var result []Comment
	for _, r := range pinned {
		if r.Rpid != 0 && seen[r.Rpid] {
			continue
		}
		if r.Rpid != 0 {
			seen[r.Rpid] = true
		}
		result = append(result, commentFromReply(r, true))
	}
	for _, row := range comments(d.Replies) {
		if row.RPID != 0 && seen[row.RPID] {
			continue
		}
		if row.RPID != 0 {
			seen[row.RPID] = true
		}
		result = append(result, row)
	}
	return result, d.Cursor.Total, next, nil
}

func (c *Client) FetchCommentReplies(ctx context.Context, aid, rootRPID int64, page int) ([]Comment, int, bool, error) {
	return c.FetchCommentRepliesByType(ctx, aid, 1, rootRPID, page)
}

func (c *Client) FetchCommentRepliesByType(ctx context.Context, oid int64, commentType int, rootRPID int64, page int) ([]Comment, int, bool, error) {
	commentType = normalizeCommentType(commentType)
	q := url.Values{
		"type": {strconv.Itoa(commentType)},
		"oid":  {num(oid)},
		"root": {num(rootRPID)},
		"pn":   {strconv.Itoa(max(1, page))},
		"ps":   {"20"},
	}
	var d struct {
		Replies []reply
		Page    struct{ Num, Size, Count int }
	}
	var err error
	if c.IsLoggedIn() {
		err = c.get(ctx, "/x/v2/reply/reply", q, &d)
	} else {
		// Guest reply listings work better without browser identifier cookies.
		_, err = c.callWithOptions(ctx, api+"/x/v2/reply/reply", q, nil, &d, requestOptions{cookies: false})
	}
	if err != nil {
		return nil, 0, false, err
	}
	p := d.Page
	if p.Num <= 0 {
		p.Num = max(1, page)
	}
	if p.Size <= 0 {
		p.Size = 20
	}
	items := comments(d.Replies)
	return items, p.Count, p.Num*p.Size < p.Count, nil
}

func (c *Client) LikeComment(ctx context.Context, aid, rpid int64, like bool) error {
	return c.LikeCommentByType(ctx, aid, 1, rpid, like)
}

func (c *Client) LikeCommentByType(ctx context.Context, oid int64, commentType int, rpid int64, like bool) error {
	action := "0"
	if like {
		action = "1"
	}
	return c.postInteraction(ctx, "/x/v2/reply/action", url.Values{
		"type": {strconv.Itoa(normalizeCommentType(commentType))}, "oid": {num(oid)}, "rpid": {num(rpid)}, "action": {action},
	}, nil)
}

func (c *Client) DeleteComment(ctx context.Context, aid, rpid int64) error {
	return c.DeleteCommentByType(ctx, aid, 1, rpid)
}

func (c *Client) DeleteCommentByType(ctx context.Context, oid int64, commentType int, rpid int64) error {
	return c.postInteraction(ctx, "/x/v2/reply/del", url.Values{
		"type": {strconv.Itoa(normalizeCommentType(commentType))}, "oid": {num(oid)}, "rpid": {num(rpid)},
	}, nil)
}
