package bili

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
)

type Episode struct {
	ID, AID, CID              int64
	BVID, Title, Cover, Badge string
	LongTitle                 string `json:"long_title"`
	Duration                  int
}

func (e Episode) Name() string { return strings.TrimSpace(e.Title + " " + e.LongTitle) }
func (e Episode) Preview() bool {
	return strings.Contains(e.Badge, "预告") || strings.Contains(e.Title, "预告")
}

type EpisodeSection struct {
	Title    string
	Episodes []Episode
}
type SeasonBrief struct {
	ID                            int64   `json:"season_id"`
	IndexShow                     string  `json:"index_show"`
	Followers                     string  `json:"-"`
	Score                         float64 `json:"-"`
	Title, Cover, Badge, Progress string
	SeasonTitle                   string `json:"season_title"`
	NewEP                         struct {
		Desc      string
		IndexShow string `json:"index_show"`
	} `json:"new_ep"`
}
type SeasonStatus struct {
	Follow   int
	Progress struct {
		EpisodeID int64 `json:"last_ep_id"`
		Time      int   `json:"last_time"`
	}
}
type Season struct {
	ID                     int64 `json:"season_id"`
	Title, Cover, Evaluate string
	Type                   int
	Total                  int
	Rating                 struct{ Score float64 }
	NewEP                  struct{ Desc string } `json:"new_ep"`
	Publish                struct {
		Finished int `json:"is_finish"`
	}
	Episodes []Episode
	Sections []EpisodeSection `json:"section"`
	Seasons  []SeasonBrief
	Status   SeasonStatus `json:"user_status"`
}

func (s *Season) Episode(id int64) (Episode, bool) {
	for _, e := range s.Episodes {
		if e.ID == id {
			return e, true
		}
	}
	for _, sec := range s.Sections {
		for _, e := range sec.Episodes {
			if e.ID == id {
				return e, true
			}
		}
	}
	return Episode{}, false
}

type PlaybackRestriction string

func (e PlaybackRestriction) Error() string { return string(e) }
func pgcError(err error) error {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return err
	}
	switch {
	case strings.Contains(apiErr.Message, "地区"), strings.Contains(apiErr.Message, "区域"):
		return PlaybackRestriction("当前地区暂不支持观看此内容")
	case strings.Contains(apiErr.Message, "会员"), strings.Contains(apiErr.Message, "付费"):
		return PlaybackRestriction("该剧集需要大会员或购买后观看，请检查账号权益")
	case apiErr.Code == -10403 || apiErr.Code == -403 || apiErr.Code == 10015002:
		return PlaybackRestriction("暂无播放权限，请检查会员权益和地区限制")
	case apiErr.Code == -404:
		return PlaybackRestriction("剧集不存在或已下架")
	}
	return err
}
func (c *Client) FetchSeason(ctx context.Context, seasonID, epID int64) (Season, error) {
	var d Season
	q := url.Values{}
	switch {
	case epID > 0:
		q.Set("ep_id", num(epID))
	case seasonID > 0:
		q.Set("season_id", num(seasonID))
	default:
		return d, errors.New("missing season or episode ID")
	}
	if err := c.get(ctx, "/pgc/view/web/season", q, &d); err != nil {
		return d, pgcError(err)
	}
	if d.ID <= 0 || (seasonID > 0 && seasonID != d.ID) {
		return d, PlaybackRestriction("未找到对应剧集")
	}
	return d, nil
}
func (c *Client) FetchSeasonStatus(ctx context.Context, id int64) (SeasonStatus, error) {
	var d SeasonStatus
	err := c.get(ctx, "/pgc/view/web/season/user/status", url.Values{"season_id": {num(id)}}, &d)
	return d, err
}
func (c *Client) FollowSeason(ctx context.Context, id int64, on bool) error {
	action := "del"
	if on {
		action = "add"
	}
	return c.postInteraction(ctx, "/pgc/web/follow/"+action, url.Values{"season_id": {num(id)}}, nil)
}

// SeasonIndex lists whole seasons ordered by followers, not user uploads
// from the corresponding archive partition.
func (c *Client) SeasonIndex(ctx context.Context, kind, page int) ([]SeasonBrief, bool, error) {
	var d struct {
		List []struct {
			SeasonBrief
			Type  int `json:"season_type"`
			Order string
			Score string
		}
		HasNext int `json:"has_next"`
	}
	q := url.Values{"season_type": {strconv.Itoa(kind)}, "type": {"1"}, "order": {"3"}, "sort": {"0"}, "page": {strconv.Itoa(page)}, "pagesize": {"20"}}
	if err := c.get(ctx, "/pgc/season/index/result", q, &d); err != nil {
		return nil, false, err
	}
	rows := make([]SeasonBrief, 0, len(d.List))
	for _, row := range d.List {
		if row.Type != kind || row.ID <= 0 {
			continue
		}
		row.Cover = mediaURL(row.Cover)
		row.Followers = row.Order
		row.SeasonBrief.Score, _ = strconv.ParseFloat(row.Score, 64)
		rows = append(rows, row.SeasonBrief)
	}
	return rows, d.HasNext != 0, nil
}

func (c *Client) FollowedSeasons(ctx context.Context, mid int64, kind, page int) ([]SeasonBrief, bool, error) {
	const size = 15
	var d struct {
		List  []SeasonBrief
		Total int
	}
	q := url.Values{"vmid": {num(mid)}, "type": {strconv.Itoa(kind)}, "pn": {strconv.Itoa(page)}, "ps": {strconv.Itoa(size)}}
	err := c.get(ctx, "/x/space/bangumi/follow/list", q, &d)
	return d.List, len(d.List) > 0 && (page-1)*size+len(d.List) < d.Total, err
}

// Different player endpoints return the preview flag as a boolean or 0/1.
type previewFlag bool

func (f *previewFlag) UnmarshalJSON(data []byte) error {
	switch string(data) {
	case "1", "true", `"1"`:
		*f = true
	case "0", "false", "null", `"0"`:
		*f = false
	default:
		return errors.New("bili: invalid preview flag")
	}
	return nil
}

func (c *Client) FetchPGCStream(ctx context.Context, epID, cid int64, bvid string, qn int, codec string) (PlayStream, error) {
	requested := qn
	if requested <= 0 {
		requested = 127
	}
	q := url.Values{"ep_id": {num(epID)}, "cid": {num(cid)}, "bvid": {bvid}, "qn": {strconv.Itoa(requested)}, "fnval": {"4048"}, "fnver": {"0"}, "fourk": {"1"}, "from_client": {"BROWSER"}}
	var d struct {
		Video struct {
			playData
			Preview previewFlag `json:"is_preview"`
		} `json:"video_info"`
		Preview previewFlag `json:"is_preview"`
	}
	if err := c.get(ctx, "/pgc/player/web/v2/playurl", q, &d); err != nil {
		return PlayStream{}, pgcError(err)
	}
	s, err := d.Video.stream(qn, codec)
	if err != nil {
		return PlayStream{}, PlaybackRestriction("暂无可用播放地址，请检查会员权益或地区限制")
	}
	s.Preview = bool(d.Video.Preview || d.Preview)
	s.Headers = c.StreamHeaders()
	return s, nil
}

func (c *Client) ReportEpisodeHeartbeat(ctx context.Context, aid, cid, played, seasonID, episodeID int64, seasonType int) error {
	if c.Cookies().BiliJCT == "" {
		return nil
	}
	return c.postInteraction(ctx, "/x/click-interface/web/heartbeat", url.Values{
		"bvid": {BVIDForAID(aid)}, "cid": {num(cid)}, "played_time": {num(played)}, "epid": {num(episodeID)}, "sid": {num(seasonID)}, "type": {"4"}, "sub_type": {strconv.Itoa(seasonType)},
	}, nil)
}
