package store

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestConfigDefaultsAndAtomicReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.toml")
	cfg, err := Load(path)
	if err != nil || cfg != DefaultConfig() || !cfg.Navigation.ClickOpensInBackground || cfg.Player.Volume != 0.8 || !cfg.Player.BackgroundAudioOnly {
		t.Fatalf("missing config: %+v %v", cfg, err)
	}
	if err := os.WriteFile(path, []byte("[navigation]\nclick_opens_in_background=false\n[player]\nvolume=0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	want := cfg
	want.Navigation.ClickOpensInBackground = false
	want.Player.Volume = 0
	cfg, err = Load(path)
	if err != nil || cfg != want {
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
	if err != nil || got != cfg {
		t.Fatalf("previous config lost: %+v %v", got, err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Fatalf("temporary file leaked: %v %v", entries, err)
	}
}
