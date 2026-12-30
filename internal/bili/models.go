package bili

import "time"

type VideoRelation struct {
	Liked     bool `json:"like"`
	Coins     int  `json:"coin"`
	Favorited bool `json:"favorite"`
	Followed  bool `json:"attention"`
}

type FavFolderWithState struct {
	ID         int64
	Title      string
	MediaCount int
	Favored    bool
}

type SubtitleTrack struct {
	ID               int64
	Lan, LanDoc, URL string
	IsAI             bool
}

type SubtitleCue struct {
	From, To float64
	Content  string
}

type VideoChapter struct {
	From, To          float64
	Content, ImageURL string
}

type PlayerInfo struct {
	LastPlayTimeMS int64
	LastPlayCID    int64
	Subtitles      []SubtitleTrack
	Chapters       []VideoChapter
}

type UserCard struct {
	MID                               int64
	Name, Face, Sign                  string
	Follower, Following, ArchiveCount int64
	Followed                          bool
}

type UserVideosPage struct {
	Items   []VideoItem
	Total   int
	HasMore bool
}

type VideoItem struct {
	Region                  string
	Followed                bool
	ChargingExclusive       bool
	HomeLikePct             *float64
	BVID                    string
	AID, CID                int64
	Title, Author           string
	AuthorMID               int64
	AuthorFace, CoverURL    string
	DurationSec             int
	PlaybackPercent         float64
	ProgressSec             int
	ViewedAt                int64
	Views, Danmaku, PubDate int64
	Desc, Reason            string
}

type DynamicPost struct {
	Published                          int64
	Reading                            LinkTarget
	Liked                              bool
	ID, Type, Author                   string
	AuthorMID                          int64
	AuthorFace, TimeLabel, Text        string
	Video                              *VideoItem
	Room                               *LiveRoom
	Images                             []string
	QuoteTitle, QuoteText, QuoteSource string
	Shares, Comments, Likes            int64
	CommentOID                         int64
	CommentType                        int
}

type FavFolder struct {
	ID         int64
	Title      string
	MediaCount int    `json:"media_count"`
	Intro      string `json:"intro,omitempty"`
	Attr       int    `json:"attr,omitempty"`
}

type SearchOptions struct {
	Guest    bool
	Keyword  string
	Order    string
	Duration int
	TID      int
	Page     int
}

type SearchUserItem struct {
	MID    int64
	Name   string
	Face   string
	Sign   string
	Fans   int64
	Videos int64
}

type HotSearchItem struct {
	Keyword  string
	ShowName string
	Icon     string
}

type UGCSeason struct {
	ID       int64
	Title    string
	Intro    string
	Cover    string
	Sections []UGCSeasonSection
}

type UGCSeasonSection struct {
	ID       int64
	Title    string
	Episodes []UGCSeasonEpisode
}

type UGCSeasonEpisode struct {
	ID, AID, CID          int64
	BVID, Title, CoverURL string
	PubDate               int64
	DurationSec           int
}

type VideoDetail struct {
	VideoItem
	RequiresCharge bool
	NoTrial        bool
	Pages          []VideoPage

	Likes, Coins, Favorites, Shares int64
	Season                          *UGCSeason
}

type VideoPage struct {
	CID         int64
	Page        int
	Part        string
	DurationSec int `json:"duration"`
}

type QualityOption struct {
	QN    int
	Label string
}

type LiveRoom struct {
	RoomID, ShortID, UID      int64
	Title, Uname, Face, Cover string
	Badge, WatchedText        string
	AreaName, ParentAreaName  string
	Online                    int64
	LiveStatus                int
}

type LiveStream struct {
	URLs      []string
	QN        int
	QNLabel   string
	Qualities []QualityOption
	Headers   map[string]string
}

type LiveDanmakuInfo struct {
	Token string
	Hosts []string
}

type LiveMessage struct {
	Kind       string
	Text       string
	Author     string
	AuthorUID  int64
	Color      uint32
	Popularity uint32
	Timestamp  time.Time
}

type AudioTrack struct {
	Kind, Label string
	URLs        []string
}

type PlayStream struct {
	ReuseUntil         time.Time
	MediaDuration      time.Duration
	AudioTracks        []AudioTrack
	Preview            bool
	VideoURL, AudioURL string
	VideoURLs          []string
	AudioURLs          []string
	Quality            int
	QualityLabel       string
	Qualities          []QualityOption
	Width, Height      int
	VideoCodec         string
	Headers            map[string]string
}

type Comment struct {
	RPID, ParentID     int64
	Author, AuthorFace string
	AuthorMID          int64
	AuthorLevel        int
	TimeUnix           int64
	Content            string
	Likes              int64
	Liked              bool
	UpLiked            bool
	Pinned             bool
	ReplyCount         int
	Pictures           []string
	Emotes             map[string]string
	Replies            []Comment
}

type DanmakuItem struct {
	Own            bool // Confirmed local send or matching live chat author.
	ID             int64
	TimeSec        float64
	Mode, FontSize int
	Color          uint32
	MidHash        string
	Text           string
}
