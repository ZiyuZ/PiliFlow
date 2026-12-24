package store

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Appearance AppearanceConfig  `toml:"appearance"`
	Navigation NavigationConfig  `toml:"navigation"`
	Player     PlayerConfig      `toml:"player"`
	Filter     FilterConfig      `toml:"filter"`
	Shortcuts  map[string]string `toml:"shortcuts"`
	Update     UpdateConfig      `toml:"update"`
}

type UpdateConfig struct {
	AutoCheck         bool `toml:"auto_check"`
	IncludePrerelease bool `toml:"include_prerelease"`
}

type FilterConfig struct {
	BlockedKeywords   []string `toml:"blocked_keywords"`
	BlockedAuthorMIDs []int64  `toml:"blocked_author_mids"`
}

type AppearanceConfig struct {
	Theme        string `toml:"theme"`
	ReduceMotion bool   `toml:"reduce_motion"`
	AccentColor  string `toml:"accent_color"`
	LiteMode     bool   `toml:"lite_mode"`
}
type NavigationConfig struct {
	ClickOpensInBackground  bool   `toml:"click_opens_in_background"`
	AutoHideTitleBarInVideo bool   `toml:"auto_hide_title_bar_in_video"`
	AutoHideRailInVideo     bool   `toml:"auto_hide_rail_in_video"`
	StartupPage             string `toml:"startup_page"`
	NewTabPosition          string `toml:"new_tab_position"`
	CloseFocus              string `toml:"close_focus"`
	AutoCloseQueuedTab      bool   `toml:"auto_close_queued_tab"`
	CloseBehavior           string `toml:"close_behavior"`
}
type PlayerConfig struct {
	DanmakuFontSize int `toml:"danmaku_font_size"`
	// Deprecated: migrated to DanmakuSpeedScale on Load.
	DanmakuSpeed          string    `toml:"danmaku_speed"`
	DanmakuSpeedScale     float64   `toml:"danmaku_speed_scale"`
	DanmakuArea           float64   `toml:"danmaku_area"`
	DanmakuOutline        string    `toml:"danmaku_outline"`
	DanmakuBold           bool      `toml:"danmaku_bold"`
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
	AutoPlayNext          string    `toml:"auto_play_next"`
	DrawerHoverReveal     bool      `toml:"drawer_hover_reveal"`
	ControlsHideSec       float64   `toml:"controls_hide_sec"`
	DrawerMode            string    `toml:"drawer_mode"`
	AdaptiveFallback      string    `toml:"adaptive_fallback"`
	Volume                float64   `toml:"volume"`
	Muted                 bool      `toml:"muted"`
	PlaybackRate          float64   `toml:"playback_rate"`
	HardwareDecode        string    `toml:"hardware_decode"`
	BackgroundAudioOnly   bool      `toml:"background_audio_only"`
	PreferredQuality      int       `toml:"preferred_quality"`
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
}

// DefaultShortcuts returns the clean default keyboard shortcut bindings.
func DefaultShortcuts() map[string]string {
	return map[string]string{
		"play_pause":   "Space",
		"seek_back":    "Left",
		"seek_forward": "Right",
		"vol_up":       "Up",
		"vol_down":     "Down",
		"fullscreen":   "F",
		"drawer":       "D",
		"mute":         "M",
		"audio_mode":   "A",
		"pip":          "P",
		"screenshot":   "S",
		"danmaku":      "B",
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

func normalizeFilter(f FilterConfig) FilterConfig {
	var keywords []string
	for _, kw := range f.BlockedKeywords {
		kw = strings.TrimSpace(kw)
		if kw == "" || slices.Contains(keywords, kw) {
			continue
		}
		keywords = append(keywords, kw)
	}
	var mids []int64
	for _, mid := range f.BlockedAuthorMIDs {
		if mid <= 0 || slices.Contains(mids, mid) {
			continue
		}
		mids = append(mids, mid)
	}
	return FilterConfig{BlockedKeywords: keywords, BlockedAuthorMIDs: mids}
}

func DefaultConfig() Config {
	return Config{
		Appearance: AppearanceConfig{Theme: "system", AccentColor: "pink"},
		Navigation: NavigationConfig{ClickOpensInBackground: true, StartupPage: "home", NewTabPosition: "end", CloseFocus: "right", CloseBehavior: "quit"},
		Player: PlayerConfig{DanmakuEnabled: true, DanmakuOpacity: .85, DanmakuMerge: true, DanmakuMergeWindowSec: 30, DanmakuEnlargeMerged: true, DanmakuAirdrop: true,
			DanmakuFontSize: 22, DanmakuSpeed: "normal", DanmakuSpeedScale: 1.0, DanmakuArea: .5, DanmakuOutline: "stroke", DanmakuBold: true, RememberRate: true,
			PlaybackRates: []float64{.5, .75, 1, 1.25, 1.5, 2, 2.5, 3}, LongPressRate: 2,
			ControlsHideSec: 2.5, ClickTogglePlay: true, DoubleClickZones: true, DragGestures: true, WheelVolume: true,
			OverlayMaterial: "liquid", AutoPlayNext: "queue", DrawerMode: "adaptive", AdaptiveFallback: "squeeze", Volume: 0.8, PlaybackRate: 1, HardwareDecode: "auto", BackgroundAudioOnly: true,
			PreferredQuality: 0, PreferredCodec: "auto", RenderQuality: "standard", ReportHistory: true, AutoResume: true, SeekStepSec: 10, VolumeStepPct: 5,
			LoopMode: "off", AspectMode: "auto", SubtitleFontSize: 18, SubtitleBgOpacity: 0.72, SubtitleBottomPx: 34, SubtitlePref: "off", Incognito: false},
		Filter:    normalizeFilter(FilterConfig{}),
		Shortcuts: DefaultShortcuts(),
		Update:    UpdateConfig{AutoCheck: true, IncludePrerelease: false},
	}
}

type ConfigStore struct{}

func (ConfigStore) Load(path string) (Config, error) {
	cfg := DefaultConfig()
	cfg.Player.DanmakuSpeedScale = 0
	_, err := toml.DecodeFile(path, &cfg)
	if errors.Is(err, os.ErrNotExist) {
		return DefaultConfig(), nil
	}
	if err != nil {
		return DefaultConfig(), err
	}
	defaults := DefaultConfig()
	if !slices.Contains([]string{"pink", "blue", "green", "amber", "system"}, cfg.Appearance.AccentColor) {
		cfg.Appearance.AccentColor = defaults.Appearance.AccentColor
	}
	if !slices.Contains([]string{"home", "hot", "dynamic", "restore"}, cfg.Navigation.StartupPage) {
		cfg.Navigation.StartupPage = defaults.Navigation.StartupPage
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
	cfg.Player.PlaybackRates = NormalizeRates(cfg.Player.PlaybackRates)
	p, pdefaults := &cfg.Player, defaults.Player
	if p.ControlsHideSec != 0 && !(p.ControlsHideSec >= .5 && p.ControlsHideSec <= 15) {
		p.ControlsHideSec = pdefaults.ControlsHideSec
	}
	if p.DanmakuFontSize < 12 || p.DanmakuFontSize > 48 {
		p.DanmakuFontSize = pdefaults.DanmakuFontSize
	}
	if !(p.DanmakuArea >= .1 && p.DanmakuArea <= 1) {
		p.DanmakuArea = pdefaults.DanmakuArea
	}
	if !slices.Contains([]string{"slow", "normal", "fast"}, p.DanmakuSpeed) {
		p.DanmakuSpeed = pdefaults.DanmakuSpeed
	}
	if p.DanmakuSpeedScale == 0 {
		switch p.DanmakuSpeed {
		case "slow":
			p.DanmakuSpeedScale = 0.75
		case "fast":
			p.DanmakuSpeedScale = 1.35
		default:
			p.DanmakuSpeedScale = pdefaults.DanmakuSpeedScale
		}
	} else if !(p.DanmakuSpeedScale >= .5 && p.DanmakuSpeedScale <= 2.5) {
		p.DanmakuSpeedScale = pdefaults.DanmakuSpeedScale
	}
	if !slices.Contains([]string{"stroke", "shadow", "none"}, p.DanmakuOutline) {
		p.DanmakuOutline = pdefaults.DanmakuOutline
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
	return cfg, nil
}
func (ConfigStore) Save(path string, cfg Config) error {
	return writeAtomic(path, func(w io.Writer) error { return toml.NewEncoder(w).Encode(cfg) })
}

func Load(path string) (Config, error)   { return ConfigStore{}.Load(path) }
func Save(path string, cfg Config) error { return ConfigStore{}.Save(path, cfg) }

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
