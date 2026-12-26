package bili

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var subtitleTagRE = regexp.MustCompile(`(?s)<[^>]*>`)

// ParseSubtitleFile parses a local subtitle file into cues. The format is
// detected from the extension or content: Bilibili BCC JSON, WebVTT, or SRT.
func ParseSubtitleFile(filename string, data []byte) ([]SubtitleCue, error) {
	text := string(data)
	text = strings.TrimPrefix(text, "\ufeff")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil, errors.New("bili: empty subtitle file")
	}
	ext := strings.ToLower(filepath.Ext(filename))
	var cues []SubtitleCue
	switch {
	case ext == ".json" || strings.HasPrefix(trimmed, "{"):
		var d struct {
			Body []struct {
				From    float64 `json:"from"`
				To      float64 `json:"to"`
				Content string  `json:"content"`
			} `json:"body"`
		}
		if err := json.Unmarshal([]byte(trimmed), &d); err != nil {
			return nil, fmt.Errorf("bili: parse subtitle json: %w", err)
		}
		for _, c := range d.Body {
			content := cleanSubtitleText(c.Content)
			if content == "" {
				continue
			}
			cues = append(cues, SubtitleCue{From: c.From, To: c.To, Content: content})
		}
	case ext == ".vtt" || strings.HasPrefix(strings.ToUpper(trimmed), "WEBVTT"):
		cues = parseTimedSubtitles(text)
	default:
		cues = parseTimedSubtitles(text)
	}
	if len(cues) == 0 {
		return nil, errors.New("bili: no valid subtitle cues")
	}
	sort.SliceStable(cues, func(i, j int) bool { return cues[i].From < cues[j].From })
	return cues, nil
}

func cleanSubtitleText(s string) string {
	s = subtitleTagRE.ReplaceAllString(s, "")
	return strings.TrimSpace(s)
}

func parseTimedSubtitles(text string) []SubtitleCue {
	lines := strings.Split(text, "\n")
	var cues []SubtitleCue
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if !strings.Contains(line, "-->") {
			continue
		}
		left, right, _ := strings.Cut(line, "-->")
		from, okFrom := parseSubtitleTime(left)
		to, okTo := parseSubtitleTime(right)
		if !okFrom || !okTo {
			continue
		}
		i++
		var parts []string
		for i < len(lines) {
			l := strings.TrimSpace(lines[i])
			if l == "" {
				break
			}
			if strings.Contains(l, "-->") {
				i--
				break
			}
			parts = append(parts, l)
			i++
		}
		content := cleanSubtitleText(strings.Join(parts, "\n"))
		if content == "" {
			continue
		}
		cues = append(cues, SubtitleCue{From: from, To: to, Content: content})
	}
	return cues
}

func parseSubtitleTime(raw string) (float64, bool) {
	s := strings.TrimSpace(raw)
	if i := strings.IndexAny(s, " \t"); i >= 0 {
		s = s[:i]
	}
	s = strings.Replace(s, ",", ".", 1)
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	var hours int
	if len(parts) == 3 {
		h, err := strconv.Atoi(parts[0])
		if err != nil || h < 0 {
			return 0, false
		}
		hours = h
		parts = parts[1:]
	}
	minutes, err := strconv.Atoi(parts[0])
	if err != nil || minutes < 0 || minutes >= 60 {
		return 0, false
	}
	secPart := parts[1]
	secStr, fracStr, hasFrac := strings.Cut(secPart, ".")
	seconds, err := strconv.Atoi(secStr)
	if err != nil || seconds < 0 || seconds >= 60 {
		return 0, false
	}
	frac := 0.0
	if hasFrac && fracStr != "" {
		f, err := strconv.ParseFloat("0."+fracStr, 64)
		if err != nil || f < 0 || f >= 1 {
			return 0, false
		}
		frac = f
	}
	return float64(hours*3600+minutes*60+seconds) + frac, true
}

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

var allowedMediaHosts = []string{
	"hdslb.com",
	"bilibili.com",
	"bilivideo.com",
	"biliapi.net",
}

// IsAllowedMediaHost reports whether rawURL is an https URL on a known
// Bilibili media/API host. Callers fetching remote media or subtitle URLs
// should validate through this helper to avoid SSRF to arbitrary or private
// hosts.
func IsAllowedMediaHost(rawURL string) bool {
	normalized := strings.TrimSpace(rawURL)
	if strings.HasPrefix(normalized, "//") {
		normalized = "https:" + normalized
	}
	if normalized == "" {
		return false
	}
	u, err := url.Parse(normalized)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return false
	}
	for _, domain := range allowedMediaHosts {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

func (c *Client) FetchSubtitleCues(ctx context.Context, subtitleURL string) ([]SubtitleCue, error) {
	target := AllowedMediaURL(subtitleURL)
	if target == "" {
		return nil, errors.New("bili: subtitle URL host not allowed")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range c.StreamHeaders() {
		req.Header.Set(k, v)
	}
	client := *c.http
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(req)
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
