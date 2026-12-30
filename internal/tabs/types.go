package tabs

import (
	"github.com/ZiyuZ/PiliFlow/internal/media"
)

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

type DrawerState struct {
	Open bool
	Page DrawerTab
}
type UserSnapshot struct {
	MID        int64
	Name, Face string
	Sign, Sort string
}
type Tab struct {
	Drawer    DrawerState
	Sequence  bool // Only the live continuous-view tab owns the temporary list.
	AudioOnly bool // Explicit mode, independent of background playback policy.
	ID        TabID
	Kind      TabKind
	Title     string
	Pinned    bool
	Video     *media.Video
	User      *UserSnapshot
}
