package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bundle"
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
	return status == "available" || status == "ready" || a.mpvSetup != nil && (a.mpvSetup.restartNeeded.Get() || a.mpvSetup.hasUpdate())
}

func (a *App) scheduleUpdateCheck() {
	if version.Development || !a.cfg.Peek().Update.AutoCheck {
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
	a.checkVersions(manual, false)
}

func (a *App) checkVersions(manual, engineOnly bool) {
	if version.Development {
		return
	}
	u := &a.update
	status := u.state.Peek().status
	if u.stopped || a.restarting() || !engineOnly && (status == "checking" || status == "downloading" || status == "ready") {
		return
	}
	m := a.mpvSetup
	engine := (engineOnly || a.cfg.Peek().Update.CheckEngine) && m != nil && !m.update.Peek().checking && !m.busy.Peek() && !m.restartNeeded.Peek()
	if engineOnly && !engine {
		return
	}
	if engine {
		st := m.update.Peek()
		st.checking, st.failed = true, false
		m.update.Set(st)
	}
	current, pre := version.Current().Version, a.cfg.Peek().Update.IncludePrerelease
	ctx, cancel := context.WithTimeout(a.lifetime, 45*time.Second)
	if !engineOnly {
		u.state.Set(updateState{status: "checking", cancel: cancel})
	}
	go func() {
		defer cancel()
		var info *updater.ReleaseInfo
		var newer bool
		var latest updater.MPVBuild
		var err error
		if engine {
			info, newer, latest, err = u.updater.CheckBoth(ctx, current, pre)
		} else {
			info, newer, err = u.updater.Check(ctx, current, pre)
		}
		a.post(func() {
			if u.stopped {
				return
			}
			if manual && err != nil {
				a.captureFailure("update_check", err)
			}
			if engine && a.mpvSetup == m {
				if err != nil || latest.Version == "" {
					m.update.Set(engineUpdate{latest: m.update.Peek().latest, failed: manual})
				} else {
					m.update.Set(engineUpdate{latest: latest})
				}
			}
			if engineOnly {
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
					a.toast("PiliFlow 已是最新版本")
				}
			}
		})
	}()
}

func (a *App) startUpdateDownload() {
	u := &a.update
	st := u.state.Peek()
	if version.Development || u.stopped || st.status != "available" || st.release == nil {
		return
	}
	if st.release.AssetID <= 0 {
		u.state.Set(updateState{status: "error", release: st.release, errText: "请前往下载页面选择适合本机的版本"})
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	st.status, st.cancel, st.total = "downloading", cancel, st.release.AssetSize
	u.state.Set(st)
	go func() {
		// Cancellation can arrive during extraction. Serialize writers to the same .new file.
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
				a.captureFailure("update_download", err)
				u.downloadError(st.release, err)
				return
			}
			u.state.Set(updateState{status: "ready", release: st.release, targetPath: target, stagedPath: staged})
			a.toast("新版已就绪，重启 PiliFlow 即可完成更新")
		})
	}()
}

func (u *updateController) downloadError(info *updater.ReleaseInfo, err error) {
	st := updateState{status: "error", release: info, errText: "下载或解压失败，请重试或手动下载新版"}
	switch {
	case errors.Is(err, updater.ErrNotWritable):
		st.notWritable = true
		st.errText = "无法写入程序目录，请手动下载新版"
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

func (a *App) restarting() bool {
	status := a.update.state.Peek().status
	return status == "applying" || status == "relaunching"
}

func (a *App) restartBlocked() bool {
	switch a.update.state.Get().status {
	case "checking", "downloading", "applying", "relaunching":
		return true
	}
	return a.mpvSetup != nil && a.mpvSetup.busy.Get()
}

func (a *App) applyUpdateAndRelaunch() {
	st := a.update.state.Peek()
	if a.update.stopped || ui.Untrack(a.restartBlocked) {
		return
	}
	// Both updates share a single save and relaunch. The engine is picked
	// up at startup, after the previous process has released the DLL.
	applyApp := st.status == "ready" && st.stagedPath != ""
	if !applyApp && (a.mpvSetup == nil || !a.mpvSetup.restartNeeded.Peek()) {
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
		if saved && applyApp {
			err = bundle.ApplyInPlace(st.targetPath, st.stagedPath)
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
				a.toast("无法保存设置或标签页，请确认程序目录可写后重试")
				return
			}
			if err != nil {
				a.captureFailure("update_apply", err)
				a.update.state.Set(updateState{status: "error", release: st.release, errText: "更新失败 · " + err.Error()})
				return
			}
			a.update.state.Set(updateState{status: "relaunching", release: st.release})
			a.update.stop()
			a.update.relaunch(RestoreSessionArg)
		})
	})
}
