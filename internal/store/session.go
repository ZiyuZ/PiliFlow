package store

import "strings"

type DynamicMark struct {
	Scope string `json:"scope"`
	ID    string `json:"id"`
}

type Bookmark struct {
	UpdatedAt int64  `json:"updated_at,omitempty"`
	Second    int    `json:"second"`
	Note      string `json:"note,omitempty"`
}

type ViewingDay struct {
	Hours   [24]int        `json:"hours"`
	Authors map[string]int `json:"authors,omitempty"`
}

// SavedVideo contains reopenable metadata, never a playback stream URL.
type SavedVideo struct {
	RecentVideo
	ID        string `json:"id"`
	LocalPath string `json:"local_path,omitempty"`
	RoomID    int64  `json:"room_id,omitempty"`
}

type SavedQueue struct {
	Videos []SavedVideo `json:"videos"`
	QueueCursor
}

// The current part can change independently of the item added to the queue.
type QueueCursor struct {
	Current     string  `json:"current,omitempty"`
	CID         int64   `json:"cid,omitempty"`
	PartIndex   int     `json:"part_index,omitempty"`
	PositionSec float64 `json:"position_sec,omitempty"`
}

type SessionSnapshot struct {
	VideoRoute     int                              `json:"video_route,omitempty"`
	AudioRoute     int                              `json:"audio_route,omitempty"`
	OtherHistories map[string]SessionHistory        `json:"other_histories,omitempty"`
	BookmarkVideos map[string]SavedVideo            `json:"bookmark_videos,omitempty"`
	Viewing        map[string]map[string]ViewingDay `json:"viewing,omitempty"`
	Bookmarks      map[string][]Bookmark            `json:"bookmarks,omitempty"`
	SessionHistory
	Tabs          []SessionTab             `json:"tabs"`
	ActiveID      string                   `json:"active_id"`
	BrowseSection string                   `json:"browse_section"`
	BrowseScroll  map[string]float32       `json:"browse_scroll"`
	OpenedVideos  map[string][]OpenedVideo `json:"opened_videos,omitempty"`
	SettingsPage  int                      `json:"settings_page,omitempty"`
}

// SessionHistory is frozen while browsing privately. Embedding keeps the
// on-disk fields alongside the rest of the session.
type PartProgress struct {
	BVID     string  `json:"bv"`
	Position float64 `json:"pos"`
	Duration float64 `json:"duration"`
	Updated  int64   `json:"updated"`
}

type SessionHistory struct {
	Parts           map[int64]PartProgress `json:"parts,omitempty"`
	Queue           *SavedQueue            `json:"queue,omitempty"`
	DynamicMarks    []DynamicMark          `json:"dynamic_marks,omitempty"`
	DynamicBaseline string                 `json:"dynamic_baseline,omitempty"`
	SearchHistory   []string               `json:"search_history,omitempty"`
	RecentUID       string                 `json:"recent_uid,omitempty"`
	RecentVideos    []RecentVideo          `json:"recent_videos,omitempty"`
	HistoryPaused   bool                   `json:"history_paused,omitempty"`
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
	AudioOnly bool          `json:"audio_only,omitempty"`
	ID        string        `json:"id"`
	Kind      string        `json:"kind"`
	Title     string        `json:"title"`
	Query     string        `json:"query,omitempty"`
	Video     *SessionVideo `json:"video,omitempty"`
	User      *SessionUser  `json:"user,omitempty"`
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
	return loadJSON[SessionSnapshot](path)
}
func SaveSession(path string, s SessionSnapshot) error {
	return saveJSON(path, s)
}
