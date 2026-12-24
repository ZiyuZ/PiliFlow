package store

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

func TestConfigDefaultsAndAtomicReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.toml")
	cfg, err := Load(path)
	if err != nil || !reflect.DeepEqual(cfg, DefaultConfig()) || !cfg.Navigation.ClickOpensInBackground || cfg.Player.Volume != 0.8 || !cfg.Player.BackgroundAudioOnly {
		t.Fatalf("missing config: %+v %v", cfg, err)
	}
	if err := os.WriteFile(path, []byte("[navigation]\nclick_opens_in_background=false\n[player]\nvolume=0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	want := cfg
	want.Navigation.ClickOpensInBackground = false
	want.Player.Volume = 0
	cfg, err = Load(path)
	if err != nil || !reflect.DeepEqual(cfg, want) {
		t.Fatalf("partial config: %+v %v", cfg, err)
	}
	cfg.Appearance.Theme = "dark"
	cfg.Player.Muted = true
	cfg.Player.PlaybackRate = 1.5
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	failure := errors.New("interrupted")
	err = writeAtomic(path, func(w io.Writer) error {
		if _, err := io.WriteString(w, "partial"); err != nil {
			return err
		}
		return failure
	})
	if !errors.Is(err, failure) {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || !reflect.DeepEqual(got, cfg) {
		t.Fatalf("previous config lost: %+v %v", got, err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Fatalf("temporary file leaked: %v %v", entries, err)
	}
}

func TestConfigNewFieldsDefaultsAndValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Appearance.AccentColor != "pink" || cfg.Appearance.LiteMode ||
		cfg.Navigation.StartupPage != "home" || cfg.Navigation.NewTabPosition != "end" ||
		cfg.Navigation.CloseFocus != "right" || cfg.Navigation.AutoCloseQueuedTab || cfg.Navigation.CloseBehavior != "quit" ||
		cfg.Player.PreferredQuality != 0 || cfg.Player.PreferredCodec != "auto" ||
		!cfg.Player.ReportHistory || !cfg.Player.AutoResume || cfg.Player.SeekStepSec != 10 || cfg.Player.VolumeStepPct != 5 ||
		cfg.Player.HardwareDecode != "auto" {
		t.Fatalf("unexpected new defaults: %+v", cfg)
	}

	valid := `[appearance]
accent_color = "blue"
lite_mode = true
[navigation]
startup_page = "restore"
new_tab_position = "right"
close_focus = "recent"
auto_close_queued_tab = true
close_behavior = "tray"
[player]
preferred_quality = 116
preferred_codec = "hevc"
report_history = false
auto_resume = false
seek_step_sec = 30
volume_step_pct = 10
hardware_decode = "no"
`
	if err := os.WriteFile(path, []byte(valid), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Appearance.AccentColor != "blue" || !cfg.Appearance.LiteMode ||
		cfg.Navigation.StartupPage != "restore" || cfg.Navigation.NewTabPosition != "right" ||
		cfg.Navigation.CloseFocus != "recent" || !cfg.Navigation.AutoCloseQueuedTab || cfg.Navigation.CloseBehavior != "tray" ||
		cfg.Player.PreferredQuality != 116 || cfg.Player.PreferredCodec != "hevc" ||
		cfg.Player.ReportHistory || cfg.Player.AutoResume || cfg.Player.SeekStepSec != 30 || cfg.Player.VolumeStepPct != 10 ||
		cfg.Player.HardwareDecode != "no" {
		t.Fatalf("valid new fields not loaded: %+v", cfg)
	}

	invalid := `[appearance]
accent_color = "neon"
[navigation]
startup_page = "somewhere"
new_tab_position = "left"
close_focus = "up"
close_behavior = "explode"
[player]
preferred_quality = 999
preferred_codec = "vp9"
seek_step_sec = 99
volume_step_pct = 50
danmaku_speed_scale = 9.9
danmaku_font_size = 99
danmaku_opacity = 0.01
danmaku_area = 0.01
controls_hide_sec = 99
hardware_decode = "maybe"
`
	if err := os.WriteFile(path, []byte(invalid), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg, DefaultConfig()) {
		t.Fatalf("invalid new fields did not fall back: %+v", cfg)
	}
}

func TestSessionUserAndAuthorMIDRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	in := SessionSnapshot{Tabs: []SessionTab{
		{ID: "video-1", Kind: "video", Video: &SessionVideo{ID: "bv1", AuthorMID: 42}},
		{ID: "user-1", Kind: "user", Title: "Alice", User: &SessionUser{MID: 42, Name: "Alice", Face: "face", Sign: "sign", Sort: "1"}},
	}}
	if err := SaveSession(path, in); err != nil {
		t.Fatal(err)
	}
	out, err := LoadSession(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out, in) {
		t.Fatalf("session round trip: got %+v want %+v", out, in)
	}
}

func TestSearchHistoryAndSnapshotRoundTrip(t *testing.T) {
	got := PushSearchHistory([]string{" rust ", "go", ""}, "  go  ", 20)
	if !reflect.DeepEqual(got, []string{"go", "rust"}) {
		t.Fatalf("push: %v", got)
	}
	got = PushSearchHistory([]string{"a", "b", "c"}, "d", 2)
	if !reflect.DeepEqual(got, []string{"d", "a"}) {
		t.Fatalf("cap: %v", got)
	}
	if got := PushSearchHistory(got, "  ", 20); !reflect.DeepEqual(got, []string{"d", "a"}) {
		t.Fatalf("empty query mutated list: %v", got)
	}
	if got := RemoveSearchHistory([]string{"go", "rust", "go"}, "go"); !reflect.DeepEqual(got, []string{"rust"}) {
		t.Fatalf("remove: %v", got)
	}

	path := filepath.Join(t.TempDir(), "session.json")
	in := SessionSnapshot{
		Tabs:          []SessionTab{{ID: "search-1", Kind: "search", Title: "go"}},
		SearchHistory: []string{"go", "rust"},
	}
	if err := SaveSession(path, in); err != nil {
		t.Fatal(err)
	}
	out, err := LoadSession(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out, in) || !reflect.DeepEqual(out.SearchHistory, []string{"go", "rust"}) {
		t.Fatalf("session round trip: got %+v want %+v", out, in)
	}
}

func TestBatch3ConfigRoundTripAndValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	raw := `[player]
loop_mode = "list"
aspect_mode = "16:9"
subtitle_font_size = 26
subtitle_bg_opacity = 0.5
subtitle_bottom_px = 80
subtitle_pref = "prefer_human"
incognito = true
[filter]
blocked_keywords = [" spoiler ", "", "spoiler", "ad", " "]
blocked_author_mids = [42, -1, 0, 42, 7]
[shortcuts]
play_pause = "K"
screenshot = "  X  "
unknown_action = "Z"
`
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	p := cfg.Player
	if p.LoopMode != "list" || p.AspectMode != "16:9" || p.SubtitleFontSize != 26 || p.SubtitleBgOpacity != 0.5 || p.SubtitleBottomPx != 80 || p.SubtitlePref != "prefer_human" || !p.Incognito {
		t.Fatalf("new player fields not loaded: %+v", p)
	}
	if !reflect.DeepEqual(cfg.Filter.BlockedKeywords, []string{"spoiler", "ad"}) ||
		!reflect.DeepEqual(cfg.Filter.BlockedAuthorMIDs, []int64{42, 7}) {
		t.Fatalf("filter not normalized: %+v", cfg.Filter)
	}
	if cfg.Shortcuts["play_pause"] != "K" || cfg.Shortcuts["screenshot"] != "X" || cfg.Shortcuts["mute"] != "M" || len(cfg.Shortcuts) != len(DefaultShortcuts()) {
		t.Fatalf("shortcuts not merged: %+v", cfg.Shortcuts)
	}
	if _, ok := cfg.Shortcuts["unknown_action"]; ok {
		t.Fatalf("unknown shortcut kept: %+v", cfg.Shortcuts)
	}
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	again, err := Load(path)
	if err != nil || !reflect.DeepEqual(again, cfg) {
		t.Fatalf("new fields round trip: %+v %v", again, err)
	}

	bad := `[player]
loop_mode = "forever"
aspect_mode = "stretch"
subtitle_font_size = 8
subtitle_bg_opacity = 1.5
subtitle_bottom_px = 300
subtitle_pref = "always"
`
	if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg, DefaultConfig()) {
		t.Fatalf("invalid new fields did not fall back: %+v", cfg)
	}

	// Zero background opacity is a valid explicit value.
	if err := os.WriteFile(path, []byte("[player]\nsubtitle_bg_opacity = 0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(path)
	if err != nil || cfg.Player.SubtitleBgOpacity != 0 {
		t.Fatalf("zero opacity rejected: %+v %v", cfg.Player, err)
	}
}

func TestUpdateConfigDefaultsAndRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Update.AutoCheck || cfg.Update.IncludePrerelease {
		t.Fatalf("unexpected update defaults: %+v", cfg.Update)
	}
	if !DefaultConfig().Update.AutoCheck || DefaultConfig().Update.IncludePrerelease {
		t.Fatalf("DefaultConfig update mismatch: %+v", DefaultConfig().Update)
	}

	// Explicit values override defaults.
	raw := `[update]
auto_check = false
include_prerelease = true
`
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Update.AutoCheck || !cfg.Update.IncludePrerelease {
		t.Fatalf("update fields not loaded: %+v", cfg.Update)
	}

	// Save and reload preserves the update settings.
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || !reflect.DeepEqual(got.Update, UpdateConfig{AutoCheck: false, IncludePrerelease: true}) {
		t.Fatalf("update config round trip: %+v %v", got.Update, err)
	}

	// Partial [update] table keeps the AutoCheck default.
	if err := os.WriteFile(path, []byte("[update]\ninclude_prerelease = true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(path)
	if err != nil || !cfg.Update.AutoCheck || !cfg.Update.IncludePrerelease {
		t.Fatalf("partial update config: %+v %v", cfg.Update, err)
	}
}

func TestLoadPlaybackRates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	for raw, want := range map[string][]float64{"[]": DefaultConfig().Player.PlaybackRates, "[2.25, 0.5, 2.25, 8.0]": {.5, 1, 2.25}} {
		if err := os.WriteFile(path, []byte("[player]\nplayback_rates="+raw+"\nwheel_volume=false\n"), 0600); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(path)
		if err != nil || cfg.Player.WheelVolume || !cfg.Player.ClickTogglePlay || !reflect.DeepEqual(cfg.Player.PlaybackRates, want) {
			t.Fatal(cfg, err)
		}
	}
}

func TestBatch4DanmakuConfigAndValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	p := cfg.Player
	if !p.DanmakuMerge || p.DanmakuMergeWindowSec != 30 || !p.DanmakuEnlargeMerged ||
		p.DanmakuDensity != 0 || !p.DanmakuAirdrop ||
		len(p.DanmakuBlockKeywords) != 0 || len(p.DanmakuBlockRegex) != 0 || len(p.DanmakuBlockUsers) != 0 {
		t.Fatalf("unexpected danmaku defaults: %+v", p)
	}

	raw := `[player]
danmaku_merge = false
danmaku_merge_window_sec = 45
danmaku_enlarge_merged = false
danmaku_density = 60
danmaku_airdrop = false
danmaku_block_keywords = [" spoiler ", "", "spoiler", "广告", " "]
danmaku_block_regex = [" ^\\d+$ ", "", "^\\d+$", "广告"]
danmaku_block_users = [" deadbeef ", "", "DEADBEEF", "cafebabe"]
`
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	p = cfg.Player
	if p.DanmakuMerge || p.DanmakuMergeWindowSec != 45 || p.DanmakuEnlargeMerged ||
		p.DanmakuDensity != 60 || p.DanmakuAirdrop {
		t.Fatalf("danmaku fields not loaded: %+v", p)
	}
	if !reflect.DeepEqual(p.DanmakuBlockKeywords, []string{"spoiler", "广告"}) ||
		!reflect.DeepEqual(p.DanmakuBlockRegex, []string{`^\d+$`, "广告"}) ||
		!reflect.DeepEqual(p.DanmakuBlockUsers, []string{"deadbeef", "DEADBEEF", "cafebabe"}) {
		t.Fatalf("danmaku strings not normalized: %+v", p)
	}
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	again, err := Load(path)
	if err != nil || !reflect.DeepEqual(again, cfg) {
		t.Fatalf("danmaku config round trip: %+v %v", again, err)
	}

	invalid := `[player]
danmaku_merge_window_sec = 4
danmaku_density = 9
`
	if err := os.WriteFile(path, []byte(invalid), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Load(path)
	want := DefaultConfig()
	want.Player.DanmakuDensity = 10
	if err != nil || !reflect.DeepEqual(cfg, want) {
		t.Fatalf("invalid danmaku fields did not fall back and clamp: %+v %v", cfg, err)
	}
	for _, tc := range []struct {
		raw          string
		window, dens int
	}{
		{"danmaku_merge_window_sec = 5\ndanmaku_density = 10\n", 5, 10},
		{"danmaku_merge_window_sec = 120\ndanmaku_density = 100\n", 120, 100},
		{"danmaku_merge_window_sec = 30\ndanmaku_density = 0\n", 30, 0},
		{"danmaku_merge_window_sec = 30\ndanmaku_density = 1\n", 30, 10},
		{"danmaku_merge_window_sec = 30\ndanmaku_density = 101\n", 30, 100},
		{"danmaku_merge_window_sec = 30\ndanmaku_density = -5\n", 30, 0},
	} {
		if err := os.WriteFile(path, []byte("[player]\n"+tc.raw), 0600); err != nil {
			t.Fatal(err)
		}
		cfg, err = Load(path)
		if err != nil || cfg.Player.DanmakuMergeWindowSec != tc.window || cfg.Player.DanmakuDensity != tc.dens {
			t.Fatalf("boundary config %q: %+v %v", tc.raw, cfg.Player, err)
		}
	}
}

func waitForConfig(t *testing.T, path string, want func(Config) bool) Config {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		cfg, err := Load(path)
		if err == nil && want(cfg) {
			return cfg
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for config at %s: last=%+v err=%v", path, cfg, err)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestConfigSaverCoalescesRapidSchedules(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.toml")
	saver := NewConfigSaver(path, 40*time.Millisecond, nil)
	for i := 0; i < 25; i++ {
		cfg := DefaultConfig()
		cfg.Player.SeekStepSec = i + 1
		saver.Schedule(cfg)
	}
	got := waitForConfig(t, path, func(c Config) bool { return c.Player.SeekStepSec == 25 })
	if got.Player.SeekStepSec != 25 {
		t.Fatalf("latest config not persisted: %+v", got.Player)
	}
	time.Sleep(100 * time.Millisecond)
	again, err := Load(path)
	if err != nil || again.Player.SeekStepSec != 25 {
		t.Fatalf("stale config overwrote latest: %+v %v", again, err)
	}

	// Force every write to fail and confirm rapid schedules produce one
	// debounced write rather than one write per Schedule call.
	blocked := filepath.Join(t.TempDir(), "as-directory")
	if err := os.Mkdir(blocked, 0700); err != nil {
		t.Fatal(err)
	}
	var failures atomic.Int32
	failing := NewConfigSaver(blocked, 40*time.Millisecond, func(error) { failures.Add(1) })
	for i := 0; i < 25; i++ {
		cfg := DefaultConfig()
		cfg.Player.SeekStepSec = i + 1
		failing.Schedule(cfg)
	}
	deadline := time.Now().Add(2 * time.Second)
	for failures.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	if n := failures.Load(); n != 1 {
		t.Fatalf("scheduled writes = %d, want 1", n)
	}
}

func TestConfigSaverFlushCloseAndClosedGuard(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.toml")
	saver := NewConfigSaver(path, time.Hour, nil)

	pending := DefaultConfig()
	pending.Player.SeekStepSec = 11
	saver.Schedule(pending)
	flushed := DefaultConfig()
	flushed.Player.SeekStepSec = 22
	if err := saver.Flush(flushed); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(path); err != nil || got.Player.SeekStepSec != 22 {
		t.Fatalf("flush did not persist latest immediately: %+v %v", got.Player, err)
	}

	scheduled := DefaultConfig()
	scheduled.Player.SeekStepSec = 33
	saver.Schedule(scheduled)
	closed := DefaultConfig()
	closed.Player.SeekStepSec = 44
	if err := saver.Close(closed); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(path); err != nil || got.Player.SeekStepSec != 44 {
		t.Fatalf("close did not persist latest immediately: %+v %v", got.Player, err)
	}
	if err := saver.Close(DefaultConfig()); err != nil {
		t.Fatalf("second close failed: %v", err)
	}
	if got, err := Load(path); err != nil || got.Player.SeekStepSec != 44 {
		t.Fatalf("second close rewrote config: %+v %v", got.Player, err)
	}

	// Schedules after Close never write.
	late := NewConfigSaver(path, 20*time.Millisecond, nil)
	first := DefaultConfig()
	first.Player.SeekStepSec = 55
	if err := late.Close(first); err != nil {
		t.Fatal(err)
	}
	second := DefaultConfig()
	second.Player.SeekStepSec = 66
	late.Schedule(second)
	time.Sleep(80 * time.Millisecond)
	if got, err := Load(path); err != nil || got.Player.SeekStepSec != 55 {
		t.Fatalf("schedule after close wrote config: %+v %v", got.Player, err)
	}

	empty := NewConfigSaver("", 0, nil)
	empty.Schedule(DefaultConfig())
	if err := empty.Flush(DefaultConfig()); err != nil {
		t.Fatal(err)
	}
	if err := empty.Close(DefaultConfig()); err != nil {
		t.Fatal(err)
	}
}
