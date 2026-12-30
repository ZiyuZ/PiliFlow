package store

import (
	"errors"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

type Profile struct {
	UID  string `toml:"uid"`
	Name string `toml:"name"`
}
type FavoriteRule struct {
	UID      string `toml:"uid"`
	FolderID int64  `toml:"folder_id"`
	Authors  string `toml:"authors"`
	Keywords string `toml:"keywords"`
	Triple   bool   `toml:"triple"`
}

type Config struct {
	ImageCacheMB  int               `toml:"image_cache_mb"`
	FavoriteRules []FavoriteRule    `toml:"favorite_rules,omitempty"`
	Profiles      []Profile         `toml:"profiles,omitempty"`
	Bangumi       BangumiConfig     `toml:"bangumi"`
	Appearance    AppearanceConfig  `toml:"appearance"`
	Navigation    NavigationConfig  `toml:"navigation"`
	Player        PlayerConfig      `toml:"player"`
	Filter        FilterConfig      `toml:"filter"`
	Shortcuts     map[string]string `toml:"shortcuts"`
	Update        UpdateConfig      `toml:"update"`
}

type BangumiConfig struct {
	Enabled  bool             `toml:"enabled"`
	AutoMark bool             `toml:"auto_mark"`
	Subjects map[string]int64 `toml:"subjects,omitempty"`
}

type UpdateConfig struct {
	AutoCheck         bool `toml:"auto_check"`
	CheckEngine       bool `toml:"check_engine"`
	IncludePrerelease bool `toml:"include_prerelease"`
}

type BlockedAuthor struct {
	MID  int64  `toml:"mid"`
	Name string `toml:"name"`
}

type FilterScopes struct {
	Home     bool `toml:"home"`
	Hot      bool `toml:"hot"`
	Search   bool `toml:"search"`
	Related  bool `toml:"related"`
	Dynamic  bool `toml:"dynamic"`
	Comments bool `toml:"comments"`
}

// DefaultFilterScopes enables content filtering on every feed surface.
func DefaultFilterScopes() FilterScopes {
	return FilterScopes{Home: true, Hot: true, Search: true, Related: true, Dynamic: true, Comments: true}
}

type FilterConfig struct {
	HomeMinViews         int             `toml:"home_min_views"`
	HomeExemptFollowing  bool            `toml:"home_exempt_following"`
	HomeRegions          []string        `toml:"home_regions,omitempty"`
	HomeMinLikePct       int             `toml:"home_min_like_pct"`
	Scopes               FilterScopes    `toml:"scopes"`
	MinDurationSec       int             `toml:"min_duration_sec"`
	MaxDurationMin       int             `toml:"max_duration_min"`
	BlockedKeywords      []string        `toml:"blocked_keywords"`
	WhitelistKeywords    []string        `toml:"whitelist_keywords"`
	BlockedAuthors       []BlockedAuthor `toml:"blocked_authors"`
	BlockedAuthorRules   []string        `toml:"blocked_author_rules"`
	BlockedBVIDs         []string        `toml:"blocked_bvids"`
	CommentMinLevel      int             `toml:"comment_min_level"`
	CommentHidePictures  bool            `toml:"comment_hide_pictures"`
	CommentBlockKeywords []string        `toml:"comment_block_keywords"`
	CommentBlockUsers    []BlockedAuthor `toml:"comment_block_users"`
	DynamicHideForward   bool            `toml:"dynamic_hide_forward"`
	DynamicHideImages    bool            `toml:"dynamic_hide_images"`
	DynamicBlockKeywords []string        `toml:"dynamic_block_keywords"`
	DynamicBlockAuthors  []BlockedAuthor `toml:"dynamic_block_authors"`
}

const (
	MinContentWidth = 800
	MaxContentWidth = 3840
	MinCardWidth    = 180
	MaxCardWidth    = 480
	MinTabRailWidth = 200
	MaxTabRailWidth = 360
)

type AppearanceConfig struct {
	ShowTabThumbnails bool    `toml:"show_tab_thumbnails"`
	ShowTabProgress   bool    `toml:"show_tab_progress"`
	TabLayout         string  `toml:"tab_layout"`
	TabRailWidth      int     `toml:"tab_rail_width"`
	TabRailCollapsed  bool    `toml:"tab_rail_collapsed"`
	AmbientLight      bool    `toml:"ambient_light"`
	UIScale           float64 `toml:"ui_scale"`
	Theme             string  `toml:"theme"`
	ReduceMotion      bool    `toml:"reduce_motion"`
	AccentColor       string  `toml:"accent_color"`
	LiteMode          bool    `toml:"lite_mode"`
	CardSize          string  `toml:"card_size"`
	CardWidthPx       int     `toml:"card_width_px"`
	ContentWidth      string  `toml:"content_width"`
	ContentWidthPx    int     `toml:"content_width_px"`
	ArticleFontSize   int     `toml:"article_font_size"`
	DynamicLayout     string  `toml:"dynamic_layout"`
	DynamicCardStyle  string  `toml:"dynamic_card_style"`
}
type NavigationConfig struct {
	HomeSource              string   `toml:"home_source,omitempty"`
	HomeProtocol            string   `toml:"home_protocol,omitempty"`
	OmitMessages            [4]bool  `toml:"omit_messages"`
	ContinuousHome          bool     `toml:"continuous_home"`
	DynamicPreview          bool     `toml:"dynamic_preview"`
	LivePreview             bool     `toml:"live_preview"`
	HomeSections            []string `toml:"home_sections,omitempty"`
	HiddenSections          []string `toml:"hidden_sections,omitempty"`
	HiddenCardFields        []string `toml:"hidden_card_fields,omitempty"`
	FoldFiltered            bool     `toml:"fold_filtered"`
	ThreadedReplies         bool     `toml:"threaded_replies"`
	RailOrder               []string `toml:"rail_order,omitempty"`
	HiddenRailItems         []string `toml:"hidden_rail_items,omitempty"`
	RefreshOnRailReselect   bool     `toml:"refresh_on_rail_reselect"`
	FoldPosts               bool     `toml:"fold_posts"`
	HideCompleted           bool     `toml:"hide_completed"`
	HomeCoverPreview        bool     `toml:"home_cover_preview"`
	ClickOpensInBackground  bool     `toml:"click_opens_in_background"`
	BackgroundFeedback      string   `toml:"background_feedback"`
	OpenUserInBackground    bool     `toml:"open_user_in_background"`
	OpenRelatedInBackground bool     `toml:"open_related_in_background"`
	AutoHideTitleBarInVideo bool     `toml:"auto_hide_title_bar_in_video"`
	AutoHideRailInVideo     bool     `toml:"auto_hide_rail_in_video"`
	StartupPage             string   `toml:"startup_page"`
	NewTabPosition          string   `toml:"new_tab_position"`
	CloseFocus              string   `toml:"close_focus"`
	CloseBehavior           string   `toml:"close_behavior"`
	ShowMessageBadge        bool     `toml:"show_message_badge"`
	ShowDynamicBadge        bool     `toml:"show_dynamic_badge"`
	ShowWatchLaterBadge     bool     `toml:"show_watch_later_badge"`
	ShowFavoritesBadge      bool     `toml:"show_favorites_badge"`
}
type RateRule struct {
	Author bool    `toml:"author"`
	Key    string  `toml:"key"`
	Rate   float64 `toml:"rate"`
}

type PlayerConfig struct {
	RateRules        []RateRule `toml:"rate_rules,omitempty"`
	BackgroundVolume int        `toml:"background_percent"`
	ExitFullscreen   bool       `toml:"exit_fullscreen"`
	DrawerPages      []string   `toml:"drawer_pages,omitempty"`
	HiddenDrawer     []string   `toml:"hidden_drawer,omitempty"`
	HiddenControls   []string   `toml:"hidden_controls"`
	NormalizeAudio   bool       `toml:"normalize_audio"`
	Tuning           [7]int     `toml:"tuning"`
	AutoRemoveLater  bool       `toml:"auto_remove_later"`

	DanmakuFontFamily     string    `toml:"danmaku_font_family"`
	DanmakuFontSize       int       `toml:"danmaku_font_size"`
	DanmakuFontWeight     int       `toml:"danmaku_font_weight"`
	DanmakuSpeedScale     float64   `toml:"danmaku_speed_scale"`
	DanmakuArea           float64   `toml:"danmaku_area"`
	DanmakuEffect         string    `toml:"danmaku_outline"`
	DanmakuBlockTop       bool      `toml:"danmaku_block_top"`
	DanmakuBlockBottom    bool      `toml:"danmaku_block_bottom"`
	DanmakuBlockScroll    bool      `toml:"danmaku_block_scroll"`
	RememberRate          bool      `toml:"remember_rate"`
	DanmakuEnabled        bool      `toml:"danmaku_enabled"`
	DanmakuOpacity        float64   `toml:"danmaku_opacity"`
	DanmakuMerge          bool      `toml:"danmaku_merge"`
	DanmakuMergeWindowSec int       `toml:"danmaku_merge_window_sec"`
	DanmakuEnlargeMerged  bool      `toml:"danmaku_enlarge_merged"`
	DanmakuDensity        int       `toml:"danmaku_density"`
	DanmakuAirdrop        bool      `toml:"danmaku_airdrop"`
	CommunitySkip         bool      `toml:"community_skip"`
	CommunityAuto         []string  `toml:"community_auto"`
	CommunityPrompt       bool      `toml:"community_prompt"`
	CommunityHighlights   bool      `toml:"community_highlights"`
	DanmakuBlockKeywords  []string  `toml:"danmaku_block_keywords"`
	DanmakuBlockRegex     []string  `toml:"danmaku_block_regex"`
	DanmakuBlockUsers     []string  `toml:"danmaku_block_users"`
	PlaybackRates         []float64 `toml:"playback_rates"`
	LongPressRate         float64   `toml:"long_press_rate"`
	ClickTogglePlay       bool      `toml:"click_toggle_play"`
	DoubleClickZones      bool      `toml:"double_click_zones"`
	DragGestures          bool      `toml:"drag_gestures"`
	WheelVolume           bool      `toml:"wheel_volume"`
	OverlayMaterial       string    `toml:"overlay_material"`
	GlassStrength         int       `toml:"glass_strength"`
	AutoPlayNext          string    `toml:"auto_play_next"`
	PreviousTabOnAdvance  string    `toml:"previous_tab_on_advance"`
	DrawerHoverReveal     bool      `toml:"drawer_hover_reveal"`
	ControlsHideSec       float64   `toml:"controls_hide_sec"`
	ControlLayout         string    `toml:"control_layout"`
	DrawerMode            string    `toml:"drawer_mode"`
	DrawerTheme           string    `toml:"drawer_theme"`
	DrawerOpacity         float64   `toml:"drawer_opacity"`
	AdaptiveFallback      string    `toml:"adaptive_fallback"`
	Volume                float64   `toml:"volume"`
	Muted                 bool      `toml:"muted"`
	PlaybackRate          float64   `toml:"playback_rate"`
	HardwareDecode        string    `toml:"hardware_decode"`
	BackgroundAudioOnly   bool      `toml:"background_audio_only"`
	KeepAudioOnTabSwitch  bool      `toml:"keep_audio_on_tab_switch"`
	PreferredQuality      int       `toml:"preferred_quality"`
	PreferredAudio        string    `toml:"preferred_audio"`
	DanmakuAvoidSubs      bool      `toml:"danmaku_avoid_subtitles"`
	DanmakuCloud          bool      `toml:"danmaku_cloud"`
	TimelineHeat          bool      `toml:"timeline_heat"`
	ChapterSnap           bool      `toml:"chapter_snap"`
	TimelineShots         bool      `toml:"timeline_shots"`
	PreferredRoute        string    `toml:"preferred_route"`
	PreferredCodec        string    `toml:"preferred_codec"`
	RenderQuality         string    `toml:"render_quality"`
	ReportHistory         bool      `toml:"report_history"`
	AutoResume            bool      `toml:"auto_resume"`
	SeekStepSec           int       `toml:"seek_step_sec"`
	VolumeStepPct         int       `toml:"volume_step_pct"`
	LoopMode              string    `toml:"loop_mode"`
	AspectMode            string    `toml:"aspect_mode"`
	SubtitleFontSize      int       `toml:"subtitle_font_size"`
	SubtitleBgOpacity     float64   `toml:"subtitle_bg_opacity"`
	SubtitleBottomPx      int       `toml:"subtitle_bottom_px"`
	SubtitlePref          string    `toml:"subtitle_pref"`
	Incognito             bool      `toml:"incognito"`
	KeepAliveTabs         int       `toml:"keep_alive_tabs"`
	VideoCacheMB          int       `toml:"video_cache_mb"`
	VideoPreload          string    `toml:"video_preload"`
}

func (c Config) Clone() Config {
	c.Profiles = slices.Clone(c.Profiles)
	c.FavoriteRules = slices.Clone(c.FavoriteRules)
	c.Navigation.RailOrder = slices.Clone(c.Navigation.RailOrder)
	c.Navigation.HiddenRailItems = slices.Clone(c.Navigation.HiddenRailItems)
	c.Shortcuts = maps.Clone(c.Shortcuts)
	c.Bangumi.Subjects = maps.Clone(c.Bangumi.Subjects)
	c.Filter.HomeRegions = slices.Clone(c.Filter.HomeRegions)
	c.Filter.BlockedKeywords = slices.Clone(c.Filter.BlockedKeywords)
	c.Filter.WhitelistKeywords = slices.Clone(c.Filter.WhitelistKeywords)
	c.Filter.BlockedAuthors = slices.Clone(c.Filter.BlockedAuthors)
	c.Filter.BlockedAuthorRules = slices.Clone(c.Filter.BlockedAuthorRules)
	c.Filter.BlockedBVIDs = slices.Clone(c.Filter.BlockedBVIDs)
	c.Filter.CommentBlockKeywords = slices.Clone(c.Filter.CommentBlockKeywords)
	c.Filter.CommentBlockUsers = slices.Clone(c.Filter.CommentBlockUsers)
	c.Filter.DynamicBlockKeywords = slices.Clone(c.Filter.DynamicBlockKeywords)
	c.Filter.DynamicBlockAuthors = slices.Clone(c.Filter.DynamicBlockAuthors)
	c.Player.DanmakuBlockKeywords = slices.Clone(c.Player.DanmakuBlockKeywords)
	c.Player.DanmakuBlockRegex = slices.Clone(c.Player.DanmakuBlockRegex)
	c.Player.DanmakuBlockUsers = slices.Clone(c.Player.DanmakuBlockUsers)
	c.Player.RateRules = slices.Clone(c.Player.RateRules)
	c.Player.DrawerPages = slices.Clone(c.Player.DrawerPages)
	c.Player.HiddenDrawer = slices.Clone(c.Player.HiddenDrawer)
	c.Player.HiddenControls = slices.Clone(c.Player.HiddenControls)
	c.Navigation.HomeSections = slices.Clone(c.Navigation.HomeSections)
	c.Navigation.HiddenSections = slices.Clone(c.Navigation.HiddenSections)
	c.Navigation.HiddenCardFields = slices.Clone(c.Navigation.HiddenCardFields)
	c.Player.PlaybackRates = slices.Clone(c.Player.PlaybackRates)
	c.Player.CommunityAuto = slices.Clone(c.Player.CommunityAuto)
	return c
}

func DefaultShortcuts() map[string]string {
	return map[string]string{
		"play_pause":    "Space",
		"seek_back":     "Left",
		"frame_back":    ",",
		"frame_forward": ".",
		"toggle_rate":   "R",
		"seek_forward":  "Right",
		"vol_up":        "Up",
		"vol_down":      "Down",
		"fullscreen":    "F",
		"drawer":        "D",
		"mute":          "M",
		"audio_mode":    "A",
		"pip":           "P",
		"screenshot":    "S",
		"bookmark":      "K",
		"danmaku":       "B",
	}
}

func normalizeShortcuts(input map[string]string) map[string]string {
	out := DefaultShortcuts()
	for k, v := range input {
		if _, known := out[k]; !known {
			continue
		}
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		out[k] = v
	}
	return out
}

func normalizeUniqueStrings(input []string) []string {
	var out []string
	for _, s := range input {
		s = strings.TrimSpace(s)
		if s == "" || slices.Contains(out, s) {
			continue
		}
		out = append(out, s)
	}
	return out
}

func normalizeUniqueFold(input []string) []string {
	var out []string
	seen := make(map[string]bool, len(input))
	for _, s := range input {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		key := strings.ToLower(s)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, s)
	}
	return out
}

func normalizeBlockedAuthors(input []BlockedAuthor) []BlockedAuthor {
	var out []BlockedAuthor
	midIndex := make(map[int64]int)
	nameIndex := make(map[string]int)
	for _, a := range input {
		a.Name = strings.TrimSpace(a.Name)
		if a.MID <= 0 {
			a.MID = 0
			if a.Name == "" {
				continue
			}
			key := strings.ToLower(a.Name)
			if _, ok := nameIndex[key]; ok {
				continue
			}
			nameIndex[key] = len(out)
			out = append(out, a)
			continue
		}
		if idx, ok := midIndex[a.MID]; ok {
			if out[idx].Name == "" && a.Name != "" {
				out[idx].Name = a.Name
			}
			continue
		}
		midIndex[a.MID] = len(out)
		out = append(out, a)
	}
	return out
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func normalizeFilter(f FilterConfig) FilterConfig {
	return FilterConfig{
		Scopes:               f.Scopes,
		HomeMinViews:         clampInt(f.HomeMinViews, 0, 1000000),
		HomeExemptFollowing:  f.HomeExemptFollowing,
		HomeRegions:          normalizeUniqueFold(f.HomeRegions),
		HomeMinLikePct:       clampInt(f.HomeMinLikePct, 0, 20),
		MinDurationSec:       clampInt(f.MinDurationSec, 0, 3600),
		MaxDurationMin:       clampInt(f.MaxDurationMin, 0, 600),
		BlockedKeywords:      normalizeUniqueFold(f.BlockedKeywords),
		WhitelistKeywords:    normalizeUniqueFold(f.WhitelistKeywords),
		BlockedAuthorRules:   normalizeUniqueFold(f.BlockedAuthorRules),
		BlockedAuthors:       normalizeBlockedAuthors(f.BlockedAuthors),
		BlockedBVIDs:         normalizeUniqueFold(f.BlockedBVIDs),
		CommentMinLevel:      clampInt(f.CommentMinLevel, 0, 6),
		CommentHidePictures:  f.CommentHidePictures,
		CommentBlockKeywords: normalizeUniqueFold(f.CommentBlockKeywords),
		CommentBlockUsers:    normalizeBlockedAuthors(f.CommentBlockUsers),
		DynamicHideForward:   f.DynamicHideForward,
		DynamicHideImages:    f.DynamicHideImages,
		DynamicBlockKeywords: normalizeUniqueFold(f.DynamicBlockKeywords),
		DynamicBlockAuthors:  normalizeBlockedAuthors(f.DynamicBlockAuthors),
	}
}

var ImageCacheLimitsMB = []int{128, 256, 512, 1024, 2048, 4096, 0}
var VideoCacheLimitsMB = []int{0, 128, 256, 512, 1024, 2048}

func DefaultConfig() Config {
	return Config{
		ImageCacheMB: 512,
		Appearance:   AppearanceConfig{TabLayout: "horizontal", ShowTabProgress: true, TabRailWidth: 248, UIScale: 1, Theme: "system", AccentColor: "pink", CardSize: "normal", CardWidthPx: 300, ContentWidth: "standard", ContentWidthPx: 1560, ArticleFontSize: 17, DynamicLayout: "auto", DynamicCardStyle: "flush"},
		Navigation: NavigationConfig{HomeProtocol: "web",
			ClickOpensInBackground: true, BackgroundFeedback: "auto",
			StartupPage: "restore", NewTabPosition: "end", CloseFocus: "right", CloseBehavior: "quit",
			ShowMessageBadge: true, ShowDynamicBadge: true, RefreshOnRailReselect: true,
			ThreadedReplies: true, FoldPosts: true,
		},
		Player: PlayerConfig{DanmakuEnabled: true, DanmakuOpacity: .95, DanmakuMerge: true, DanmakuMergeWindowSec: 30, DanmakuEnlargeMerged: true, DanmakuAirdrop: true,
			DanmakuFontSize: 24, DanmakuFontWeight: 700, DanmakuSpeedScale: 1.0, DanmakuArea: .5, DanmakuEffect: "enhanced", RememberRate: true,
			BackgroundVolume: 100, PlaybackRates: []float64{.5, .75, 1, 1.25, 1.5, 2, 2.5, 3}, LongPressRate: 2,
			HiddenControls: []string{"截图", "播放诊断"}, ControlsHideSec: 2.5, ClickTogglePlay: true, DoubleClickZones: true, DragGestures: true, WheelVolume: true,
			AutoPlayNext: "queue", PreviousTabOnAdvance: "delay", ExitFullscreen: true,
			VideoCacheMB: 256, VideoPreload: "smart",
			OverlayMaterial: "liquid", GlassStrength: 65, DrawerMode: "adaptive", DrawerTheme: "dark", DrawerOpacity: 0.90, AdaptiveFallback: "squeeze", Volume: 0.8, PlaybackRate: 1, HardwareDecode: "auto", BackgroundAudioOnly: true,
			ControlLayout: "floating", ChapterSnap: true,
			PreferredAudio: "standard", DanmakuAvoidSubs: true, DanmakuCloud: true, TimelineHeat: true, TimelineShots: true,
			CommunityAuto: []string{"sponsor", "interaction", "padding"}, CommunityHighlights: true,
			PreferredQuality: 0, PreferredRoute: "auto", PreferredCodec: "auto", RenderQuality: "standard", ReportHistory: true, AutoResume: true, SeekStepSec: 10, VolumeStepPct: 5,
			LoopMode: "off", AspectMode: "auto", SubtitleFontSize: 18, SubtitleBgOpacity: 0.72, SubtitleBottomPx: 34, SubtitlePref: "off", Incognito: false, KeepAliveTabs: 3},
		Filter:    normalizeFilter(FilterConfig{Scopes: DefaultFilterScopes()}),
		Shortcuts: DefaultShortcuts(),
		Update:    UpdateConfig{AutoCheck: true, IncludePrerelease: false},
	}
}

func Load(path string) (Config, error) {
	cfg, err := readConfig(path, false)
	if errors.Is(err, os.ErrNotExist) {
		return DefaultConfig(), nil
	}
	return cfg, err
}

func LoadImport(path string) (Config, error) {
	return readConfig(path, true)
}

func readConfig(path string, importing bool) (Config, error) {
	cfg := DefaultConfig()
	meta, err := toml.DecodeFile(path, &cfg)
	if err != nil {
		return DefaultConfig(), err
	}
	// An unrelated TOML file would otherwise silently reset every preference.
	if importing && !meta.IsDefined("appearance", "theme") && !meta.IsDefined("player", "playback_rates") && !meta.IsDefined("shortcuts", "play_pause") {
		return Config{}, errors.New("未找到 PiliFlow 的配置项")
	}
	defaults := DefaultConfig()
	if !slices.Contains(ImageCacheLimitsMB, cfg.ImageCacheMB) {
		cfg.ImageCacheMB = defaults.ImageCacheMB
	}
	if !slices.Contains([]string{"system", "dark", "light"}, cfg.Appearance.Theme) {
		cfg.Appearance.Theme = defaults.Appearance.Theme
	}
	if cfg.Player.ControlLayout != "docked" {
		cfg.Player.ControlLayout = defaults.Player.ControlLayout
	}
	if !slices.Contains([]string{"adaptive", "overlay", "squeeze"}, cfg.Player.DrawerMode) {
		cfg.Player.DrawerMode = defaults.Player.DrawerMode
	}
	if !slices.Contains([]string{"overlay", "squeeze"}, cfg.Player.AdaptiveFallback) {
		cfg.Player.AdaptiveFallback = defaults.Player.AdaptiveFallback
	}
	if v := cfg.Player.Volume; math.IsNaN(v) || v < 0 || v > 1 {
		cfg.Player.Volume = defaults.Player.Volume
	}
	if !slices.Contains([]string{"pink", "blue", "green", "amber", "system"}, cfg.Appearance.AccentColor) {
		cfg.Appearance.AccentColor = defaults.Appearance.AccentColor
	}
	if math.IsNaN(cfg.Appearance.UIScale) || cfg.Appearance.UIScale == 0 {
		cfg.Appearance.UIScale = 1
	}
	cfg.Appearance.UIScale = min(1.5, max(.85, cfg.Appearance.UIScale))
	if !slices.Contains([]string{"compact", "normal", "large", "custom"}, cfg.Appearance.CardSize) {
		cfg.Appearance.CardSize = defaults.Appearance.CardSize
	}
	if !slices.Contains([]string{"full", "standard", "narrow", "custom"}, cfg.Appearance.ContentWidth) {
		cfg.Appearance.ContentWidth = defaults.Appearance.ContentWidth
	}
	if cfg.Appearance.TabLayout != "vertical" {
		cfg.Appearance.TabLayout = defaults.Appearance.TabLayout
	}
	if cfg.Appearance.TabRailWidth < MinTabRailWidth || cfg.Appearance.TabRailWidth > MaxTabRailWidth {
		cfg.Appearance.TabRailWidth = defaults.Appearance.TabRailWidth
	}
	if cfg.Appearance.CardWidthPx < MinCardWidth || cfg.Appearance.CardWidthPx > MaxCardWidth {
		cfg.Appearance.CardWidthPx = defaults.Appearance.CardWidthPx
	}
	if cfg.Appearance.ContentWidthPx < MinContentWidth || cfg.Appearance.ContentWidthPx > MaxContentWidth {
		cfg.Appearance.ContentWidthPx = defaults.Appearance.ContentWidthPx
	}
	cfg.Appearance.ArticleFontSize = max(14, min(26, cfg.Appearance.ArticleFontSize))
	if !slices.Contains([]string{"auto", "two", "single"}, cfg.Appearance.DynamicLayout) {
		cfg.Appearance.DynamicLayout = defaults.Appearance.DynamicLayout
	}
	if !slices.Contains([]string{"flush", "inset"}, cfg.Appearance.DynamicCardStyle) {
		cfg.Appearance.DynamicCardStyle = defaults.Appearance.DynamicCardStyle
	}
	if !slices.Contains([]string{"home", "hot", "dynamic", "restore"}, cfg.Navigation.StartupPage) {
		cfg.Navigation.StartupPage = defaults.Navigation.StartupPage
	}
	if !slices.Contains([]string{"auto", "text", "tabs"}, cfg.Navigation.BackgroundFeedback) {
		cfg.Navigation.BackgroundFeedback = defaults.Navigation.BackgroundFeedback
	}
	if !slices.Contains([]string{"end", "right"}, cfg.Navigation.NewTabPosition) {
		cfg.Navigation.NewTabPosition = defaults.Navigation.NewTabPosition
	}
	if !slices.Contains([]string{"right", "left", "recent"}, cfg.Navigation.CloseFocus) {
		cfg.Navigation.CloseFocus = defaults.Navigation.CloseFocus
	}
	if cfg.Navigation.CloseBehavior != "tray" {
		cfg.Navigation.CloseBehavior = defaults.Navigation.CloseBehavior
	}
	cfg.Player.GlassStrength = min(100, max(0, cfg.Player.GlassStrength))
	switch cfg.Player.OverlayMaterial {
	case "liquid", "frosted", "plain":
	default:
		cfg.Player.OverlayMaterial = DefaultConfig().Player.OverlayMaterial
	}
	switch cfg.Player.AutoPlayNext {
	case "queue", "related", "off":
	default:
		cfg.Player.AutoPlayNext = DefaultConfig().Player.AutoPlayNext
	}
	switch cfg.Player.PreviousTabOnAdvance {
	case "close", "delay", "keep":
	default:
		cfg.Player.PreviousTabOnAdvance = defaults.Player.PreviousTabOnAdvance
	}
	if !slices.Contains([]string{"dark", "light", "system"}, cfg.Player.DrawerTheme) {
		cfg.Player.DrawerTheme = defaults.Player.DrawerTheme
	}
	if !(cfg.Player.DrawerOpacity >= 0.50 && cfg.Player.DrawerOpacity <= 1.00) {
		cfg.Player.DrawerOpacity = defaults.Player.DrawerOpacity
	}
	cfg.Player.PlaybackRates = NormalizeRates(cfg.Player.PlaybackRates)
	p, pdefaults := &cfg.Player, defaults.Player
	if p.ControlsHideSec != 0 && !(p.ControlsHideSec >= .5 && p.ControlsHideSec <= 15) {
		p.ControlsHideSec = pdefaults.ControlsHideSec
	}
	if p.DanmakuFontSize < 12 || p.DanmakuFontSize > 48 {
		p.DanmakuFontSize = pdefaults.DanmakuFontSize
	}
	if p.DanmakuFontWeight < 400 || p.DanmakuFontWeight > 700 || p.DanmakuFontWeight%100 != 0 {
		p.DanmakuFontWeight = pdefaults.DanmakuFontWeight
	}
	if !(p.DanmakuArea >= .1 && p.DanmakuArea <= 1) {
		p.DanmakuArea = pdefaults.DanmakuArea
	}
	if !(p.DanmakuSpeedScale >= .5 && p.DanmakuSpeedScale <= 2.5) {
		p.DanmakuSpeedScale = pdefaults.DanmakuSpeedScale
	}
	// The old default "stroke" now selects enhanced. Keep an explicit opt-out.
	switch p.DanmakuEffect {
	case "enhanced", "outline", "soft", "none":
	case "shadow":
		p.DanmakuEffect = "soft"
	default:
		p.DanmakuEffect = pdefaults.DanmakuEffect
	}
	if !(p.DanmakuOpacity >= .1 && p.DanmakuOpacity <= 1) {
		p.DanmakuOpacity = pdefaults.DanmakuOpacity
	}
	if !slices.Contains(p.PlaybackRates, p.LongPressRate) {
		p.LongPressRate = pdefaults.LongPressRate
		if !slices.Contains(p.PlaybackRates, p.LongPressRate) {
			p.LongPressRate = 1
		}
	}
	if !(p.PlaybackRate >= .25 && p.PlaybackRate <= 5) {
		p.PlaybackRate = 1
	}
	if p.HardwareDecode != "auto" && p.HardwareDecode != "no" {
		p.HardwareDecode = pdefaults.HardwareDecode
	}
	if !slices.Contains([]int{0, 120, 116, 112, 80, 64}, p.PreferredQuality) {
		p.PreferredQuality = pdefaults.PreferredQuality
	}
	if !slices.Contains([]string{"standard", "flac", "dolby"}, p.PreferredAudio) {
		p.PreferredAudio = pdefaults.PreferredAudio
	}
	if !slices.Contains([]string{"auto", "main", "backup", "backup2"}, p.PreferredRoute) {
		p.PreferredRoute = pdefaults.PreferredRoute
	}
	if !slices.Contains([]string{"auto", "hevc", "avc", "av1"}, p.PreferredCodec) {
		p.PreferredCodec = pdefaults.PreferredCodec
	}
	if !slices.Contains([]string{"lite", "standard", "high"}, p.RenderQuality) {
		p.RenderQuality = pdefaults.RenderQuality
	}
	if p.SeekStepSec < 1 || p.SeekStepSec > 60 {
		p.SeekStepSec = pdefaults.SeekStepSec
	}
	if p.VolumeStepPct < 1 || p.VolumeStepPct > 20 {
		p.VolumeStepPct = pdefaults.VolumeStepPct
	}
	if !slices.Contains([]string{"off", "single", "list", "shuffle"}, p.LoopMode) {
		p.LoopMode = pdefaults.LoopMode
	}
	if !slices.Contains([]string{"auto", "cover", "fill", "16:9", "4:3"}, p.AspectMode) {
		p.AspectMode = pdefaults.AspectMode
	}
	if p.SubtitleFontSize < 12 || p.SubtitleFontSize > 36 {
		p.SubtitleFontSize = pdefaults.SubtitleFontSize
	}
	if !(p.SubtitleBgOpacity >= 0 && p.SubtitleBgOpacity <= 1) {
		p.SubtitleBgOpacity = pdefaults.SubtitleBgOpacity
	}
	if p.SubtitleBottomPx < 12 || p.SubtitleBottomPx > 160 {
		p.SubtitleBottomPx = pdefaults.SubtitleBottomPx
	}
	if !slices.Contains([]string{"off", "prefer_human", "auto"}, p.SubtitlePref) {
		p.SubtitlePref = pdefaults.SubtitlePref
	}
	if p.KeepAliveTabs < 1 || p.KeepAliveTabs > 5 {
		p.KeepAliveTabs = pdefaults.KeepAliveTabs
	}
	if !slices.Contains(VideoCacheLimitsMB, p.VideoCacheMB) {
		p.VideoCacheMB = pdefaults.VideoCacheMB
	}
	if !slices.Contains([]string{"off", "smart", "all"}, p.VideoPreload) {
		p.VideoPreload = pdefaults.VideoPreload
	}
	if p.DanmakuMergeWindowSec < 5 || p.DanmakuMergeWindowSec > 120 {
		p.DanmakuMergeWindowSec = pdefaults.DanmakuMergeWindowSec
	}
	if p.DanmakuDensity < 0 {
		p.DanmakuDensity = 0
	} else if p.DanmakuDensity > 0 && p.DanmakuDensity < 10 {
		p.DanmakuDensity = 10
	} else if p.DanmakuDensity > 100 {
		p.DanmakuDensity = 100
	}
	p.DanmakuBlockKeywords = normalizeUniqueStrings(p.DanmakuBlockKeywords)
	p.DanmakuBlockRegex = normalizeUniqueStrings(p.DanmakuBlockRegex)
	p.DanmakuBlockUsers = normalizeUniqueStrings(p.DanmakuBlockUsers)
	cfg.Shortcuts = normalizeShortcuts(cfg.Shortcuts)
	cfg.Filter = normalizeFilter(cfg.Filter)
	if cfg.Navigation.HomeProtocol != "desktop" && cfg.Navigation.HomeProtocol != "app" {
		cfg.Navigation.HomeProtocol = "web"
	}
	return cfg, nil
}

func Save(path string, cfg Config) error {
	return writeAtomic(path, func(w io.Writer) error { return toml.NewEncoder(w).Encode(cfg) })
}

func writeAtomic(path string, encode func(io.Writer) error) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = encode(f)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func NormalizeRates(input []float64) []float64 {
	var rates []float64
	for _, r := range input {
		if r >= .25 && r <= 5 {
			rates = append(rates, r)
		}
	}
	if len(rates) == 0 {
		return DefaultConfig().Player.PlaybackRates
	}
	rates = append(rates, 1)
	slices.Sort(rates)
	return slices.Compact(rates)
}
