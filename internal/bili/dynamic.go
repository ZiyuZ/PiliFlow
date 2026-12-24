package bili

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
)

type dynamicRow struct {
	ID      string `json:"id_str"`
	Type    string
	Orig    *dynamicRow
	Modules struct {
		Author struct {
			owner
			Time      string `json:"pub_time"`
			Timestamp int64  `json:"pub_ts"`
		} `json:"module_author"`
		Stat    struct{ Forward, Comment, Like struct{ Count int64 } } `json:"module_stat"`
		Dynamic struct {
			Desc  struct{ Text string }
			Major struct {
				Archive struct {
					Aid                      json.Number
					Bvid, Title, Cover, Desc string
					Duration                 string `json:"duration_text"`
					Stat                     struct{ Play, Danmaku string }
				}
				Draw    struct{ Items []struct{ Src string } }
				Article struct {
					Title, Desc string
					Covers      []string
				}
				Opus struct {
					Title   string
					Summary struct{ Text string }
					Pics    []struct{ URL string }
				}
			}
		} `json:"module_dynamic"`
	}
}

func displayCount(s string) int64 {
	factor := 1.0
	if strings.HasSuffix(s, "万") {
		factor = 1e4
	} else if strings.HasSuffix(s, "亿") {
		factor = 1e8
	}
	n, _ := strconv.ParseFloat(strings.TrimRight(s, "万亿"), 64)
	return int64(n * factor)
}

func (r dynamicRow) post() DynamicPost {
	a, s, d := r.Modules.Author, r.Modules.Stat, r.Modules.Dynamic
	m := d.Major
	p := DynamicPost{
		ID:         r.ID,
		Type:       "text",
		Author:     a.Name,
		AuthorMID:  a.Mid,
		AuthorFace: mediaURL(a.Face),
		TimeLabel:  a.Time,
		Text:       first(d.Desc.Text, m.Opus.Summary.Text, m.Article.Desc),
		Shares:     s.Forward.Count,
		Comments:   s.Comment.Count,
		Likes:      s.Like.Count,
	}
	for _, v := range m.Draw.Items {
		p.Images = append(p.Images, mediaURL(v.Src))
	}
	for _, v := range m.Opus.Pics {
		p.Images = append(p.Images, mediaURL(v.URL))
	}
	switch {
	case r.Type == "DYNAMIC_TYPE_FORWARD" || r.Orig != nil:
		p.Type = "forward"
		if r.Orig != nil {
			orig := r.Orig.post()
			p.QuoteSource, p.QuoteText, p.QuoteTitle = orig.Author, orig.Text, orig.QuoteTitle
			p.Video, p.Images = orig.Video, orig.Images
			if orig.Video != nil {
				p.QuoteTitle = orig.Video.Title
			}
		}
	case m.Archive.Bvid != "":
		p.Type = "video"
		v := m.Archive
		aid, _ := v.Aid.Int64()
		p.Video = &VideoItem{
			BVID:        v.Bvid,
			AID:         aid,
			Title:       v.Title,
			Author:      a.Name,
			AuthorMID:   a.Mid,
			AuthorFace:  p.AuthorFace,
			CoverURL:    mediaURL(v.Cover),
			DurationSec: duration(v.Duration),
			Views:       displayCount(v.Stat.Play),
			Danmaku:     displayCount(v.Stat.Danmaku),
			PubDate:     a.Timestamp,
			Desc:        v.Desc,
		}
	case r.Type == "DYNAMIC_TYPE_ARTICLE" || m.Article.Title != "":
		p.Type = "article"
		p.QuoteTitle = first(m.Article.Title, m.Opus.Title)
		for _, v := range m.Article.Covers {
			p.Images = append(p.Images, mediaURL(v))
		}
	case len(p.Images) > 0 || r.Type == "DYNAMIC_TYPE_DRAW":
		p.Type = "draw"
	}
	return p
}

func (c *Client) DynamicFeed(ctx context.Context, offset string) ([]DynamicPost, string, bool, error) {
	var d struct {
		Items   []dynamicRow
		Offset  string
		HasMore bool `json:"has_more"`
	}
	q := url.Values{"offset": {offset}, "type": {"all"}, "timezone_offset": {"-480"}}
	if err := c.get(ctx, "/x/polymer/web-dynamic/v1/feed/all", q, &d); err != nil {
		return nil, "", false, err
	}
	posts := make([]DynamicPost, 0, len(d.Items))
	for _, r := range d.Items {
		posts = append(posts, r.post())
	}
	return posts, d.Offset, d.HasMore, nil
}
