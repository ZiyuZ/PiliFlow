package main

import (
	"log"
	"os"
	"path/filepath"

	"github.com/ZiyuZ/PiliFlow/internal/app"
	"github.com/ZiyuZ/PiliFlow/internal/dev"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/player/mpv"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo"
)

func main() {
	cfg := store.DefaultConfig()
	cfg.Appearance.Theme = "light"
	var path string
	if dir, err := os.UserConfigDir(); err == nil {
		path = filepath.Join(dir, "PiliFlow", "config.toml")
		if _, err := os.Stat(path); err == nil {
			if saved, err := store.Load(path); err == nil {
				cfg = saved
			} else {
				log.Print(err)
				path = ""
			}
		}
	}
	mygo.App.WhenReady(func() {
		mgr := tabs.NewManager()
		cleanupDev := dev.Attach(mgr, dev.Options{Dispatch: mygo.RunOnMain})
		hwdec := cfg.Player.HardwareDecode
		if hwdec == "" || hwdec == "auto" {
			hwdec = "d3d11va,auto"
		}
		a := app.New(cfg, path, mgr, func() player.Backend {
			return player.NewHybridBackend(player.NewMockBackend(), func() (player.Backend, error) {
				return mpv.New(mpv.Config{HWDec: hwdec})
			})
		})
		a.SetOnClose(cleanupDev)
		a.Run()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
