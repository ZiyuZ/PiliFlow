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

func TestStartupConfigRecoveryAndValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	put := func(data string) {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("[broken")
	c, p, msg := LoadForStartup(path, Load)
	if p != path || msg == "" || c.Appearance.Theme != "system" {
		t.Fatal(p, msg)
	}
	if err := Save(p, c); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path + ".bak"); err != nil || string(data) != "[broken" {
		t.Fatal(err, string(data))
	}
	put("[appearance]\ntheme='invalid'\n[player]\nvolume=nan\ndrawer_mode='bad'\nadaptive_fallback='bad'")
	c, err := Load(path)
	if err != nil || c.Appearance.Theme != "system" || c.Player.DrawerMode != "adaptive" || c.Player.AdaptiveFallback != "squeeze" || c.Player.Volume != 0.8 {
		t.Fatal(err, c.Player)
	}
}

func TestSaverOwnsSnapshotAndIgnoresOldCheckpoint(t *testing.T) {
	c := DefaultConfig()
	path := filepath.Join(t.TempDir(), "config.toml")
	s := NewConfigSaver(path, time.Hour, nil)
	old := s.PrepareFlush(c)
	c.Filter.BlockedKeywords = []string{"before"}
	write := s.PrepareFlush(c)
	c.Filter.BlockedKeywords[0] = "after"
	c.Shortcuts["mute"] = "changed"
	c.Player.PlaybackRates[0] = 9
	if err := write(); err != nil {
		t.Fatal(err)
	}
	if err := old(); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || !reflect.DeepEqual(got.Filter.BlockedKeywords, []string{"before"}) || got.Shortcuts["mute"] == "changed" || got.Player.PlaybackRates[0] == 9 {
		t.Fatal("stale checkpoint or shared snapshot", err)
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
	if err := saver.PrepareFlush(flushed)(); err != nil {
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
	if err := empty.PrepareFlush(DefaultConfig())(); err != nil {
		t.Fatal(err)
	}
	if err := empty.Close(DefaultConfig()); err != nil {
		t.Fatal(err)
	}
}
