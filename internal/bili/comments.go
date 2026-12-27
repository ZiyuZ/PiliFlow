package bili

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
)

type reply struct {
	Rpid, Parent, Ctime, Like int64
	Rcount                    int `json:"rcount"`
	Action                    int `json:"action"`
	UpAction                  struct {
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
		ParentID:    r.Parent,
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

// Both parts belong to one comment list, even when tabs share a video.
type CommentCursor struct {
	next   int64
	offset string
}

func (c CommentCursor) Empty() bool { return c == CommentCursor{} }

func normalizeCommentType(typ int) int {
	if typ <= 0 {
		return 1
	}
	return typ
}

func (c *Client) FetchCommentsByType(ctx context.Context, oid int64, commentType int, sortByHot bool, cursor CommentCursor, target int64) ([]Comment, int, CommentCursor, error) {
	commentType = normalizeCommentType(commentType)
	mode := "2"
	if sortByHot {
		mode = "3"
	}
	pagination, _ := json.Marshal(map[string]string{"offset": cursor.offset})
	q := url.Values{"oid": {num(oid)}, "type": {strconv.Itoa(commentType)}, "mode": {mode}, "next": {num(cursor.next)}, "plat": {"1"}, "seek_rpid": {num(target)}, "web_location": {"1315875"}, "pagination_str": {string(pagination)}}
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
		return nil, 0, CommentCursor{}, err
	}
	next := CommentCursor{next: d.Cursor.Next, offset: d.Cursor.Pagination.Offset}
	if d.Cursor.End || next == cursor || next.offset != "" && next.offset == cursor.offset {
		next = CommentCursor{}
	} else if next.offset != "" && (next.next == 0 || next.next == cursor.next) {
		next.next = cursor.next + 1
	}
	result := make([]Comment, 0, len(d.Replies)+len(d.TopReplies)+1)
	if cursor.Empty() {
		if d.Top.Upper != nil {
			result = append(result, commentFromReply(*d.Top.Upper, true))
		}
		for _, r := range d.TopReplies {
			result = append(result, commentFromReply(r, true))
		}
	}
	for _, r := range d.Replies {
		result = append(result, commentFromReply(r, false))
	}
	return result, d.Cursor.Total, next, nil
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

func (c *Client) LikeCommentByType(ctx context.Context, oid int64, commentType int, rpid int64, like bool) error {
	action := "0"
	if like {
		action = "1"
	}
	return c.postInteraction(ctx, "/x/v2/reply/action", url.Values{
		"type": {strconv.Itoa(normalizeCommentType(commentType))}, "oid": {num(oid)}, "rpid": {num(rpid)}, "action": {action},
	}, nil)
}

func (c *Client) DeleteCommentByType(ctx context.Context, oid int64, commentType int, rpid int64) error {
	return c.postInteraction(ctx, "/x/v2/reply/del", url.Values{
		"type": {strconv.Itoa(normalizeCommentType(commentType))}, "oid": {num(oid)}, "rpid": {num(rpid)},
	}, nil)
}
