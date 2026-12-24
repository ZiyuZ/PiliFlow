package bili

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

func (c *Client) FetchPlayerInfo(ctx context.Context, bvid string, cid int64) (PlayerInfo, error) {
	var d struct {
		LastPlayTime int64 `json:"last_play_time"`
		LastPlayCID  int64 `json:"last_play_cid"`
		Subtitle     struct {
			Subtitles []struct {
				ID       int64
				Lan      string
				LanDoc   string `json:"lan_doc"`
				URL      string `json:"subtitle_url"`
				AIType   int    `json:"ai_type"`
				AIStatus int    `json:"ai_status"`
			}
		}
		ViewPoints []struct {
			Type    int     `json:"type"`
			From    float64 `json:"from"`
			To      float64 `json:"to"`
			Content string  `json:"content"`
			ImgURL  string  `json:"imgUrl"`
		} `json:"view_points"`
	}
	if err := c.signed(ctx, "/x/player/wbi/v2", url.Values{"bvid": {bvid}, "cid": {num(cid)}}, &d); err != nil {
		return PlayerInfo{}, err
	}
	info := PlayerInfo{LastPlayTimeMS: d.LastPlayTime, LastPlayCID: d.LastPlayCID}
	for _, s := range d.Subtitle.Subtitles {
		if strings.TrimSpace(s.URL) == "" {
			continue
		}
		info.Subtitles = append(info.Subtitles, SubtitleTrack{
			ID: s.ID, Lan: s.Lan, LanDoc: s.LanDoc, URL: mediaURL(s.URL), IsAI: s.AIType != 0 || strings.HasPrefix(s.Lan, "ai-"),
		})
	}
	for _, p := range d.ViewPoints {
		if strings.TrimSpace(p.Content) == "" || p.To < p.From {
			continue
		}
		info.Chapters = append(info.Chapters, VideoChapter{
			From: p.From, To: p.To, Content: p.Content, ImageURL: mediaURL(p.ImgURL),
		})
	}
	sort.SliceStable(info.Chapters, func(i, j int) bool { return info.Chapters[i].From < info.Chapters[j].From })
	return info, nil
}

func (c *Client) FetchSubtitleCues(ctx context.Context, subtitleURL string) ([]SubtitleCue, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, mediaURL(subtitleURL), nil)
	if err != nil {
		return nil, err
	}
	for k, v := range c.StreamHeaders() {
		req.Header.Set(k, v)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("bili: subtitles HTTP %d", res.StatusCode)
	}
	var d struct{ Body []SubtitleCue }
	if err := json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(&d); err != nil {
		return nil, err
	}
	cues := d.Body[:0]
	for _, cue := range d.Body {
		if strings.TrimSpace(cue.Content) != "" {
			cues = append(cues, cue)
		}
	}
	sort.SliceStable(cues, func(i, j int) bool { return cues[i].From < cues[j].From })
	return cues, nil
}
