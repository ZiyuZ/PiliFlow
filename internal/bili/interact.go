package bili

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

func (c *Client) requireCSRF() (string, error) {
	token := c.Cookies().BiliJCT
	if token == "" {
		return "", errors.New("bili: missing CSRF cookie")
	}
	return token, nil
}

func (c *Client) postInteraction(ctx context.Context, path string, form url.Values, out any) error {
	token, err := c.requireCSRF()
	if err != nil {
		return err
	}
	if form == nil {
		form = url.Values{}
	}
	form.Set("csrf", token)
	_, err = c.call(ctx, api+path, nil, form, out)
	return err
}

func (c *Client) FetchVideoRelation(ctx context.Context, bvid string, aid int64) (VideoRelation, error) {
	if !c.IsLoggedIn() {
		return VideoRelation{}, nil
	}
	q := url.Values{"bvid": {bvid}}
	var liked int
	var coins struct{ Multiply int }
	var fav struct{ Favoured bool }
	if err := c.get(ctx, "/x/web-interface/archive/has/like", q, &liked); err != nil {
		return VideoRelation{}, err
	}
	if err := c.get(ctx, "/x/web-interface/archive/coins", q, &coins); err != nil {
		return VideoRelation{}, err
	}
	if err := c.get(ctx, "/x/v2/fav/video/favoured", url.Values{"aid": {num(aid)}}, &fav); err != nil {
		return VideoRelation{}, err
	}
	return VideoRelation{Liked: liked == 1, Coins: coins.Multiply, Favorited: fav.Favoured}, nil
}

func toggleAction(enable bool) string {
	if enable {
		return "1"
	}
	return "2"
}

func (c *Client) LikeVideo(ctx context.Context, bvid string, like bool) error {
	return c.postInteraction(ctx, "/x/web-interface/archive/like", url.Values{"bvid": {bvid}, "like": {toggleAction(like)}}, nil)
}

func (c *Client) CoinVideo(ctx context.Context, bvid string, multiply int, selectLike bool) error {
	like := "0"
	if selectLike {
		like = "1"
	}
	return c.postInteraction(ctx, "/x/web-interface/coin/add", url.Values{
		"bvid": {bvid}, "multiply": {strconv.Itoa(min(2, max(1, multiply)))}, "select_like": {like},
	}, nil)
}

func (c *Client) TripleVideo(ctx context.Context, bvid string) (VideoRelation, error) {
	var d struct {
		Like, Coin, Fav bool
		Multiply        int
	}
	if err := c.postInteraction(ctx, "/x/web-interface/archive/like/triple", url.Values{"bvid": {bvid}}, &d); err != nil {
		return VideoRelation{}, err
	}
	if d.Coin && d.Multiply == 0 {
		d.Multiply = 1
	}
	return VideoRelation{Liked: d.Like, Coins: d.Multiply, Favorited: d.Fav}, nil
}

func (c *Client) FavFoldersForVideo(ctx context.Context, mid, aid int64) ([]FavFolderWithState, error) {
	var d struct {
		List []struct {
			FavFolder
			FavState int `json:"fav_state"`
		}
	}
	q := url.Values{"up_mid": {num(mid)}, "rid": {num(aid)}, "type": {"2"}}
	if err := c.get(ctx, "/x/v3/fav/folder/created/list-all", q, &d); err != nil {
		return nil, err
	}
	folders := make([]FavFolderWithState, 0, len(d.List))
	for _, f := range d.List {
		folders = append(folders, FavFolderWithState{ID: f.ID, Title: f.Title, MediaCount: f.MediaCount, Favored: f.FavState == 1})
	}
	return folders, nil
}

func mediaIDs(ids []int64) string {
	values := make([]string, len(ids))
	for i, id := range ids {
		values[i] = num(id)
	}
	return strings.Join(values, ",")
}

func (c *Client) EditFavorite(ctx context.Context, aid int64, addMediaIDs, delMediaIDs []int64) error {
	return c.postInteraction(ctx, "/x/v3/fav/resource/deal", url.Values{
		"rid": {num(aid)}, "type": {"2"}, "add_media_ids": {mediaIDs(addMediaIDs)}, "del_media_ids": {mediaIDs(delMediaIDs)},
	}, nil)
}

func (c *Client) FetchFollowState(ctx context.Context, mid int64) (bool, error) {
	var d struct{ Attribute int }
	if err := c.get(ctx, "/x/relation", url.Values{"fid": {num(mid)}}, &d); err != nil {
		return false, err
	}
	return d.Attribute == 2 || d.Attribute == 6, nil
}

func (c *Client) SetFollow(ctx context.Context, mid int64, follow bool) error {
	return c.postInteraction(ctx, "/x/relation/modify", url.Values{"fid": {num(mid)}, "act": {toggleAction(follow)}, "re_src": {"11"}}, nil)
}

// BlockUser blocks (act=5) or unblocks (act=6) a user by mid.
func (c *Client) BlockUser(ctx context.Context, mid int64, block bool) error {
	act := "6"
	if block {
		act = "5"
	}
	return c.postInteraction(ctx, "/x/relation/modify", url.Values{"fid": {num(mid)}, "act": {act}, "re_src": {"11"}}, nil)
}

func (c *Client) PostComment(ctx context.Context, aid int64, message string, root, parent int64) (Comment, error) {
	return c.PostCommentByType(ctx, aid, 1, message, root, parent)
}

func (c *Client) PostCommentByType(ctx context.Context, oid int64, commentType int, message string, root, parent int64) (Comment, error) {
	form := url.Values{"type": {strconv.Itoa(normalizeCommentType(commentType))}, "oid": {num(oid)}, "message": {message}, "plat": {"1"}}
	if root > 0 {
		form.Set("root", num(root))
	}
	if parent > 0 {
		form.Set("parent", num(parent))
	}
	var d struct{ Reply *reply }
	if err := c.postInteraction(ctx, "/x/v2/reply/add", form, &d); err != nil {
		return Comment{}, err
	}
	if d.Reply == nil {
		return Comment{}, errors.New("bili: missing reply")
	}
	return comments([]reply{*d.Reply})[0], nil
}

func (c *Client) PostDanmaku(ctx context.Context, aid, cid, progressMS int64, msg string, mode, fontSize int, color uint32) error {
	if strings.TrimSpace(msg) == "" {
		return errors.New("bili: empty danmaku")
	}
	if utf8.RuneCountInString(msg) > 100 {
		return errors.New("bili: danmaku too long (max 100 characters)")
	}
	if mode <= 0 {
		mode = 1
	}
	if fontSize <= 0 {
		fontSize = 25
	}
	if color == 0 {
		color = 0xffffff
	}
	return c.postInteraction(ctx, "/x/v2/dm/post", url.Values{
		"type": {"1"}, "oid": {num(cid)}, "msg": {msg}, "aid": {num(aid)}, "progress": {num(progressMS)},
		"color": {num(int64(color))}, "fontsize": {strconv.Itoa(fontSize)}, "pool": {"0"}, "mode": {strconv.Itoa(mode)}, "rnd": {num(time.Now().UnixMicro())},
	}, nil)
}

func (c *Client) ReportHeartbeat(ctx context.Context, aid, cid, playedTimeSec int64) error {
	if c.Cookies().BiliJCT == "" {
		return nil
	}
	return c.postInteraction(ctx, "/x/click-interface/web/heartbeat", url.Values{
		"aid": {num(aid)}, "cid": {num(cid)}, "played_time": {num(playedTimeSec)}, "realtime": {num(playedTimeSec)},
		"start_ts": {num(time.Now().Unix())}, "type": {"3"}, "dt": {"2"}, "play_type": {"0"},
	}, nil)
}

func (c *Client) LikeDynamic(ctx context.Context, id string, like bool) error {
	csrf, err := c.requireCSRF()
	if err != nil {
		return err
	}
	up := 2
	if like {
		up = 1
	}
	body, err := json.Marshal(map[string]any{"dyn_id_str": id, "up": up, "spmid": "333.1365.0.0"})
	if err != nil {
		return err
	}
	_, err = c.callWithOptions(ctx, api+"/x/dynamic/feed/dyn/thumb", url.Values{"csrf": {csrf}}, nil, nil, requestOptions{cookies: true, jsonBody: body, headers: map[string]string{"Referer": "https://t.bilibili.com/"}})
	return err
}
