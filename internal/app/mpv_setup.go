package app

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/ZiyuZ/PiliFlow/internal/installer"
	"github.com/ZiyuZ/PiliFlow/internal/player/mpv"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type mpvSetup struct {
	dir                 string
	source              installer.MPVSource
	missing, open, busy *ui.Signal[bool]
	failure             *ui.Signal[string]
	progress            *ui.Signal[installer.Progress]
}

func newMPVSetup(dir string, src installer.MPVSource) *mpvSetup {
	return &mpvSetup{dir: dir, source: src, missing: ui.NewSignal(true), open: ui.NewSignal(false), busy: ui.NewSignal(false), failure: ui.NewSignal(""), progress: ui.NewSignal(installer.Progress{})}
}

func (a *App) checkMPV() {
	if runtime.GOOS != "windows" || a.bili == nil {
		return
	}
	if _, err := mpv.FindLibrary(); err == nil {
		return
	}
	if exe, err := os.Executable(); err == nil {
		a.mpvSetup = newMPVSetup(filepath.Dir(exe), installer.DefaultMPVSource())
	}
}

func (a *App) installMPV(local string) {
	m := a.mpvSetup
	if m.busy.Peek() || !m.missing.Peek() {
		return
	}
	m.failure.Set("")
	m.progress.Set(installer.Progress{})
	m.busy.Set(true)
	ctx := a.session
	go func() {
		var err error
		if local != "" {
			err = installer.InstallLocalLibMPV(local, m.dir)
		} else {
			err = installer.EnsureLibMPV(ctx, m.dir, m.source, func(done, total int64) {
				a.post(func() {
					if ctx.Err() == nil {
						m.progress.Set(installer.Progress{Done: done, Total: total})
					}
				})
			})
		}
		a.post(func() {
			if ctx.Err() != nil {
				return
			}
			m.busy.Set(false)
			if err != nil {
				m.failure.Set(err.Error())
				m.open.Set(true)
				return
			}
			m.open.Set(false)
			m.missing.Set(false)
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
	ui.Dialog(m.open, func(panel ui.Element) {
		panel.Style(s.Width(462), s.Gap(16), s.Padding(24), s.Radius(theme.RadiusLG), s.Background(p.Surface))
		ui.Text("需要播放引擎（libmpv）").Style(theme.SectionTitle)
		ui.Text("PiliFlow 使用开源 LGPL 播放引擎 libmpv 进行硬件解码播放（约 10 MB，仅首次需要下载，后续更新无需重复下载）。").Style(theme.Body, s.Width(s.Fill), s.TextColor(p.TextSecondary))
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
				return
			}
			ui.Show(func() bool { return m.failure.Get() != "" }, func() { ui.Text(m.failure.Get).Style(s.Width(s.Fill), s.MaxLines(4), s.TextColor(p.Danger)) })
			ui.PrimaryButton("自动下载（推荐）").Style(s.Width(s.Fill), s.Height(38)).OnClick(func() { a.installMPV("") })
			ui.Button("选择本地 libmpv-2.dll").Style(s.Width(s.Fill)).OnClick(func() {
				paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "选择本地 libmpv-2.dll", Filters: []mygo.FileFilter{{Name: "Windows DLL", Extensions: []string{"dll"}}}})
				if err != nil {
					m.failure.Set(err.Error())
				} else if len(paths) > 0 {
					a.installMPV(paths[0])
				}
			})
		})
		ui.Button("稍后再说").Style(s.AlignSelf(s.Center)).OnClick(func() { m.open.Set(false) })
	})
}
