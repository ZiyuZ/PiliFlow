package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"

	"github.com/ZiyuZ/PiliFlow/internal/installer"
	"github.com/ZiyuZ/PiliFlow/internal/player/mpv"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/ZiyuZ/PiliFlow/internal/updater"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type mpvSetup struct {
	dir                    string
	source                 installer.MPVSource
	missing, open, busy    *ui.Signal[bool]
	failure, installedPath *ui.Signal[string]
	restartNeeded          *ui.Signal[bool]
	progress               *ui.Signal[installer.Progress]
	installed              *ui.Signal[updater.MPVBuild]
	versionRequest         uint64
	cancelDownload         context.CancelFunc
	update                 *ui.Signal[engineUpdate]
}

type engineUpdate struct {
	latest           updater.MPVBuild
	checking, failed bool
}

func newMPVSetup(dir string, src installer.MPVSource) *mpvSetup {
	return &mpvSetup{
		installed: ui.NewSignal(updater.MPVBuild{}), update: ui.NewSignal(engineUpdate{}),
		dir: dir, source: src, installedPath: ui.NewSignal(""),
		restartNeeded: ui.NewSignal(false), missing: ui.NewSignal(true),
		open: ui.NewSignal(false), busy: ui.NewSignal(false),
		failure: ui.NewSignal(""), progress: ui.NewSignal(installer.Progress{}),
	}
}

func (a *App) readEngineVersion() {
	m := a.mpvSetup
	if m == nil || m.missing.Peek() {
		return
	}
	m.versionRequest++
	path, ctx, request := m.installedPath.Peek(), a.lifetime, m.versionRequest
	go func() {
		build := updater.InstalledMPVBuild(path, mpv.FileVersion(path))
		a.post(func() {
			if ctx.Err() == nil && a.mpvSetup == m && m.versionRequest == request {
				m.installed.Set(build)
			}
		})
	}()
}

func (m *mpvSetup) hasUpdate() bool {
	latest, local := m.update.Get().latest, m.installed.Get()
	if latest.Version == "" || local.Version == "" {
		return false
	}
	// The original slim package predates revision metadata.
	if local.Revision == 0 {
		local.Revision = 1
	}
	return latest.NewerThan(local)
}

func (m *mpvSetup) downloadBuild() updater.MPVBuild {
	if m.installed.Get().Version == "" || m.hasUpdate() {
		return m.update.Get().latest
	}
	return m.installed.Get()
}

func (a *App) SetMPVPath(exe, path string) {
	if runtime.GOOS != "windows" {
		return
	}
	if exe != "" {
		m := newMPVSetup(filepath.Dir(exe), installer.DefaultMPVSource())
		if path != "" {
			m.installedPath.Set(path)
			m.missing.Set(false)
		}
		a.mpvSetup = m
	}
}

func mpvPicker(win *mygo.Window) mygo.OpenDialogOptions {
	return mygo.OpenDialogOptions{Parent: win, Title: "选择本地 libmpv-2.dll", Filters: []mygo.FileFilter{{Name: "Windows DLL", Extensions: []string{"dll"}}}}
}

const mpvLocked = "播放引擎正在使用中。请重启 PiliFlow，在播放视频前进入「设置 → 关于」检查并更新引擎。"

func (a *App) openMPVManager() {
	if m := a.mpvSetup; m != nil {
		m.restartNeeded.Set(!m.missing.Peek() && a.ctrl.Diag.Peek().BackendName == "libmpv")
		m.open.Set(true)
	}
}

func (a *App) installMPV(local string) {
	m := a.mpvSetup
	if m == nil || m.busy.Peek() {
		return
	}
	missing := m.missing.Peek()
	if !missing && a.ctrl.Diag.Peek().BackendName == "libmpv" {
		m.restartNeeded.Set(true)
		m.open.Set(true)
		return
	}
	m.restartNeeded.Set(false)
	m.failure.Set("")
	m.progress.Set(installer.Progress{})
	ctx, dir, source := a.lifetime, m.dir, m.source
	if local == "" {
		ctx, m.cancelDownload = context.WithCancel(ctx)
	}
	m.busy.Set(true)
	if build := m.downloadBuild(); build.Revision > 0 {
		source = build.Source()
	}
	go func() {
		var err error
		if local != "" {
			err = installer.InstallLocalLibMPV(local, dir)
		} else {
			err = installer.DownloadLibMPV(ctx, dir, source, func(done, total int64) {
				a.post(func() {
					if ctx.Err() == nil && a.mpvSetup == m && m.busy.Peek() {
						m.progress.Set(installer.Progress{Done: done, Total: total})
					}
				})
			})
		}
		a.post(func() {
			if a.lifetime.Err() != nil || a.mpvSetup != m {
				return
			}
			cancelled := ctx.Err() != nil
			if m.cancelDownload != nil {
				m.cancelDownload()
				m.cancelDownload = nil
			}
			m.busy.Set(false)
			if err != nil && (cancelled || errors.Is(err, context.Canceled)) {
				return
			}
			if err != nil {
				if !missing && (a.ctrl.Diag.Peek().BackendName == "libmpv" || errors.Is(err, os.ErrPermission) || runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(32))) {
					m.restartNeeded.Set(true)
				} else {
					m.failure.Set(err.Error())
				}
				m.open.Set(true)
				return
			}
			m.open.Set(false)
			m.installedPath.Set(filepath.Join(m.dir, "libmpv-2.dll"))
			m.missing.Set(false)
			m.installed.Set(updater.MPVBuild{})
			a.readEngineVersion()
			if !missing {
				a.toast("播放引擎已更新")
				return
			}
			a.toast("播放引擎已就绪")
			if t, ok := a.tabs.ActiveTab(); ok && t.Kind == tabs.KindVideo {
				a.activate(t.ID)
			}
		})
	}()
}

func (a *App) mpvSetupDialog(p theme.Palette) {
	m := a.mpvSetup
	if m == nil {
		return
	}
	w.DialogFrame(p, m.open, "播放引擎", 462, 16, func(panel ui.Element, p theme.Palette) {
		panel.Style(s.Padding(24))
		if m.missing.Peek() {
			ui.Text("需要播放引擎（libmpv）").Style(theme.SectionTitle)
			ui.Text("PiliFlow 使用开源 LGPL 播放引擎 libmpv 进行硬件解码播放（约 10 MB，仅首次需要下载，后续更新无需重复下载）。").Style(theme.Body, s.Width(s.Fill), s.TextColor(p.TextSecondary))
		} else {
			ui.Text("管理播放引擎（libmpv）").Style(theme.SectionTitle)
			ui.Text(m.installedPath.Get).Style(theme.Body, s.Width(s.Fill), s.TextColor(p.TextSecondary))
		}
		ui.DynamicOn(m.busy.Get, func(busy bool) {
			if busy {
				ui.Text(func() string {
					v := m.progress.Get()
					if v.Total <= 0 {
						return "正在准备播放引擎…"
					}
					return fmt.Sprintf("正在下载 libmpv (%.1f / %.1f MB)…", float64(v.Done)/(1<<20), float64(v.Total)/(1<<20))
				}).Style(theme.Body, theme.Tabular)
				ui.ProgressBar(func() float64 {
					v := m.progress.Get()
					if v.Total <= 0 {
						return -1
					}
					return float64(v.Done) / float64(v.Total)
				}).Style(s.Width(s.Fill), s.TextColor(p.Accent))
				if cancel := m.cancelDownload; cancel != nil {
					ui.Button("取消下载").OnClick(cancel)
				}
				return
			}
			ui.Show(m.restartNeeded.Get, func() { ui.Text(mpvLocked).Style(theme.Body, s.Width(s.Fill), s.TextColor(p.Danger)) })
			ui.Show(func() bool { return m.failure.Get() != "" }, func() { ui.Text(m.failure.Get).Style(s.Width(s.Fill), s.MaxLines(4), s.TextColor(p.Danger)) })
			ui.PrimaryButton(func() string {
				if m.hasUpdate() {
					return "更新至 " + m.update.Get().latest.String()
				}
				if m.missing.Get() {
					return "自动下载（推荐）"
				}
				return "重新下载"
			}).Disabled(m.restartNeeded.Get).Style(s.Width(s.Fill), s.Height(38)).OnClick(func() { a.installMPV("") })
			ui.Button("选择本地 libmpv-2.dll").Disabled(m.restartNeeded.Get).Style(s.Width(s.Fill)).OnClick(func() {
				paths, err := mygo.Dialog.Open(mpvPicker(a.win))
				if err != nil {
					m.failure.Set(err.Error())
				} else if len(paths) > 0 {
					a.installMPV(paths[0])
				}
			})
		})
		ui.Button(func() string {
			if m.busy.Get() {
				return "后台继续"
			}
			if m.restartNeeded.Get() {
				return "知道了"
			}
			return "稍后再说"
		}).Style(s.AlignSelf(s.Center)).OnClick(func() { m.open.Set(false) })
	})
}
