package bili

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
)

type flexInt64 int64

func (f *flexInt64) UnmarshalJSON(b []byte) error {
	raw := strings.TrimSpace(string(b))
	if raw == "" || raw == "null" || raw == `""` {
		*f = 0
		return nil
	}
	if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		s, err := strconv.Unquote(raw)
		if err != nil {
			return err
		}
		s = strings.TrimSpace(s)
		if s == "" || s == "--" {
			*f = 0
			return nil
		}
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			// Fall back to float/display format gracefully if Bilibili sends non-integer strings.
			if fv, ferr := strconv.ParseFloat(s, 64); ferr == nil {
				*f = flexInt64(fv)
				return nil
			}
			*f = flexInt64(displayCount(s))
			return nil
		}
		*f = flexInt64(v)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	if v, err := n.Int64(); err == nil {
		*f = flexInt64(v)
		return nil
	}
	if fv, err := n.Float64(); err == nil {
		*f = flexInt64(fv)
		return nil
	}
	*f = 0
	return nil
}

type richTextBlock struct {
	Text          string `json:"text"`
	RichTextNodes []struct {
		Text     string `json:"text"`
		OrigText string `json:"orig_text"`
	} `json:"rich_text_nodes"`
}

func (b richTextBlock) plainText() string {
	if s := strings.TrimSpace(b.Text); s != "" {
		return b.Text
	}
	var out strings.Builder
	for _, n := range b.RichTextNodes {
		if n.OrigText != "" {
			out.WriteString(n.OrigText)
		} else {
			out.WriteString(n.Text)
		}
	}
	return out.String()
}

type dynamicVideoLink struct {
	PlaybackPercent              float64   `json:"playback_position"`
	ID                           flexInt64 `json:"id_str"`
	BVID, Title, Cover, Duration string
	JumpURL                      string `json:"jump_url"`
}

func (link dynamicVideoLink) video() *VideoItem {
	bvid, aid := link.BVID, int64(link.ID)
	if u, err := url.Parse(link.JumpURL); err == nil && bvid == "" {
		id := strings.TrimPrefix(strings.Trim(u.Path, "/"), "video/")
		bv, av, _ := parseID(id)
		bvid = bv
		if aid == 0 {
			aid = av
		}
	}
	if bvid == "" {
		bvid = BVIDForAID(aid)
	}
	if bvid == "" {
		return nil
	}
	return &VideoItem{
		BVID: bvid, AID: aid, Title: link.Title, CoverURL: mediaURL(link.Cover),
		DurationSec: duration(link.Duration), PlaybackPercent: link.PlaybackPercent,
	}
}

type dynamicRow struct {
	ID    string `json:"id_str"`
	Type  string
	Basic struct {
		CommentIDStr flexInt64 `json:"comment_id_str"`
		CommentType  int       `json:"comment_type"`
	} `json:"basic"`
	Orig    *dynamicRow
	Modules struct {
		Author struct {
			Mid       flexInt64 `json:"mid"`
			Name      string    `json:"name"`
			Face      string    `json:"face"`
			Time      string    `json:"pub_time"`
			Timestamp flexInt64 `json:"pub_ts"`
		} `json:"module_author"`
		Stat struct {
			Forward, Comment, Like struct {
				Count  flexInt64
				Status bool
			}
		} `json:"module_stat"`
		Dynamic struct {
			Desc       richTextBlock `json:"desc"`
			Additional struct {
				UGC *dynamicVideoLink
			}
			Major struct {
				Archive struct {
					PlaybackPercent          float64 `json:"playback_position"`
					Aid                      json.Number
					Bvid, Title, Cover, Desc string
					Duration                 string `json:"duration_text"`
					Stat                     struct{ Play, Danmaku string }
				}
				Draw    struct{ Items []struct{ Src string } }
				Article struct {
					ID          flexInt64
					JumpURL     string `json:"jump_url"`
					Title, Desc string
					Covers      []string
				}
				Opus struct {
					JumpURL string        `json:"jump_url"`
					Title   string        `json:"title"`
					Summary richTextBlock `json:"summary"`
					Pics    []struct{ URL string }
				}
				Common struct {
					Title, Desc, Cover string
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

func readingLink(raw string) LinkTarget {
	if strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") {
		raw = site + raw
	}
	if dest, ok := ParseLink(raw); ok && dest.ReadingURL() != "" {
		return dest
	}
	return LinkTarget{}
}

func (r dynamicRow) post() DynamicPost {
	a, s, d := r.Modules.Author, r.Modules.Stat, r.Modules.Dynamic
	m := d.Major
	descText := d.Desc.plainText()
	opusText := m.Opus.Summary.plainText()
	bodyText := first(descText, opusText, m.Article.Desc, m.Common.Desc)
	isArticle := r.Type == "DYNAMIC_TYPE_ARTICLE" || m.Article.Title != ""
	if !isArticle && descText == "" && strings.TrimSpace(m.Opus.Title) != "" {
		if strings.TrimSpace(opusText) != "" {
			bodyText = strings.TrimSpace(m.Opus.Title) + "\n" + opusText
		} else {
			bodyText = strings.TrimSpace(m.Opus.Title)
		}
	}
	p := DynamicPost{
		ID:         r.ID,
		Type:       "text",
		Author:     a.Name,
		AuthorMID:  int64(a.Mid),
		AuthorFace: mediaURL(a.Face),
		TimeLabel:  a.Time,
		Text:       bodyText,
		Shares:     int64(s.Forward.Count),
		Comments:   int64(s.Comment.Count),
		Likes:      int64(s.Like.Count), Liked: s.Like.Status,
		CommentOID:  int64(r.Basic.CommentIDStr),
		CommentType: r.Basic.CommentType,
	}
	for _, v := range m.Draw.Items {
		p.Images = append(p.Images, mediaURL(v.Src))
	}
	for _, v := range m.Opus.Pics {
		p.Images = append(p.Images, mediaURL(v.URL))
	}
	if len(p.Images) == 0 && m.Common.Cover != "" {
		p.Images = append(p.Images, mediaURL(m.Common.Cover))
	}
	if p.Text == "" && m.Common.Title != "" {
		p.Text = m.Common.Title
	}
	switch {
	case r.Type == "DYNAMIC_TYPE_FORWARD" || r.Orig != nil:
		p.Type = "forward"
		if r.Orig != nil {
			orig := r.Orig.post()
			p.QuoteSource, p.QuoteText, p.QuoteTitle = orig.Author, orig.Text, orig.QuoteTitle
			p.Video, p.Images, p.Reading = orig.Video, orig.Images, orig.Reading
			if orig.Video != nil {
				p.QuoteTitle = orig.Video.Title
			}
		}
	case m.Archive.Bvid != "":
		p.Type = "video"
		v := m.Archive
		aid, _ := v.Aid.Int64()
		p.Video = &VideoItem{
			BVID:            v.Bvid,
			AID:             aid,
			Title:           v.Title,
			Author:          a.Name,
			AuthorMID:       int64(a.Mid),
			AuthorFace:      p.AuthorFace,
			CoverURL:        mediaURL(v.Cover),
			DurationSec:     duration(v.Duration),
			PlaybackPercent: v.PlaybackPercent,
			Views:           displayCount(v.Stat.Play),
			Danmaku:         displayCount(v.Stat.Danmaku),
			PubDate:         int64(a.Timestamp),
			Desc:            v.Desc,
		}
		if r.Type == "DYNAMIC_TYPE_WORD" || r.Type == "DYNAMIC_TYPE_DRAW" {
			p.Type = "text"
			if len(p.Images) > 0 {
				p.Type = "draw"
			}
			// The publisher of a link is not necessarily the uploader.
			p.Video.Author, p.Video.AuthorMID, p.Video.AuthorFace, p.Video.PubDate = "", 0, "", 0
		}
	case isArticle:
		p.Type = "article"
		p.Reading = readingLink(m.Article.JumpURL)
		if p.Reading == (LinkTarget{}) {
			p.Reading = readingLink(m.Opus.JumpURL)
		}
		if p.Reading == (LinkTarget{}) {
			if m.Article.ID > 0 {
				p.Reading.ArticleID = int64(m.Article.ID)
			} else if r.Basic.CommentType == 12 && r.Basic.CommentIDStr > 0 {
				p.Reading.ArticleID = int64(r.Basic.CommentIDStr)
			} else if id, err := strconv.ParseInt(r.ID, 10, 64); err == nil && id > 0 {
				p.Reading.OpusID = id
			}
		}
		p.QuoteTitle = first(m.Article.Title, m.Opus.Title)
		for _, v := range m.Article.Covers {
			p.Images = append(p.Images, mediaURL(v))
		}
	case len(p.Images) > 0 || r.Type == "DYNAMIC_TYPE_DRAW":
		p.Type = "draw"
	}
	// Some long-form Opus posts arrive as ordinary image or text dynamics.
	if (p.Type == "draw" || p.Type == "text") && m.Opus.Title != "" && m.Opus.JumpURL != "" {
		p.Reading = readingLink(m.Opus.JumpURL)
		if p.Reading != (LinkTarget{}) {
			p.QuoteTitle = strings.TrimSpace(m.Opus.Title)
			p.Text = first(descText, opusText)
		}
	}
	if link := d.Additional.UGC; link != nil && p.Video == nil {
		p.Video = link.video()
	}
	if p.CommentOID == 0 {
		if p.Type == "video" && p.Video != nil && p.Video.AID > 0 {
			p.CommentOID = p.Video.AID
			if p.CommentType == 0 {
				p.CommentType = 1
			}
		} else if id, err := strconv.ParseInt(p.ID, 10, 64); err == nil && id > 0 {
			p.CommentOID = id
			if p.CommentType == 0 {
				p.CommentType = 17
			}
		}
	}
	return p
}

type DynamicFeedPage struct {
	Posts          []DynamicPost
	Offset         string
	UpdateBaseline string
	HasMore        bool
}

// Request Opus payloads so modern graphic-text dynamics include summary text
// instead of returning desc: null with only legacy draw image entries.
const dynamicFeedFeatures = "itemOpusStyle,listOnlyfans,opusBigCover,onlyfansVote,decorationCard,onlyfansAssetsV2,forwardListHidden,ugcDelete"

func (c *Client) DynamicFeedPage(ctx context.Context, offset string) (DynamicFeedPage, error) {
	return c.DynamicFeedByHost(ctx, offset, 0)
}
func (c *Client) DynamicFeedByHost(ctx context.Context, offset string, mid int64) (DynamicFeedPage, error) {
	var d struct {
		Items          []dynamicRow
		Offset         string
		UpdateBaseline string `json:"update_baseline"`
		HasMore        bool   `json:"has_more"`
	}
	q := url.Values{
		"offset":          {offset},
		"type":            {"all"},
		"timezone_offset": {"-480"},
		"features":        {dynamicFeedFeatures},
	}
	if mid > 0 {
		q.Del("type")
		q.Set("host_mid", num(mid))
	}
	if err := c.get(ctx, "/x/polymer/web-dynamic/v1/feed/all", q, &d); err != nil {
		return DynamicFeedPage{}, err
	}
	posts := make([]DynamicPost, 0, len(d.Items))
	for _, r := range d.Items {
		posts = append(posts, r.post())
	}
	return DynamicFeedPage{
		Posts:          posts,
		Offset:         d.Offset,
		UpdateBaseline: d.UpdateBaseline,
		HasMore:        d.HasMore,
	}, nil
}

func (c *Client) DynamicFeed(ctx context.Context, offset string) ([]DynamicPost, string, bool, error) {
	page, err := c.DynamicFeedPage(ctx, offset)
	if err != nil {
		return nil, "", false, err
	}
	return page.Posts, page.Offset, page.HasMore, nil
}

// DynamicUpdateCount queries how many new dynamic items arrived since baseline.
func (c *Client) DynamicUpdateCount(ctx context.Context, baseline string) (int, error) {
	if strings.TrimSpace(baseline) == "" {
		return 0, nil
	}
	var d struct {
		UpdateNum int `json:"update_num"`
	}
	q := url.Values{"type": {"all"}, "update_baseline": {baseline}}
	if err := c.get(ctx, "/x/polymer/web-dynamic/v1/feed/all/update", q, &d); err != nil {
		return 0, err
	}
	return max(0, d.UpdateNum), nil
}
