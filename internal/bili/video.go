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

type rawSeason struct {
	ID                  int64
	Title, Intro, Cover string
	Sections            []struct {
		ID       int64
		Title    string
		Episodes []struct {
			ID, Aid, Cid       int64
			Bvid, Title, Cover string
			Arc                struct {
				Pic      string
				Duration int
			}
			Page struct {
				Cid      int64
				Duration int
			}
		}
	}
}

func (r *rawSeason) season() *UGCSeason {
	if r == nil || (r.ID == 0 && r.Title == "" && r.Intro == "" && r.Cover == "" && len(r.Sections) == 0) {
		return nil
	}
	s := &UGCSeason{ID: r.ID, Title: r.Title, Intro: r.Intro, Cover: mediaURL(r.Cover), Sections: make([]UGCSeasonSection, 0, len(r.Sections))}
	for _, sec := range r.Sections {
		out := UGCSeasonSection{ID: sec.ID, Title: sec.Title, Episodes: make([]UGCSeasonEpisode, 0, len(sec.Episodes))}
		for _, ep := range sec.Episodes {
			cid := ep.Cid
			if cid == 0 {
				cid = ep.Page.Cid
			}
			dur := ep.Arc.Duration
			if dur == 0 {
				dur = ep.Page.Duration
			}
			out.Episodes = append(out.Episodes, UGCSeasonEpisode{
				ID:          ep.ID,
				AID:         ep.Aid,
				CID:         cid,
				BVID:        ep.Bvid,
				Title:       ep.Title,
				CoverURL:    mediaURL(first(ep.Arc.Pic, ep.Cover)),
				DurationSec: dur,
			})
		}
		s.Sections = append(s.Sections, out)
	}
	return s
}

func (c *Client) FetchVideoDetail(ctx context.Context, bvid string) (VideoDetail, error) {
	q := url.Values{"bvid": {bvid}}
	var d struct {
		archive
		Pages  []VideoPage
		Season *rawSeason `json:"ugc_season"`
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
		Season:    d.Season.season(),
	}
	if v.CID == 0 && len(v.Pages) > 0 {
		v.CID = v.Pages[0].CID
	}
	return v, nil
}

func (c *Client) FetchVideoTags(ctx context.Context, bvid string) ([]string, error) {
	var tags []struct {
		Name string `json:"tag_name"`
	}
	if err := c.get(ctx, "/x/tag/archive/tags", url.Values{"bvid": {bvid}}, &tags); err != nil {
		return nil, err
	}
	var names []string
	for _, t := range tags {
		if t.Name != "" {
			names = append(names, t.Name)
		}
	}
	return names, nil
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
	BackupURL                             []string `json:"backupUrl"`
}

func dedupMediaURLs(values ...string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, raw := range values {
		u := mediaURL(strings.TrimSpace(raw))
		if u == "" {
			continue
		}
		if _, ok := seen[u]; ok {
			continue
		}
		seen[u] = struct{}{}
		out = append(out, u)
	}
	return out
}

func (t dashTrack) urls() []string {
	values := append([]string{t.BaseURL, t.Base}, t.Backup...)
	return dedupMediaURLs(append(values, t.BackupURL...)...)
}

func (t dashTrack) url() string { return first(t.urls()...) }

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
	Dash struct {
		Video, Audio []dashTrack
		Dolby        struct{ Audio []dashTrack }
		Flac         struct{ Audio *dashTrack }
	}
	Durl []struct {
		URL       string
		BackupURL []string `json:"backup_url"`
	}
}

// Prefer the highest bitrate within each format. Keep CDN mirrors separate
// from the format choice so retries never silently change the chosen track.
func (d playData) audioTracks() []AudioTrack {
	var tracks []AudioTrack
	add := func(kind, label string, candidates []dashTrack) {
		var best dashTrack
		for _, c := range candidates {
			if c.url() != "" && (best.url() == "" || c.Bandwidth > best.Bandwidth) {
				best = c
			}
		}
		if best.url() != "" {
			tracks = append(tracks, AudioTrack{kind, label, best.urls()})
		}
	}
	add("standard", "标准", d.Dash.Audio)
	add("dolby", "杜比", d.Dash.Dolby.Audio)
	if f := d.Dash.Flac.Audio; f != nil {
		add("flac", "Hi-Res 无损", []dashTrack{*f})
	}
	return tracks
}

func (s *PlayStream) SelectAudio(preference string) string {
	if len(s.AudioTracks) == 0 {
		return ""
	}
	selected := s.AudioTracks[0]
	for _, track := range s.AudioTracks {
		if track.Kind == preference {
			selected = track
			break
		}
	}
	s.AudioURLs = selected.URLs
	s.AudioURL = first(s.AudioURLs...)
	return selected.Kind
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
	var video dashTrack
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
		s.AudioTracks = d.audioTracks()
		s.SelectAudio("standard")
		s.VideoURLs = video.urls()
		s.VideoURL = first(s.VideoURLs...)
		s.Quality, s.Width, s.Height, s.VideoCodec = video.ID, video.Width, video.Height, video.Codecs
	} else if len(d.Durl) > 0 && d.Durl[0].URL != "" {
		s.VideoURLs = dedupMediaURLs(append([]string{d.Durl[0].URL}, d.Durl[0].BackupURL...)...)
		s.VideoURL, s.Quality = first(s.VideoURLs...), d.Quality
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
