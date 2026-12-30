package bili

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var highlight = regexp.MustCompile(`(?i)</?em\b[^>]*>`)

var htmlTags = regexp.MustCompile(`(?s)<[^>]*>`)

func stripHTML(s string) string {
	return html.UnescapeString(htmlTags.ReplaceAllString(s, ""))
}

func searchText(s string) string {
	return html.UnescapeString(highlight.ReplaceAllString(s, ""))
}

type searchVideoResult struct {
	Bvid, Title, Author, Pic, Description, Duration string
	Aid, Mid, Pubdate                               int64
	Play                                            flexInt64
	VideoReview                                     int64   `json:"video_review"`
	PlaybackPercent                                 float64 `json:"playback_position"`
	Face                                            string  `json:"upic"`
}

func (v searchVideoResult) item() (VideoItem, bool) {
	if v.Bvid == "" {
		return VideoItem{}, false
	}
	return VideoItem{
		BVID:            v.Bvid,
		AID:             v.Aid,
		Title:           searchText(v.Title),
		Author:          v.Author,
		AuthorMID:       v.Mid,
		AuthorFace:      mediaURL(v.Face),
		CoverURL:        mediaURL(v.Pic),
		DurationSec:     duration(v.Duration),
		PlaybackPercent: v.PlaybackPercent,
		Views:           int64(v.Play),
		Danmaku:         v.VideoReview,
		PubDate:         v.Pubdate,
		Desc:            v.Description,
	}, true
}

func (c *Client) SearchVideosFiltered(ctx context.Context, opts SearchOptions) ([]VideoItem, bool, error) {
	page := max(1, opts.Page)
	q := url.Values{
		"search_type": {"video"},
		"keyword":     {opts.Keyword},
		"page":        {strconv.Itoa(page)},
	}
	if opts.Order != "" {
		q.Set("order", opts.Order)
	}
	if opts.Duration >= 1 && opts.Duration <= 4 {
		q.Set("duration", strconv.Itoa(opts.Duration))
	}
	if opts.TID > 0 {
		q.Set("tids", strconv.Itoa(opts.TID))
	}
	var d struct {
		Result   []searchVideoResult
		NumPages int `json:"num_pages"`
	}
	if err := c.signed(ctx, "/x/web-interface/wbi/search/type", q, &d); err != nil {
		return nil, false, err
	}
	var items []VideoItem
	for _, v := range d.Result {
		if item, ok := v.item(); ok {
			items = append(items, item)
		}
	}
	return items, page < d.NumPages, nil
}

func (c *Client) SearchUsers(ctx context.Context, keyword string, page int) ([]SearchUserItem, bool, error) {
	page = max(1, page)
	q := url.Values{
		"search_type": {"bili_user"},
		"keyword":     {keyword},
		"page":        {strconv.Itoa(page)},
	}
	var d struct {
		Result []struct {
			Mid    int64
			Uname  string
			Upic   string
			Usign  string
			Fans   int64
			Videos int64
		}
		NumPages int `json:"num_pages"`
	}
	if err := c.signed(ctx, "/x/web-interface/wbi/search/type", q, &d); err != nil {
		return nil, false, err
	}
	users := make([]SearchUserItem, 0, len(d.Result))
	for _, u := range d.Result {
		users = append(users, SearchUserItem{
			MID:    u.Mid,
			Name:   searchText(u.Uname),
			Face:   mediaURL(u.Upic),
			Sign:   searchText(u.Usign),
			Fans:   u.Fans,
			Videos: u.Videos,
		})
	}
	return users, page < d.NumPages, nil
}

func (c *Client) FetchSearchSuggest(ctx context.Context, term string) ([]string, error) {
	term = strings.TrimSpace(term)
	if term == "" {
		return nil, nil
	}
	q := url.Values{
		"term":         {term},
		"main_ver":     {"v1"},
		"func":         {"suggest"},
		"suggest_type": {"accurate"},
		"sub_type":     {"tag"},
		"tag_num":      {"10"},
	}
	endpoint := "https://s.search.bilibili.com/main/suggest?" + encodeQuery(q)
	b, _, err := c.doRequest(ctx, endpoint, nil, nil, requestOptions{cookies: true})
	if err != nil {
		return nil, err
	}
	var res struct {
		Code    *int
		Message string
		Result  struct {
			Tag []struct {
				Value string
				Name  string
			}
		}
	}
	if err := json.Unmarshal(b, &res); err != nil {
		return nil, err
	}
	if res.Code == nil {
		return nil, errors.New("bili: missing response code")
	}
	if *res.Code != 0 {
		return nil, &APIError{*res.Code, res.Message}
	}
	seen := make(map[string]bool, len(res.Result.Tag))
	items := make([]string, 0, min(10, len(res.Result.Tag)))
	for _, tag := range res.Result.Tag {
		value := strings.TrimSpace(stripHTML(first(tag.Value, tag.Name)))
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		items = append(items, value)
		if len(items) == 10 {
			break
		}
	}
	return items, nil
}

func (c *Client) FetchHotSearch(ctx context.Context) ([]HotSearchItem, error) {
	var d struct {
		Trending struct {
			List []struct {
				Keyword  string
				ShowName string `json:"show_name"`
				Icon     string
			}
		}
	}
	if err := c.signed(ctx, "/x/web-interface/wbi/search/square", url.Values{"limit": {"15"}}, &d); err != nil {
		return nil, err
	}
	items := make([]HotSearchItem, 0, len(d.Trending.List))
	for _, item := range d.Trending.List {
		items = append(items, HotSearchItem{
			Keyword:  item.Keyword,
			ShowName: item.ShowName,
			Icon:     item.Icon,
		})
	}
	return items, nil
}

// Topic searches share one endpoint but use different identifiers and artwork.
type ArticleHit struct {
	ID                   int64
	Title, Author, Cover string
}
type TopicResults struct {
	Seasons  []SeasonBrief
	Rooms    []LiveRoom
	Articles []ArticleHit
	More     bool
}

func (c *Client) SearchTopics(ctx context.Context, kind, keyword string, page int) (TopicResults, error) {
	var d struct {
		Pages  int `json:"num_pages"`
		Result []struct {
			ID, RoomID, UID, Online                               int64
			SeasonID                                              int64 `json:"season_id"`
			Title, Author, Uname, Cover, UserCover, Pic, AreaName string
			RoomCover                                             string                  `json:"user_cover"`
			Live                                                  int                     `json:"live_status"`
			IndexShow                                             string                  `json:"index_show"`
			Images                                                []string                `json:"image_urls"`
			MediaScore                                            struct{ Score float64 } `json:"media_score"`
		}
	}
	q := url.Values{"search_type": {kind}, "keyword": {keyword}, "page": {strconv.Itoa(page)}}
	var out TopicResults
	if err := c.signed(ctx, "/x/web-interface/wbi/search/type", q, &d); err != nil {
		return out, err
	}
	out.More = page < d.Pages
	for _, v := range d.Result {
		title := searchText(v.Title)
		switch kind {
		case "media_bangumi", "media_ft":
			out.Seasons = append(out.Seasons, SeasonBrief{ID: v.SeasonID, Title: title, Cover: mediaURL(v.Cover), IndexShow: v.IndexShow, Score: v.MediaScore.Score})
		case "live_room":
			cover := first(v.UserCover, v.RoomCover, v.Cover, v.Pic)
			out.Rooms = append(out.Rooms, LiveRoom{RoomID: v.RoomID, UID: v.UID, Uname: searchText(v.Uname), Title: title, Cover: mediaURL(cover), AreaName: v.AreaName, Online: v.Online, LiveStatus: v.Live})
		case "article":
			cover := v.Pic
			if len(v.Images) > 0 {
				cover = v.Images[0]
			}
			out.Articles = append(out.Articles, ArticleHit{ID: v.ID, Title: title, Author: searchText(v.Author), Cover: mediaURL(cover)})
		}
	}
	return out, nil
}
