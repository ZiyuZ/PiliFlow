package tabs

import "time"

type TabID string

const BrowseTabID TabID = "browse"

type TabKind string

const (
	KindNewTab     TabKind = "new_tab"
	KindBrowse     TabKind = "browse"
	KindVideo      TabKind = "video"
	KindSearch     TabKind = "search"
	KindUser       TabKind = "user"
	KindCollection TabKind = "collection"
)

type BrowseSection string

const (
	SectionMessages   BrowseSection = "messages"
	SectionHot        BrowseSection = "hot"
	SectionWatchLater BrowseSection = "watch_later"
	SectionHome       BrowseSection = "home"
	SectionDynamic    BrowseSection = "dynamic"
	SectionFavorites  BrowseSection = "favorites"
	SectionHistory    BrowseSection = "history"
	SectionSettings   BrowseSection = "settings"
	SectionDevPreview BrowseSection = "dev-preview"
	SectionLive       BrowseSection = "live"
)

type DrawerMode string

const (
	DrawerAdaptive DrawerMode = "adaptive"
	DrawerSqueeze  DrawerMode = "squeeze"
	DrawerOverlay  DrawerMode = "overlay"
)

type DrawerTab string

const (
	DrawerTabOverview DrawerTab = "overview"
	DrawerTabComments DrawerTab = "comments"
	DrawerTabEpisodes DrawerTab = "episodes"
	DrawerTabRelated  DrawerTab = "related"
	DrawerTabAuthor   DrawerTab = "author"
	DrawerTabDanmaku  DrawerTab = "danmaku"
	DrawerTabQueue    DrawerTab = "queue"
)

type VideoSnapshot struct {
	IsPGC                              bool
	SeasonID, EpisodeID                int64
	ID, BVID                           string
	CoverURL                           string
	AID, CID                           int64
	Title, Author, CoverKey, LocalPath string
	AuthorMID                          int64
	DurationSec, PositionSec           float64
	CoverProgress                      float32 `json:"-"` // List metadata only, never a resume position.
	ViewedAt                           int64
	PartIndex                          int
	Quality                            string
	DrawerOpen                         bool
	DrawerTab                          DrawerTab
	IsLive                             bool
	RoomID                             int64
}
type UserSnapshot struct {
	MID        int64
	Name, Face string
	Sign, Sort string
}
type Tab struct {
	ID        TabID
	Kind      TabKind
	Title     string
	Pinned    bool
	Section   BrowseSection
	Video     *VideoSnapshot
	User      *UserSnapshot
	ScrollY   float32
	CreatedAt time.Time
}
