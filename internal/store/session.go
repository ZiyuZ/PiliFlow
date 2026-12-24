package store

import (
	"encoding/json"
	"errors"
	"io"
	"os"
)

type SessionSnapshot struct {
	Tabs            []SessionTab       `json:"tabs"`
	ActiveID        string             `json:"active_id"`
	BrowseSection   string             `json:"browse_section"`
	BrowseScroll    map[string]float32 `json:"browse_scroll"`
	DynamicBaseline string             `json:"dynamic_baseline,omitempty"`
}

// SessionTab deliberately excludes playback sources and temporary cover URLs.
type SessionTab struct {
	ID      string        `json:"id"`
	Kind    string        `json:"kind"`
	Title   string        `json:"title"`
	ScrollY float32       `json:"scroll_y,omitempty"`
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
