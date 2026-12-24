package bili

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

func (c *Client) FetchVideoDetail(ctx context.Context, bvid string) (VideoDetail, error) {
	q := url.Values{"bvid": {bvid}}
	var d struct {
		archive
		Pages []VideoPage
	}
	if err := c.get(ctx, "/x/web-interface/view", q, &d); err != nil {
		return VideoDetail{}, err
	}
	v := VideoDetail{
		VideoItem: d.item(),
		Pages:     d.Pages,
		Likes:     d.Stat.Like,
		Coins:     d.Stat.Coin,
		Favorites: d.Stat.Favorite,
		Shares:    d.Stat.Share,
	}
	if v.CID == 0 && len(v.Pages) > 0 {
		v.CID = v.Pages[0].CID
	}
	var tags []struct {
		Name string `json:"tag_name"`
	}
	if c.get(ctx, "/x/tag/archive/tags", q, &tags) == nil {
		for _, t := range tags {
			if t.Name != "" {
				v.Tags = append(v.Tags, t.Name)
			}
		}
	}
	return v, nil
}

func (c *Client) RelatedVideos(ctx context.Context, bvid string) ([]VideoItem, error) {
	var d []archive
	if err := c.get(ctx, "/x/web-interface/archive/related", url.Values{"bvid": {bvid}}, &d); err != nil {
		return nil, err
	}
	return videos(d), nil
}

type dashTrack struct {
	ID, Bandwidth, Width, Height, Codecid int
	Codecs, BaseURL                       string
	Base                                  string   `json:"base_url"`
	Backup                                []string `json:"backup_url"`
}

func (t dashTrack) url() string { return mediaURL(first(t.BaseURL, t.Base, first(t.Backup...))) }

func (t dashTrack) codecRank(preferCodec string) int {
	switch {
	case t.Codecid == 7 || strings.HasPrefix(t.Codecs, "avc"):
		if preferCodec == "av1" {
			return 1
		}
		return 3
	case t.Codecid == 12 || strings.HasPrefix(t.Codecs, "hev") || strings.HasPrefix(t.Codecs, "hvc"):
		if preferCodec == "hevc" {
			return 4
		}
		return 2
	case t.Codecid == 13 || strings.HasPrefix(t.Codecs, "av01"):
		if preferCodec == "av1" {
			return 4
		}
		return 1
	}
	return 0
}

func (t dashTrack) betterThan(other dashTrack, qn int, codec string) bool {
	if t.ID != other.ID {
		if qn > 0 && (t.ID > qn || other.ID > qn) {
			return t.ID < other.ID
		}
		return t.ID > other.ID
	}
	if a, b := t.codecRank(codec), other.codecRank(codec); a != b {
		return a > b
	}
	return t.Bandwidth > other.Bandwidth
}

type playData struct {
	Quality int
	Accept  []int    `json:"accept_quality"`
	Labels  []string `json:"accept_description"`
	Formats []struct {
		Quality int
		New     string `json:"new_description"`
		Display string `json:"display_desc"`
	} `json:"support_formats"`
	Dash struct{ Video, Audio []dashTrack }
	Durl []struct{ URL string }
}

func (d playData) stream(qn int, preferCodec string) (PlayStream, error) {
	labels := map[int]string{}
	for i, id := range d.Accept {
		if i < len(d.Labels) {
			labels[id] = d.Labels[i]
		}
	}
	for _, f := range d.Formats {
		labels[f.Quality] = first(labels[f.Quality], f.New, f.Display)
	}
	label := func(id int) string { return first(labels[id], fmt.Sprintf("QN %d", id)) }
	var s PlayStream
	var video, audio dashTrack
	available := map[int]bool{}
	for _, v := range d.Dash.Video {
		if v.url() == "" {
			continue
		}
		available[v.ID] = true
		if video.url() == "" || v.betterThan(video, qn, preferCodec) {
			video = v
		}
	}
	if video.url() != "" {
		for _, a := range d.Dash.Audio {
			if a.url() != "" && (audio.url() == "" || a.Bandwidth > audio.Bandwidth) {
				audio = a
			}
		}
		s.VideoURL, s.AudioURL = video.url(), audio.url()
		s.Quality, s.Width, s.Height, s.VideoCodec = video.ID, video.Width, video.Height, video.Codecs
	} else if len(d.Durl) > 0 && d.Durl[0].URL != "" {
		s.VideoURL, s.Quality = mediaURL(d.Durl[0].URL), d.Quality
		for _, id := range d.Accept {
			available[id] = true
		}
	} else {
		return s, errors.New("bili: no playable stream")
	}
	available[s.Quality] = true
	s.QualityLabel = label(s.Quality)
	for id := range available {
		s.Qualities = append(s.Qualities, QualityOption{id, label(id)})
	}
	sort.Slice(s.Qualities, func(i, j int) bool { return s.Qualities[i].QN > s.Qualities[j].QN })
	return s, nil
}

func (c *Client) FetchPlayStream(ctx context.Context, bvid string, cid int64, preferQN int) (PlayStream, error) {
	return c.FetchPlayStreamWithPrefs(ctx, bvid, cid, preferQN, "auto")
}

func (c *Client) FetchPlayStreamWithPrefs(ctx context.Context, bvid string, cid int64, preferQN int, preferCodec string) (PlayStream, error) {
	requested := preferQN
	if requested <= 0 {
		requested = 127
	}
	q := url.Values{"bvid": {bvid}, "cid": {num(cid)}, "qn": {strconv.Itoa(requested)}, "fnval": {"4048"}, "fnver": {"0"}, "fourk": {"1"}}
	var d playData
	if err := c.signed(ctx, "/x/player/wbi/playurl", q, &d); err != nil {
		return PlayStream{}, err
	}
	s, err := d.stream(preferQN, preferCodec)
	if err != nil {
		return PlayStream{}, err
	}
	s.Headers = c.StreamHeaders()
	return s, nil
}
