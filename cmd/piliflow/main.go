//go:build !bootstrap

package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/app"
	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/bundle"
	"github.com/ZiyuZ/PiliFlow/internal/dev"
	"github.com/ZiyuZ/PiliFlow/internal/installer"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/player/mpv"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui/netimage"
)

type imageTransport struct {
	base    *http.Transport
	headers map[string]string
}

// MyGo netimage remembers os.UserCacheDir on first disk access and does
// not use PathCache. Prime it before starting the UI or any downloads.
func initImageCache(dir string) {
	key := "LOCALAPPDATA"
	if runtime.GOOS != "windows" {
		key = "XDG_CACHE_HOME"
	}
	old, set := os.LookupEnv(key)
	if err := os.Setenv(key, dir); err != nil {
		log.Fatal(err)
	}
	if set {
		defer os.Setenv(key, old)
	} else {
		defer os.Unsetenv(key)
	}
	netimage.Forget("") // An empty URL cannot be an actual cached image.
}

func newImageTransport(headers map[string]string) *imageTransport {
	base := http.DefaultTransport.(*http.Transport).Clone()
	base.Proxy = installer.ProxyFunc
	base.MaxIdleConns = 24
	base.MaxIdleConnsPerHost = 6
	base.MaxConnsPerHost = 6
	base.IdleConnTimeout = 60 * time.Second
	return &imageTransport{base: base, headers: headers}
}

func (t *imageTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !bili.IsAllowedMediaHost(req.URL.String()) {
		return nil, errors.New("不受支持的图片地址")
	}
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
		if err == nil && handled && opts.Portable {
			if opts.FirstRun {
				os.Exit(bundle.PortableExit)
			}
			// --no-launch still has to retire the running bootstrap on Windows.
			bundle.RemoveBackup(exe)
			return
		}
		if err == nil && handled {
			err = app.RunSetupMode(opts)
			if errors.Is(err, app.ErrPortable) {
				os.Exit(bundle.PortableExit)
			}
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
		bundle.RemoveBackup(exe)
		return
	}
	_ = os.Remove(exe + ".new")
	go bundle.RemoveBackup(exe)
	dir := filepath.Dir(exe)
	data, cache := filepath.Join(dir, "data"), filepath.Join(dir, "cache")
	logs := filepath.Join(data, "logs")
	mygo.App.SetPath(mygo.PathUserData, data)
	mygo.App.SetPath(mygo.PathLogs, logs)
	mygo.App.SetPath(mygo.PathCache, cache)
	if err := os.MkdirAll(logs, 0700); err != nil {
		log.Print(err)
	}
	initImageCache(cache)
	path := filepath.Join(data, "config.toml")
	sessionPath := filepath.Join(data, "session.json")
	cfg, path, configNotice := store.LoadForStartup(path, store.Load)
	initial, sessionPath, sessionNotice := store.LoadForStartup(sessionPath, store.LoadSession)
	scores, scoresPath, scoresNotice := store.LoadForStartup(filepath.Join(data, "bangumi-scores.json"), store.LoadBangumiScores)
	var finalWrites sync.WaitGroup
	engineNotice := ""
	enginePending, err := installer.ApplyPendingLibMPV(dir)
	if err != nil {
		log.Print(err)
		engineNotice = "播放引擎更新未完成"
		if enginePending {
			engineNotice += "，已保留下载，下次启动时自动重试"
		}
	}
	mpvPath, _ := mpv.FindLibrary()
	mygo.App.WhenReady(func() {
		mgr := tabs.NewManager()
		a := app.New(cfg, path, mgr, func() player.Backend {
			return player.NewNativePool(func(opts player.RenderOptions) (player.Backend, error) {
				return mpv.New(mpv.Config{RenderOptions: opts})
			})
		})
		startupPage := cfg.Navigation.StartupPage
		if slices.Contains(os.Args[1:], app.RestoreSessionArg) {
			startupPage = "restore"
		}
		flush := a.AttachLoadedSession(sessionPath, startupPage, initial, finalWrites.Go)
		cleanupDev := dev.WatchTokens("", mygo.RunOnMain)
		client := bili.NewClientWithTransport(installer.NewHTTPClient().Transport)
		netimage.SetClient(&http.Client{Transport: newImageTransport(client.StreamHeaders()), Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }})
		a.SetBili(client, mygo.RunOnMain)
		a.SetShutdownRunner(finalWrites.Go)
		a.AttachBangumiScores(scoresPath, scores)
		a.SetMPVPath(exe, mpvPath, enginePending)
		a.SetStartupNotices(configNotice, sessionNotice, scoresNotice, engineNotice)
		a.SetOnClose(func() { cleanupDev(); flush() })
		a.Run()
	})
	err = mygo.App.Run()
	finalWrites.Wait()
	if err != nil {
		log.Fatal(err)
	}
}
