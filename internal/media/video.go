// Package media describes playable content without any window, player or
// account state. Values are copied into feeds, queues and tab snapshots.
package media

import (
	"fmt"
	"strings"
)

// Identity addresses a video. CID and PartIndex select a part within a
// submission; an unresolved season link can later become a specific episode.
type Identity struct {
	ID, BVID            string
	AID, CID            int64
	PartIndex           int
	IsPGC               bool
	SeasonID, EpisodeID int64
	IsLive              bool
	RoomID              int64
	LocalPath           string
}

func (v Identity) OnlineID() string {
	if v.LocalPath != "" || v.IsLive {
		return ""
	}
	if v.BVID != "" {
		return v.BVID
	}
	if strings.HasPrefix(v.ID, "BV") {
		return v.ID
	}
	return ""
}

func (v Identity) IsOnlineVideo() bool { return v.IsPGC || v.OnlineID() != "" }

func Submission(bvid string, aid, cid int64) Identity {
	return Identity{ID: bvid, BVID: bvid, AID: aid, CID: cid}
}

func Live(room int64) Identity {
	return Identity{ID: fmt.Sprintf("live-%d", room), IsLive: true, RoomID: room}
}

func Local(path string) Identity { return Identity{ID: path, LocalPath: path} }

func Season(sid, eid int64) Identity {
	id := fmt.Sprintf("ss%d", sid)
	if eid > 0 {
		id = fmt.Sprintf("ep%d", eid)
	}
	return Identity{ID: id, IsPGC: true, SeasonID: sid, EpisodeID: eid}
}

// Matches resolves an incoming navigation target against an existing video.
// A whole-season link may open an episode, but an episode targets only itself.
func (v Identity) Matches(other Identity) bool {
	switch {
	case v.IsPGC || other.IsPGC:
		if !v.IsPGC || !other.IsPGC {
			return false
		}
		if v.EpisodeID > 0 {
			return v.EpisodeID == other.EpisodeID
		}
		return v.SeasonID > 0 && v.SeasonID == other.SeasonID
	case v.IsLive || other.IsLive:
		return v.IsLive && other.IsLive && v.RoomID > 0 && v.RoomID == other.RoomID
	default:
		return v.ID != "" && v.ID == other.ID || v.BVID != "" && v.BVID == other.BVID && v.CID == other.CID
	}
}

type Metadata struct {
	Title, Author, CoverURL string
	AuthorMID               int64
	DurationSec             float64
	ChargingExclusive       bool
}

// Progress is an actual checkpoint. A percentage supplied by a list is
// presentation data and cannot be used to seek.
type Progress struct {
	PositionSec float64
	ViewedAt    int64
}

type Video struct {
	Identity
	Metadata
	Progress
}

func ClampPosition(position, duration float64) float64 {
	if duration > 0 {
		return min(position, duration)
	}
	return position
}

func Fraction(position, duration float64) float32 {
	if position == -1 {
		return 1
	}
	if duration <= 0 {
		return 0
	}
	return float32(max(0, min(1, position/duration)))
}

func (v Video) Fraction() float32 { return Fraction(v.PositionSec, v.DurationSec) }
