package store

import (
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Appearance AppearanceConfig `toml:"appearance"`
	Navigation NavigationConfig `toml:"navigation"`
	Player     PlayerConfig     `toml:"player"`
}

type AppearanceConfig struct {
	Theme        string `toml:"theme"`
	ReduceMotion bool   `toml:"reduce_motion"`
}
type NavigationConfig struct {
	ClickOpensInBackground  bool `toml:"click_opens_in_background"`
	AutoHideTitleBarInVideo bool `toml:"auto_hide_title_bar_in_video"`
	AutoHideRailInVideo     bool `toml:"auto_hide_rail_in_video"`
}
type PlayerConfig struct {
	OverlayMaterial     string  `toml:"overlay_material"`
	AutoPlayNext        string  `toml:"auto_play_next"`
	DrawerMode          string  `toml:"drawer_mode"`
	AdaptiveFallback    string  `toml:"adaptive_fallback"`
	Volume              float64 `toml:"volume"`
	Muted               bool    `toml:"muted"`
	PlaybackRate        float64 `toml:"playback_rate"`
	HardwareDecode      string  `toml:"hardware_decode"`
	BackgroundAudioOnly bool    `toml:"background_audio_only"`
}

func DefaultConfig() Config {
	return Config{
		Appearance: AppearanceConfig{Theme: "system"},
		Navigation: NavigationConfig{ClickOpensInBackground: true},
		Player:     PlayerConfig{OverlayMaterial: "liquid", AutoPlayNext: "queue", DrawerMode: "adaptive", AdaptiveFallback: "squeeze", Volume: 0.8, PlaybackRate: 1, HardwareDecode: "auto", BackgroundAudioOnly: true},
	}
}

type ConfigStore struct{}

func (ConfigStore) Load(path string) (Config, error) {
	cfg := DefaultConfig()
	_, err := toml.DecodeFile(path, &cfg)
	if errors.Is(err, os.ErrNotExist) {
		return DefaultConfig(), nil
	}
	if err != nil {
		return DefaultConfig(), err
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
