package store

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
)

type DynamicMark struct {
	Scope        string `json:"scope"`
	ID           string `json:"id"`
	DividerID    string `json:"divider_id,omitempty"`
	DividerUntil int64  `json:"divider_until,omitempty"`
}

type SessionSnapshot struct {
	DynamicMarks    []DynamicMark            `json:"dynamic_marks,omitempty"`
	Tabs            []SessionTab             `json:"tabs"`
	ActiveID        string                   `json:"active_id"`
	BrowseSection   string                   `json:"browse_section"`
	BrowseScroll    map[string]float32       `json:"browse_scroll"`
	DynamicBaseline string                   `json:"dynamic_baseline,omitempty"`
	SearchHistory   []string                 `json:"search_history,omitempty"`
	RecentUID       string                   `json:"recent_uid,omitempty"`
	RecentVideos    []RecentVideo            `json:"recent_videos,omitempty"`
	OpenedVideos    map[string][]OpenedVideo `json:"opened_videos,omitempty"`
	HistoryPaused   bool                     `json:"history_paused,omitempty"`
	SettingsPage    int                      `json:"settings_page,omitempty"`
}

// OpenedVideo contains no stream URLs, credentials or local file names.
type OpenedVideo struct {
	RecentVideo
	OpenedAt int64 `json:"opened_at"`
	Watched  bool  `json:"watched,omitempty"`
}

// RecentVideo stores only the details needed to render and reopen a VOD.
type RecentVideo struct {
	SeasonID    int64   `json:"season_id,omitempty"`
	EpisodeID   int64   `json:"episode_id,omitempty"`
	BVID        string  `json:"bvid"`
	AID         int64   `json:"aid,omitempty"`
	CID         int64   `json:"cid,omitempty"`
	PartIndex   int     `json:"part_index,omitempty"`
	Title       string  `json:"title"`
	Author      string  `json:"author,omitempty"`
	AuthorMID   int64   `json:"author_mid,omitempty"`
	CoverURL    string  `json:"cover_url,omitempty"`
	DurationSec float64 `json:"duration_sec"`
	PositionSec float64 `json:"position_sec"`
	ViewedAt    int64   `json:"viewed_at"`
}

// PushSearchHistory moves a trimmed query to the front of the history list.
func PushSearchHistory(list []string, query string, maxItems int) []string {
	query = strings.TrimSpace(query)
	if query == "" {
		return list
	}
	out := make([]string, 0, len(list)+1)
	out = append(out, query)
	seen := map[string]bool{query: true}
	for _, entry := range list {
		entry = strings.TrimSpace(entry)
		if entry == "" || seen[entry] {
			continue
		}
		seen[entry] = true
		out = append(out, entry)
	}
	if maxItems > 0 && len(out) > maxItems {
		out = out[:maxItems]
	}
	return out
}

// RemoveSearchHistory drops matching entries while preserving order.
func RemoveSearchHistory(list []string, query string) []string {
	query = strings.TrimSpace(query)
	out := make([]string, 0, len(list))
	for _, entry := range list {
		if strings.TrimSpace(entry) == query {
			continue
		}
		out = append(out, entry)
	}
	return out
}

// SessionTab deliberately excludes playback sources and temporary cover URLs.
type SessionTab struct {
	ID      string        `json:"id"`
	Kind    string        `json:"kind"`
	Title   string        `json:"title"`
	ScrollY float32       `json:"scroll_y,omitempty"`
	Query   string        `json:"query,omitempty"`
	Video   *SessionVideo `json:"video,omitempty"`
	User    *SessionUser  `json:"user,omitempty"`
}
type SessionUser struct {
	MID  int64  `json:"mid"`
	Name string `json:"name"`
	Face string `json:"face,omitempty"`
	Sign string `json:"sign,omitempty"`
	Sort string `json:"sort,omitempty"`
}
type SessionVideo struct {
	SeasonID    int64   `json:"season_id,omitempty"`
	EpisodeID   int64   `json:"episode_id,omitempty"`
	ID          string  `json:"id"`
	BVID        string  `json:"bvid,omitempty"`
	CID         int64   `json:"cid,omitempty"`
	Author      string  `json:"author,omitempty"`
	AuthorMID   int64   `json:"author_mid,omitempty"`
	LocalPath   string  `json:"local_path,omitempty"`
	PositionSec float64 `json:"position_sec"`
	PartIndex   int     `json:"part_index,omitempty"`
	DrawerOpen  bool    `json:"drawer_open"`
	DrawerTab   string  `json:"drawer_tab"`
	IsLive      bool    `json:"is_live,omitempty"`
	RoomID      int64   `json:"room_id,omitempty"`
}

func LoadSession(path string) (SessionSnapshot, error) {
	var s SessionSnapshot
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err = json.Unmarshal(data, &s); err != nil {
		return SessionSnapshot{}, err
	}
	return s, nil
}
func SaveSession(path string, s SessionSnapshot) error {
	return writeAtomic(path, func(w io.Writer) error { return json.NewEncoder(w).Encode(s) })
}
