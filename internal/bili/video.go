package bili

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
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
				Pic, Title string
				Pubdate    int64
				Duration   int
			}
			Page struct {
				Cid      int64
				Part     string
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
			// The collection can clip both titles before the UI sees them.
			// Keep custom episode names unless a longer title extends them.
			title := first(ep.Title, ep.Arc.Title, ep.Page.Part)
			for _, full := range []string{ep.Arc.Title, ep.Page.Part} {
				if len(full) > len(title) && strings.HasPrefix(full, title) {
					title = full
				}
			}
			out.Episodes = append(out.Episodes, UGCSeasonEpisode{
				ID:          ep.ID,
				AID:         ep.Aid,
				CID:         cid,
				BVID:        ep.Bvid,
				Title:       title,
				PubDate:     ep.Arc.Pubdate,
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
		UpowerPlay    *bool `json:"is_upower_play"`
		UpowerPreview *bool `json:"is_upower_preview"`
		Pages         []VideoPage
		Season        *rawSeason `json:"ugc_season"`
	}
	if err := c.get(ctx, "/x/web-interface/view", q, &d); err != nil {
		return VideoDetail{}, err
	}
	v := VideoDetail{
		VideoItem: d.item(),
		Pages:     d.Pages,
		Coins:     d.Stat.Coin,
		Favorites: d.Stat.Favorite,
		Shares:    d.Stat.Share,
		Season:    d.Season.season(),
	}
	// A missing entitlement field is not a denial.
	v.RequiresCharge = v.ChargingExclusive && d.UpowerPlay != nil && !*d.UpowerPlay
	v.NoTrial = v.RequiresCharge && d.UpowerPreview != nil && !*d.UpowerPreview
	if d.Stat.Like != nil {
		v.Likes = *d.Stat.Like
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
	out := make([]string, 0, len(values))
	for _, raw := range values {
		if u := mediaURL(raw); u != "" && !slices.Contains(out, u) {
			out = append(out, u)
		}
	}
	return out
}

func (t dashTrack) urls() []string {
	values := append([]string{t.BaseURL, t.Base}, t.Backup...)
	return dedupMediaURLs(append(values, t.BackupURL...)...)
}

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

var ErrNoPlayableStream = errors.New("bili: no playable stream")

type playData struct {
	Preview previewFlag `json:"is_preview"`
	Quality int
	Accept  []int    `json:"accept_quality"`
	Labels  []string `json:"accept_description"`
	Formats []struct {
		Quality int
		New     string `json:"new_description"`
		Display string `json:"display_desc"`
	} `json:"support_formats"`
	Dash struct {
		Duration     float64
		Video, Audio []dashTrack
		Dolby        struct{ Audio []dashTrack }
		Flac         struct{ Audio *dashTrack }
	}
	Durl []struct {
		Length    int64
		URL       string
		BackupURL []string `json:"backup_url"`
	}
}

// Prefer the highest bitrate within each format. Keep CDN mirrors separate
// from the format choice so retries never silently change the chosen track.
func (d playData) audioTracks() []AudioTrack {
	var tracks []AudioTrack
	add := func(kind, label string, candidates []dashTrack) {
		var urls []string
		var bandwidth int
		for _, c := range candidates {
			if len(urls) > 0 && c.Bandwidth <= bandwidth {
				continue
			}
			if next := c.urls(); len(next) > 0 {
				urls, bandwidth = next, c.Bandwidth
			}
		}
		if len(urls) > 0 {
			tracks = append(tracks, AudioTrack{kind, label, urls})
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

func qualityOptions(labels map[int]string, available map[int]bool, selected int) (string, []QualityOption) {
	available[selected] = true
	options := make([]QualityOption, 0, len(available))
	for id := range available {
		if labels[id] == "" {
			labels[id] = fmt.Sprintf("QN %d", id)
		}
		options = append(options, QualityOption{id, labels[id]})
	}
	sort.Slice(options, func(i, j int) bool { return options[i].QN > options[j].QN })
	return labels[selected], options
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
	s := PlayStream{Preview: bool(d.Preview)}
	var video dashTrack
	available := map[int]bool{}
	for _, v := range d.Dash.Video {
		urls := v.urls()
		if len(urls) == 0 {
			continue
		}
		available[v.ID] = true
		if len(s.VideoURLs) == 0 || v.betterThan(video, qn, preferCodec) {
			video, s.VideoURLs = v, urls
		}
	}
	if len(s.VideoURLs) > 0 {
		s.MediaDuration = time.Duration(d.Dash.Duration * float64(time.Second))
		s.AudioTracks = d.audioTracks()
		s.SelectAudio("standard")
		s.Quality, s.Width, s.Height, s.VideoCodec = video.ID, video.Width, video.Height, video.Codecs
	} else if len(d.Durl) > 0 {
		// For charging trials timelength describes the full video, not the served clip.
		s.MediaDuration = time.Duration(d.Durl[0].Length) * time.Millisecond
		s.VideoURLs = dedupMediaURLs(append([]string{d.Durl[0].URL}, d.Durl[0].BackupURL...)...)
		s.Quality = d.Quality
		for _, id := range d.Accept {
			available[id] = true
		}
	}
	if len(s.VideoURLs) == 0 {
		return PlayStream{}, ErrNoPlayableStream
	}
	s.VideoURL = s.VideoURLs[0]
	s.ReuseUntil = streamDeadline(s)
	s.QualityLabel, s.Qualities = qualityOptions(labels, available, s.Quality)
	return s, nil
}

// A different sound track may be selected on resume. Respect the earliest
// expiry across the primary video and audio tracks, allowing for startup.
func streamDeadline(s PlayStream) time.Time {
	now := time.Now()
	expiry := func(raw string) time.Time {
		u, err := url.Parse(raw)
		if err == nil {
			if sec, err := strconv.ParseInt(u.Query().Get("deadline"), 10, 64); err == nil {
				return time.Unix(sec, 0).Add(-time.Minute)
			}
		}
		return now.Add(20 * time.Minute)
	}
	until := expiry(s.VideoURL)
	for _, track := range s.AudioTracks {
		if len(track.URLs) > 0 {
			if t := expiry(track.URLs[0]); t.Before(until) {
				until = t
			}
		}
	}
	return until
}

func playQuery(bvid string, cid int64, qn int) url.Values {
	if qn <= 0 {
		qn = 127
	}
	return url.Values{"bvid": {bvid}, "cid": {num(cid)}, "qn": {strconv.Itoa(qn)}, "fnval": {"4048"}, "fnver": {"0"}, "fourk": {"1"}}
}

func (c *Client) FetchPlayStreamWithPrefs(ctx context.Context, bvid string, cid int64, preferQN int, preferCodec string) (PlayStream, error) {
	return c.fetchPlayStream(ctx, playQuery(bvid, cid, preferQN), preferQN, preferCodec)
}

// Homepage cards use the UGC play endpoint. The preview player limits
// playback time locally and opens only the selected video representation.
func (c *Client) FetchCoverPreview(ctx context.Context, bvid string, cid int64) (PlayStream, error) {
	const qn = 32 // 480p, the web homepage default
	q := playQuery(bvid, cid, qn)
	q.Set("gaia_source", "view-card")
	q.Set("from_client", "BROWSER")
	return c.fetchPlayStream(ctx, q, qn, "auto")
}

func (c *Client) fetchPlayStream(ctx context.Context, q url.Values, preferQN int, preferCodec string) (PlayStream, error) {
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
