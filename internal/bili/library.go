package bili

import (
	"context"
	"net/url"
	"strconv"
)

func (c *Client) RemoveWatchLater(ctx context.Context, aid int64) error {
	return c.postInteraction(ctx, "/x/v2/history/toview/del", url.Values{"aid": {num(aid)}}, nil)
}

func (c *Client) ClearWatchedWatchLater(ctx context.Context) error {
	return c.postInteraction(ctx, "/x/v2/history/toview/del", url.Values{"viewed": {"true"}}, nil)
}

func (c *Client) ClearAllWatchLater(ctx context.Context) error {
	return c.postInteraction(ctx, "/x/v2/history/toview/clear", nil, nil)
}

func (c *Client) DeleteHistoryItem(ctx context.Context, aid int64) error {
	return c.postInteraction(ctx, "/x/v2/history/delete", url.Values{"kid": {"archive_" + num(aid)}}, nil)
}

func (c *Client) ClearHistory(ctx context.Context) error {
	return c.postInteraction(ctx, "/x/v2/history/clear", nil, nil)
}

func (c *Client) FetchHistoryPaused(ctx context.Context) (bool, error) {
	var paused bool
	if err := c.get(ctx, "/x/v2/history/shadow", nil, &paused); err != nil {
		return false, err
	}
	return paused, nil
}

func (c *Client) SetHistoryPaused(ctx context.Context, paused bool) error {
	return c.postInteraction(ctx, "/x/v2/history/shadow/set", url.Values{"switch": {strconv.FormatBool(paused)}}, nil)
}

func favPrivacy(private bool) string {
	if private {
		return "1"
	}
	return "0"
}

func (c *Client) CreateFavFolder(ctx context.Context, title, intro string, private bool) (FavFolder, error) {
	var folder FavFolder
	err := c.postInteraction(ctx, "/x/v3/fav/folder/add", url.Values{
		"title": {title}, "intro": {intro}, "privacy": {favPrivacy(private)},
	}, &folder)
	if err != nil {
		return FavFolder{}, err
	}
	return folder, nil
}

func (c *Client) EditFavFolder(ctx context.Context, mediaID int64, title, intro string, private bool) error {
	return c.postInteraction(ctx, "/x/v3/fav/folder/edit", url.Values{
		"media_id": {num(mediaID)}, "title": {title}, "intro": {intro}, "privacy": {favPrivacy(private)},
	}, nil)
}

func (c *Client) DeleteFavFolder(ctx context.Context, mediaID int64) error {
	return c.postInteraction(ctx, "/x/v3/fav/folder/del", url.Values{"media_ids": {num(mediaID)}}, nil)
}

func (c *Client) CleanInvalidFavs(ctx context.Context, mediaID int64) error {
	return c.postInteraction(ctx, "/x/v3/fav/resource/clean", url.Values{
		"media_id": {num(mediaID)}, "platform": {"web"},
	}, nil)
}

func (c *Client) RemoveFavVideo(ctx context.Context, mediaID, aid int64) error {
	return c.EditFavorite(ctx, aid, nil, []int64{mediaID})
}

// FavVideosQuery lists a favorites folder with optional ordering and keyword filtering.
func (c *Client) FavVideosQuery(ctx context.Context, mediaID int64, order, keyword string, page int) ([]VideoItem, bool, error) {
	switch order {
	case "mtime", "view", "pubtime":
	default:
		order = "mtime"
	}
	q := url.Values{
		"media_id": {num(mediaID)},
		"order":    {order},
		"pn":       {strconv.Itoa(max(1, page))},
		"ps":       {"20"},
		"type":     {"0"},
	}
	if keyword != "" {
		q.Set("keyword", keyword)
	}
	var d struct {
		Medias []struct {
			ID, Pubtime               int64
			Bvid, Title, Cover, Intro string
			Duration                  int
			Upper                     owner
			Counts                    struct{ Play, Danmaku int64 } `json:"cnt_info"`
		}
		HasMore bool `json:"has_more"`
	}
	if err := c.get(ctx, "/x/v3/fav/resource/list", q, &d); err != nil {
		return nil, false, err
	}
	var items []VideoItem
	for _, v := range d.Medias {
		if v.Bvid == "" {
			continue
		}
		items = append(items, VideoItem{
			BVID:        v.Bvid,
			AID:         v.ID,
			Title:       v.Title,
			Author:      v.Upper.Name,
			AuthorMID:   v.Upper.Mid,
			AuthorFace:  mediaURL(v.Upper.Face),
			CoverURL:    mediaURL(v.Cover),
			DurationSec: v.Duration,
			Views:       v.Counts.Play,
			Danmaku:     v.Counts.Danmaku,
			PubDate:     v.Pubtime,
			Desc:        v.Intro,
		})
	}
	return items, d.HasMore, nil
}
