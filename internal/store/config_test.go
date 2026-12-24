package store

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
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
