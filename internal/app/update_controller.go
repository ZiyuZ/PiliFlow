package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/updater"
	"github.com/ZiyuZ/PiliFlow/internal/version"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type updateState struct {
	status                 string
	release                *updater.ReleaseInfo
	downloaded, total      int64
	targetPath, stagedPath string
	errText                string
	notWritable            bool
	cancel                 context.CancelFunc
}

type updateController struct {
	state    *ui.Signal[updateState]
	updater  *updater.Client
	relaunch func(args ...string)
	exePath  func() (string, error)
	startup  *time.Timer
	stopped  bool
	stageMu  sync.Mutex
}

// Share the connection pool, but keep endpoint and platform overrides local
// to each App. Build it before callers can replace http.DefaultTransport.
var defaultUpdateClient = updater.NewClient()

func newUpdateController() updateController {
	client := *defaultUpdateClient
	return updateController{
		state:    ui.NewSignalFunc(updateState{status: "idle"}, nil),
		updater:  &client,
		relaunch: mygo.App.Relaunch,
		exePath:  os.Executable,
	}
}

func (a *App) hasAvailableUpdate() bool {
	status := a.update.state.Get().status
	return status == "available" || status == "ready"
}

func (a *App) scheduleUpdateCheck() {
	if !a.cfg.Peek().Update.AutoCheck || version.Current().IsDev {
		return
	}
	a.update.startup = time.AfterFunc(4*time.Second, func() {
		a.post(func() {
			if !a.update.stopped && a.cfg.Peek().Update.AutoCheck && a.update.state.Peek().status == "idle" {
				a.checkUpdates(false)
			}
		})
	})
}

func (u *updateController) stop() {
	u.stopped = true
	if u.startup != nil {
		u.startup.Stop()
	}
	if cancel := u.state.Peek().cancel; cancel != nil {
		cancel()
	}
}

func (a *App) checkUpdates(manual bool) {
	u := &a.update
	status := u.state.Peek().status
	if u.stopped || status == "checking" || status == "downloading" || status == "ready" || status == "applying" {
		return
	}
	current, pre := version.Current().Version, a.cfg.Peek().Update.IncludePrerelease
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	u.state.Set(updateState{status: "checking", cancel: cancel})
	go func() {
		info, newer, err := u.updater.Check(ctx, current, pre)
		defer cancel()
		a.post(func() {
			if u.stopped {
				return
			}
			switch {
			case err != nil && !manual:
				u.state.Set(updateState{status: "idle"})
			case err != nil:
				u.state.Set(updateState{status: "error", errText: "检查更新失败，请检查网络后重试"})
			case newer:
				u.state.Set(updateState{status: "available", release: info})
			default:
				u.state.Set(updateState{status: "latest"})
				if manual {
					a.toast("当前已是最新版本")
				}
			}
		})
	}()
}

func (a *App) startUpdateDownload() {
	u := &a.update
	st := u.state.Peek()
	if u.stopped || st.status != "available" || st.release == nil {
		return
	}
	if version.Current().IsDev {
		a.toast("开发模式暂不支持原地替换，请通过正式发行版体验自动更新")
		return
	}
	if st.release.AssetURL == "" || st.release.ChecksumURL == "" {
		u.state.Set(updateState{status: "error", release: st.release, errText: "缺少适用的安装包或 SHA-256 校验文件，请前往发行页查看"})
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	st.status, st.cancel, st.total = "downloading", cancel, st.release.AssetSize
	u.state.Set(st)
	go func() {
		// Cancellation can arrive during ZIP extraction. Serialize writers to the same .new file.
		u.stageMu.Lock()
		defer u.stageMu.Unlock()
		if ctx.Err() != nil {
			return
		}
		target, err := u.exePath()
		if err == nil {
			target, err = filepath.EvalSymlinks(target)
		}
		var staged string
		if err == nil {
			// DownloadAndStage throttles progress at the source.
			staged, err = u.updater.DownloadAndStage(ctx, *st.release, target, func(p updater.Progress) {
				a.post(func() {
					if ctx.Err() == nil {
						next := u.state.Peek()
						next.downloaded, next.total = p.Downloaded, p.Total
						u.state.Set(next)
					}
				})
			})
		}
		a.post(func() {
			if ctx.Err() != nil {
				return
			}
			cancel()
			if err != nil {
				u.downloadError(st.release, err)
				return
			}
			u.state.Set(updateState{status: "ready", release: st.release, targetPath: target, stagedPath: staged})
			a.toast("新版本已就绪，点击重启以完成替换")
		})
	}()
}

func (u *updateController) downloadError(info *updater.ReleaseInfo, err error) {
	st := updateState{status: "error", release: info, errText: "下载或校验失败，请重试或前往发行页下载"}
	switch {
	case errors.Is(err, updater.ErrNotWritable):
		st.notWritable = true
		st.errText = "当前安装目录不可写，请手动下载更新"
	case errors.Is(err, updater.ErrChecksumMismatch):
		st.errText = updater.ErrChecksumMismatch.Error()
	}
	u.state.Set(st)
}

func (a *App) cancelUpdateDownload() {
	st := a.update.state.Peek()
	if st.status != "downloading" {
		return
	}
	st.cancel()
	a.update.state.Set(updateState{status: "available", release: st.release})
}

func (a *App) applyUpdateAndRelaunch() {
	st := a.update.state.Peek()
	if a.update.stopped || st.status != "ready" || st.stagedPath == "" {
		return
	}
	a.remember()
	saveConfig := a.cfgSaver.PrepareFlush(a.cfg.Peek())
	var saveSession func() error
	if a.prepareSessionWrite != nil {
		saveSession = a.prepareSessionWrite()
	}
	ctx, post := a.lifetime, a.post
	a.update.state.Set(updateState{status: "applying", release: st.release})
	a.finish(func() {
		err := saveConfig()
		if err == nil && saveSession != nil {
			err = saveSession()
		}
		if ctx.Err() != nil {
			return
		}
		saved := err == nil
		if saved {
			err = updater.ApplyInPlace(st.targetPath, st.stagedPath)
		}
		if ctx.Err() != nil {
			return
		}
		post(func() {
			if ctx.Err() != nil || a.update.stopped || a.update.state.Peek().status != "applying" {
				return
			}
			if !saved {
				a.update.state.Set(st)
				a.toast("保存配置或会话失败，请检查后重试")
				return
			}
			if err != nil {
				a.update.state.Set(updateState{status: "error", release: st.release, errText: "更新失败 · " + err.Error()})
				return
			}
			a.update.state.Set(updateState{status: "relaunching", release: st.release})
			a.update.stop()
			a.update.relaunch(RestoreSessionArg)
		})
	})
}
