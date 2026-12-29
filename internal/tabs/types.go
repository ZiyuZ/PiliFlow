package tabs

type TabID string

const BrowseTabID TabID = "browse"

type TabKind string

const (
	KindNewTab TabKind = "new_tab"
	KindBrowse TabKind = "browse"
	KindVideo  TabKind = "video"
	KindUser   TabKind = "user"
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

type DrawerTab string

const (
	DrawerTabOverview   DrawerTab = "overview"
	DrawerTabComments   DrawerTab = "comments"
	DrawerTabEpisodes   DrawerTab = "episodes"
	DrawerTabRelated    DrawerTab = "related"
	DrawerTabAuthor     DrawerTab = "author"
	DrawerTabDanmaku    DrawerTab = "danmaku"
	DrawerTabQueue      DrawerTab = "queue"
	DrawerTabMarks      DrawerTab = "marks"
	DrawerTabTranscript DrawerTab = "transcript"
)

type VideoSnapshot struct {
	ChargingExclusive        bool     `json:"-"`
	HomeLikePct              *float64 `json:"-"`
	IsPGC                    bool
	SeasonID, EpisodeID      int64
	ID, BVID                 string
	CoverURL                 string
	AID, CID                 int64
	Title, Author, LocalPath string
	AuthorMID                int64
	DurationSec, PositionSec float64
	CoverProgress            float32 `json:"-"` // List metadata only, never a resume position.
	ViewedAt                 int64
	PartIndex                int
	DrawerOpen               bool
	DrawerTab                DrawerTab
	IsLive                   bool
	RoomID                   int64
}
type UserSnapshot struct {
	MID        int64
	Name, Face string
	Sign, Sort string
}
type Tab struct {
	Sequence  bool // Only the live continuous-view tab owns the temporary list.
	AudioOnly bool // Explicit mode, independent of background playback policy.
	ID        TabID
	Kind      TabKind
	Title     string
	Pinned    bool
	Video     *VideoSnapshot
	User      *UserSnapshot
}
