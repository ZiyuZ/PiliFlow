package store

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestConfigDefaultsAndAtomicReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.toml")
	cfg, err := Load(path)
	if err != nil || !reflect.DeepEqual(cfg, DefaultConfig()) {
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

func TestStartupConfigRecoveryAndValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	put := func(data string) {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	defaults := DefaultConfig()
	put("[broken")
	c, p, msg := LoadForStartup(path, Load)
	if p != path || msg == "" || c.Appearance.Theme != defaults.Appearance.Theme {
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
	if err != nil || c.Appearance.Theme != defaults.Appearance.Theme || c.Player.DrawerMode != defaults.Player.DrawerMode || c.Player.AdaptiveFallback != defaults.Player.AdaptiveFallback || c.Player.Volume != defaults.Player.Volume {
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

func TestConfigSaverClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.toml")
	saver := NewConfigSaver(path, time.Hour, nil)
	cfg := DefaultConfig()
	saver.Schedule(cfg)
	cfg.Player.SeekStepSec = 22
	if err := saver.Close(cfg); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(path); err != nil || got.Player.SeekStepSec != cfg.Player.SeekStepSec {
		t.Fatal("lost final change on close", err)
	}
}
