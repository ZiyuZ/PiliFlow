package bili

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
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

// CopyFavVideos batches archives by destination and never changes the source.
func (c *Client) CopyFavVideos(ctx context.Context, uid string, source, target int64, aids []int64) error {
	for batch := range slices.Chunk(aids, 20) {
		resources := make([]string, len(batch))
		for i, id := range batch {
			resources[i] = num(id) + ":2"
		}
		if err := c.postInteraction(ctx, "/x/v3/fav/resource/copy", url.Values{
			"src_media_id": {num(source)}, "tar_media_id": {num(target)}, "mid": {uid},
			"resources": {strings.Join(resources, ",")}, "platform": {"web"},
		}, nil); err != nil {
			return err
		}
	}
	return nil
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
	return c.folderMedia(ctx, "/x/v3/fav/resource/list", q)
}

type Subscription struct {
	ID           int64
	Type         int
	Title, Cover string
	Count        int `json:"media_count"`
	Upper        struct{ Name string }
}

func (c *Client) Subscriptions(ctx context.Context, uid int64, page int) ([]Subscription, bool, error) {
	q := paging(page)
	q.Set("up_mid", num(uid))
	q.Set("platform", "web")
	var d struct {
		List    []Subscription
		HasMore *bool `json:"has_more"`
		Count   int
	}
	if err := c.get(ctx, "/x/v3/fav/folder/collected/list", q, &d); err != nil {
		return nil, false, err
	}
	more := page*20 < d.Count
	if d.HasMore != nil {
		more = *d.HasMore
	}
	return d.List, more, nil
}

func (c *Client) SubscriptionVideos(ctx context.Context, folder Subscription, page int) ([]VideoItem, bool, error) {
	if folder.Type == 11 {
		return c.FavVideosQuery(ctx, folder.ID, "mtime", "", page)
	}
	q := paging(page)
	q.Set("season_id", num(folder.ID))
	return c.folderMedia(ctx, "/x/space/fav/season/list", q)
}

func (c *Client) folderMedia(ctx context.Context, path string, q url.Values) ([]VideoItem, bool, error) {
	var d struct {
		Info struct {
			Count int `json:"media_count"`
			Upper owner
		}
		Medias []struct {
			ID, Pubtime               int64
			Bvid, Title, Cover, Intro string
			Duration                  int
			PlaybackPercent           float64 `json:"playback_position"`
			Upper                     owner
			Counts                    struct{ Play, Danmaku int64 } `json:"cnt_info"`
		}
		HasMore *bool `json:"has_more"`
	}
	if err := c.get(ctx, path, q, &d); err != nil {
		return nil, false, err
	}
	var items []VideoItem
	for _, v := range d.Medias {
		if v.Bvid == "" {
			continue
		}
		if v.Upper.Name == "" {
			v.Upper = d.Info.Upper
		}
		items = append(items, VideoItem{
			BVID:            v.Bvid,
			AID:             v.ID,
			Title:           v.Title,
			Author:          v.Upper.Name,
			AuthorMID:       v.Upper.Mid,
			AuthorFace:      mediaURL(v.Upper.Face),
			CoverURL:        mediaURL(v.Cover),
			DurationSec:     v.Duration,
			PlaybackPercent: v.PlaybackPercent,
			Views:           v.Counts.Play,
			Danmaku:         v.Counts.Danmaku,
			PubDate:         v.Pubtime,
			Desc:            v.Intro,
		})
	}
	if d.HasMore != nil {
		return items, *d.HasMore, nil
	}
	page, _ := strconv.Atoi(q.Get("pn"))
	return items, len(d.Medias) > 0 && (page*20 < d.Info.Count || d.Info.Count == 0 && len(d.Medias) == 20), nil
}
