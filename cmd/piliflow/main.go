package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/app"
	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/dev"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/player/mpv"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/updater"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui/netimage"
)

type imageTransport struct {
	base    *http.Transport
	headers map[string]string
}

func newImageTransport(headers map[string]string) *imageTransport {
	base := http.DefaultTransport.(*http.Transport).Clone()
	base.MaxIdleConns = 24
	base.MaxIdleConnsPerHost = 6
	base.MaxConnsPerHost = 6
	base.IdleConnTimeout = 60 * time.Second
	return &imageTransport{base: base, headers: headers}
}

func (t *imageTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	for key, value := range t.headers {
		r.Header.Set(key, value)
	}
	return t.base.RoundTrip(r)
}

func main() {
	exe, err := os.Executable()
	if err == nil {
		opts, handled, parseErr := app.ParseSetupMode(os.Args[1:], exe)
		err = parseErr
		if err == nil && handled {
			err = app.RunSetupMode(opts)
			if err == nil {
				return
			}
		}
	}
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	updater.CleanupOldBinary("")
	cfg := store.DefaultConfig()
	cfg.Appearance.Theme = "light"
	var path, sessionPath string
	if dir, err := os.UserConfigDir(); err == nil {
		path = filepath.Join(dir, "PiliFlow", "config.toml")
		sessionPath = filepath.Join(filepath.Dir(path), "session.json")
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
		opts := dev.Options{Dispatch: mygo.RunOnMain}
		// Release builds have a no-op dev package without session options.
		if d, ok := any(&opts).(interface{ DisableSession() }); ok {
			d.DisableSession()
		}
		quality := cfg.Player.RenderQuality
		if cfg.Appearance.LiteMode {
			quality = "lite"
		}
		hwdec := cfg.Player.HardwareDecode
		if hwdec == "" || hwdec == "auto" {
			hwdec = "d3d11va,auto"
		}
		keepAlive := cfg.Player.KeepAliveTabs
		if cfg.Appearance.LiteMode {
			keepAlive = 1
		}
		a := app.New(cfg, path, mgr, func() player.Backend {
			return player.NewPoolBackend(keepAlive, func() player.Backend {
				return player.NewHybridBackend(player.NewMockBackend(), func() (player.Backend, error) {
					return mpv.New(mpv.Config{HWDec: hwdec, RenderQuality: quality})
				})
			})
		})
		startupPage := cfg.Navigation.StartupPage
		if slices.Contains(os.Args[1:], app.RestoreSessionArg) {
			startupPage = "restore"
		}
		flush := a.AttachSessionPersistence(sessionPath, startupPage)
		cleanupDev := dev.Attach(mgr, opts)
		client := bili.NewClient()
		netimage.SetClient(&http.Client{Transport: newImageTransport(client.StreamHeaders()), Timeout: 15 * time.Second})
		a.SetBili(client, mygo.RunOnMain)
		a.SetOnClose(func() { cleanupDev(); flush() })
		a.Run()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
