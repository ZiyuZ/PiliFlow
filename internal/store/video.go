package store

import (
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/media"
)

// History and recent opens may only contain public video identifiers.
// A queue, bookmark or tab can also refer to a local file or live room.
func NewRecentVideo(v media.Video) RecentVideo {
	cover, _, _ := strings.Cut(v.CoverURL, "?")
	return RecentVideo{
		SeasonID: v.SeasonID, EpisodeID: v.EpisodeID,
		BVID: v.OnlineID(), AID: v.AID, CID: v.CID, PartIndex: v.PartIndex, Title: v.Title,
		Author: v.Author, AuthorMID: v.AuthorMID, CoverURL: cover, ChargingExclusive: v.ChargingExclusive,
		DurationSec: v.DurationSec, PositionSec: media.ClampPosition(v.PositionSec, v.DurationSec), ViewedAt: v.ViewedAt,
	}
}

func (v RecentVideo) VideoID() string {
	if v.EpisodeID > 0 || v.SeasonID > 0 {
		return media.Season(v.SeasonID, v.EpisodeID).ID
	}
	return v.BVID
}

func (v RecentVideo) Video() media.Video {
	return media.Video{
		Identity: media.Identity{ID: v.VideoID(), IsPGC: v.EpisodeID > 0 || v.SeasonID > 0, SeasonID: v.SeasonID, EpisodeID: v.EpisodeID, BVID: v.BVID, AID: v.AID, CID: v.CID, PartIndex: v.PartIndex},
		Metadata: media.Metadata{Title: v.Title, Author: v.Author, AuthorMID: v.AuthorMID, CoverURL: v.CoverURL, DurationSec: v.DurationSec, ChargingExclusive: v.ChargingExclusive},
		Progress: media.Progress{PositionSec: media.ClampPosition(v.PositionSec, v.DurationSec), ViewedAt: v.ViewedAt},
	}
}

func localPath(path string) string {
	if strings.Contains(path, "://") {
		return ""
	}
	return path
}

func NewSavedVideo(v media.Video) SavedVideo {
	return SavedVideo{RecentVideo: NewRecentVideo(v), ID: v.ID, LocalPath: localPath(v.LocalPath), RoomID: v.RoomID}
}

func (item SavedVideo) Video() media.Video {
	v := item.RecentVideo.Video()
	v.ID, v.LocalPath, v.RoomID, v.IsLive = item.ID, localPath(item.LocalPath), item.RoomID, item.RoomID > 0
	return v
}
