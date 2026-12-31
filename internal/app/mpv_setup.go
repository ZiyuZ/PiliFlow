package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"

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
	if m.restartNeeded.Get() {
		return false
	}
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

func (a *App) SetMPVPath(exe, path string, pending bool) {
	if runtime.GOOS != "windows" {
		return
	}
	if exe != "" {
		m := newMPVSetup(filepath.Dir(exe), installer.DefaultMPVSource())
		m.restartNeeded.Set(pending)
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

const engineReady = "新版播放引擎已就绪，下次启动 PiliFlow 时生效"

func (a *App) openMPVManager() {
	if m := a.mpvSetup; m != nil {
		m.open.Set(true)
	}
}

func (a *App) installMPV(local string) {
	m := a.mpvSetup
	if m == nil || m.busy.Peek() || m.restartNeeded.Peek() || a.restarting() {
		return
	}
	missing := m.missing.Peek()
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
		pending, err := installer.PrepareLibMPV(ctx, dir, local, source, func(done, total int64) {
			a.post(func() {
				if ctx.Err() == nil && a.mpvSetup == m && m.busy.Peek() {
					m.progress.Set(installer.Progress{Done: done, Total: total})
				}
			})
		})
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
				a.captureFailure("engine_install", err)
				m.failure.Set(err.Error())
				m.open.Set(true)
				return
			}
			if pending {
				m.restartNeeded.Set(true)
				if !m.open.Peek() {
					a.toast(engineReady)
				}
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

func (m *mpvSetup) progressText() string {
	v := m.progress.Get()
	if v.Total <= 0 {
		return "正在准备播放引擎…"
	}
	return fmt.Sprintf("正在下载播放引擎（%.1f / %.1f MB）", float64(v.Done)/(1<<20), float64(v.Total)/(1<<20))
}

func (a *App) mpvSetupDialog(p theme.Palette) {
	m := a.mpvSetup
	if m == nil {
		return
	}
	w.DialogFrame(p, m.open, "播放引擎", 462, 16, func(panel ui.Element, p theme.Palette) {
		panel.Style(s.Padding(24), s.MaxHeight(s.Percent(92)))
		ui.ScrollView().Style(s.Width(s.Fill), s.MinHeight(0), s.Padding(0, 12, 0, 0), s.Gap(16)).Children(func() {
			if m.missing.Peek() {
				ui.Text("需要播放引擎（libmpv）").Style(theme.SectionTitle)
				ui.Text("首次播放需要安装 libmpv。可以自动下载（约 10 MB），也可以选择本机已有的 libmpv-2.dll 文件。").Style(theme.Body, s.Width(s.Fill), s.TextColor(p.TextSecondary))
			} else {
				ui.Text("管理播放引擎（libmpv）").Style(theme.SectionTitle)
				ui.Text(m.installedPath.Get).Style(theme.Body, s.Width(s.Fill), s.TextColor(p.TextSecondary))
			}
			ui.Dynamic(func() {
				if m.restartNeeded.Get() {
					ui.Text(engineReady).Style(theme.Body, s.Width(s.Fill))
					a.restartButton()
					return
				}
				if m.busy.Get() {
					ui.Text(m.progressText).Style(theme.Body, theme.Tabular)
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
				ui.Show(func() bool { return m.failure.Get() != "" }, func() { ui.Text(m.failure.Get).Style(s.Width(s.Fill), s.TextColor(p.Danger)) })
				ui.PrimaryButton(func() string {
					if m.hasUpdate() {
						return "更新至 " + m.update.Get().latest.String()
					}
					if m.missing.Get() {
						return "自动下载（推荐）"
					}
					return "重新下载"
				}).Style(s.Width(s.Fill), s.Height(38)).OnClick(func() { a.installMPV("") })
				ui.Button("选择本地 libmpv-2.dll").Style(s.Width(s.Fill)).OnClick(func() {
					paths, err := mygo.Dialog.Open(mpvPicker(a.win))
					if err != nil {
						m.failure.Set(err.Error())
					} else if len(paths) > 0 {
						a.installMPV(paths[0])
					}
				})
			})
		})
		ui.Button(func() string {
			if m.busy.Get() {
				return "在后台继续"
			}
			if m.restartNeeded.Get() {
				return "稍后重启"
			}
			return "关闭"
		}).Style(s.NoShrink(true), s.AlignSelf(s.Center)).OnClick(func() { m.open.Set(false) })
	})
}
