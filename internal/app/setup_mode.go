package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/installer"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/ZiyuZ/PiliFlow/internal/version"
	"github.com/ZiyuZ/PiliFlow/resources"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type SetupOptions struct {
	ExePath, Dir, LocalLibMPVPath, Version       string
	Uninstall, Quiet, NoDesktop, NoLaunch, Purge bool
}

func ParseSetupMode(args []string, exePath string) (SetupOptions, bool, error) {
	name := strings.ToLower(filepath.Base(exePath))
	install := name == "setup.exe" || strings.HasSuffix(name, "-setup.exe")
	uninstall := name == "uninstall.exe"
	o := SetupOptions{ExePath: exePath}
	f := flag.NewFlagSet("PiliFlow", flag.ContinueOnError)
	var explicitInstall, explicitUninstall bool
	f.BoolVar(&explicitInstall, "install", false, "安装 PiliFlow")
	f.BoolVar(&explicitInstall, "setup", false, "安装 PiliFlow")
	f.BoolVar(&explicitUninstall, "uninstall", false, "卸载 PiliFlow")
	f.BoolVar(&o.Purge, "purge", false, "卸载时删除个人数据")
	f.BoolVar(&o.Quiet, "quiet", false, "静默运行")
	f.BoolVar(&o.Quiet, "silent", false, "静默运行")
	f.StringVar(&o.Dir, "dir", "", "安装目录")
	f.StringVar(&o.LocalLibMPVPath, "libmpv", "", "本地 libmpv-2.dll")
	f.BoolVar(&o.NoDesktop, "no-desktop", false, "不创建桌面快捷方式")
	f.BoolVar(&o.NoLaunch, "no-launch", false, "安装后不启动")
	if !install && !uninstall {
		found := false
		for _, arg := range args {
			if arg == "--" {
				break
			}
			key, _, _ := strings.Cut(arg, "=")
			if strings.HasPrefix(key, "-") && f.Lookup(strings.TrimLeft(key, "-")) != nil {
				found = true
				break
			}
		}
		if !found {
			return SetupOptions{}, false, nil
		}
	}
	if err := f.Parse(args); err != nil {
		return o, true, err
	}
	if f.NArg() != 0 {
		return o, true, fmt.Errorf("未知参数 %q", f.Arg(0))
	}
	if o.Dir != "" {
		var err error
		o.Dir, err = filepath.Abs(o.Dir)
		if err != nil {
			return o, true, err
		}
	}
	if explicitInstall && explicitUninstall {
		return o, true, errors.New("不能同时安装和卸载")
	}
	if !install && !uninstall && !explicitInstall && !explicitUninstall {
		return o, true, errors.New("请指定 --install 或 --uninstall")
	}
	o.Uninstall = explicitUninstall || uninstall && !explicitInstall
	o.Version = version.Current().Version
	return o, true, nil
}

func (o SetupOptions) deferDelete() bool {
	rel, err := filepath.Rel(o.Dir, o.ExePath)
	return o.Uninstall && !o.Quiet && err == nil && rel != "." && filepath.IsLocal(rel)
}

func (o SetupOptions) run(ctx context.Context, report func(installer.Progress)) error {
	if o.Uninstall {
		return installer.Uninstall(ctx, installer.UninstallOptions{
			SelfExePath: o.ExePath, DeferSelfDelete: o.deferDelete(),
			InstallDir: o.Dir, RemoveUserData: o.Purge,
		}, report)
	}
	return installer.Install(ctx, installer.InstallOptions{
		ExePath: o.ExePath, InstallDir: o.Dir, Version: o.Version,
		LicenseText: resources.MITLicenseText, CreateDesktopShortcut: !o.NoDesktop,
		LocalLibMPVPath: o.LocalLibMPVPath,
	}, report)
}

func (o SetupOptions) launch() error {
	return installer.LaunchDetached(filepath.Join(o.Dir, "PiliFlow.exe"))
}

func RunSetupMode(o SetupOptions) error {
	exe := o.ExePath
	if o.Version == "" {
		o.Version = version.Current().Version
	}
	meta, installed := installer.ReadInstalledInfo()
	if o.Dir == "" {
		name := filepath.Base(exe)
		fromInstall := strings.EqualFold(name, "uninstall.exe") ||
			strings.EqualFold(name, "PiliFlow.exe") && (!installed || strings.EqualFold(meta.Dir, filepath.Dir(exe)))
		switch {
		case o.Uninstall && fromInstall:
			o.Dir = filepath.Dir(exe)
		case installed && meta.Dir != "":
			o.Dir = meta.Dir
		default:
			o.Dir = installer.DefaultInstallDir()
		}
	}
	if o.Quiet {
		last := ""
		err := o.run(context.Background(), func(p installer.Progress) {
			if p.Stage != last {
				fmt.Println(p.Detail)
				last = p.Stage
			}
		})
		if err == nil && !o.Uninstall && !o.NoLaunch {
			return o.launch()
		}
		return err
	}
	a := newSetup(o, meta)
	mygo.App.WhenReady(func() {
		title := "PiliFlow 安装程序"
		width, height := 460, 344
		if o.Uninstall {
			title = "卸载 PiliFlow"
			width, height = 440, 292
		}
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title: title, Width: width, Height: height, DisableResize: true, DisableMaximize: true,
			TitleBarStyle: mygo.TitleBarHidden, HideWindowButtons: true, Content: ui.View(a.view),
		})
		a.win.Center()
		_ = a.win.SetIcon(resources.IconPNG)
		a.win.OnClose(func(e *mygo.CloseEvent) {
			if a.cancel != nil {
				e.PreventDefault()
				a.closing = true
				a.cancel()
			}
		})
	})
	err := mygo.App.Run()
	if a.uninstalled && o.deferDelete() {
		return errors.Join(err, installer.ScheduleSelfDelete(o.ExePath, o.Dir))
	}
	return err
}

type setup struct {
	opts                 SetupOptions
	meta                 installer.InstallMeta
	win                  *mygo.Window
	local                *ui.Signal[string]
	dir, phase           *ui.Signal[string]
	desktop, purge       *ui.Signal[bool]
	progress             *ui.Signal[installer.Progress]
	failure              string
	cancel               context.CancelFunc
	closing, uninstalled bool
}

func newSetup(o SetupOptions, meta installer.InstallMeta) *setup {
	return &setup{
		opts: o, meta: meta, dir: ui.NewSignal(o.Dir), phase: ui.NewSignal("idle"),
		desktop: ui.NewSignal(!o.NoDesktop), local: ui.NewSignal(o.LocalLibMPVPath),
		purge:    ui.NewSignal(o.Purge),
		progress: ui.NewSignal(installer.Progress{}),
	}
}

func (a *setup) close() {
	if a.win != nil {
		a.win.Close()
	}
}

func (a *setup) start() {
	if a.cancel != nil {
		return
	}
	o := a.opts
	dir, err := filepath.Abs(strings.TrimSpace(a.dir.Peek()))
	if err != nil {
		a.failure = err.Error()
		a.phase.Set("error")
		return
	}
	o.Dir = dir
	a.dir.Set(dir)
	o.LocalLibMPVPath = a.local.Peek()
	o.NoDesktop = !a.desktop.Peek()
	o.Purge = a.purge.Peek()
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.progress.Set(installer.Progress{})
	a.phase.Set("busy")

	go func() {
		defer cancel()
		err := o.run(ctx, func(p installer.Progress) { mygo.RunOnMain(func() { a.progress.Set(p) }) })
		mygo.RunOnMain(func() {
			a.cancel = nil
			a.uninstalled = o.Uninstall && err == nil
			switch {
			case a.closing:
				a.close()
			case errors.Is(err, context.Canceled):
				a.phase.Set("idle")
			case err != nil:
				a.failure = err.Error()
				a.phase.Set("error")
			default:
				a.phase.Set("done")
			}
		})
	}()
}

func (a *setup) launch() {
	if err := (SetupOptions{Dir: a.dir.Peek()}).launch(); err != nil {
		a.failure = err.Error()
		a.phase.Set("launchError")
		return
	}
	a.phase.Set("launch")
	time.AfterFunc(500*time.Millisecond, func() { mygo.RunOnMain(a.close) })
}

func (a *setup) browse(local bool) {
	opts := mygo.OpenDialogOptions{Parent: a.win, Title: "选择安装目录", DefaultPath: a.dir.Peek(), Directory: true, CreateDirectories: true}
	if local {
		opts = mpvPicker(a.win)
	}
	paths, err := mygo.Dialog.Open(opts)
	if err != nil {
		ui.Current().Toast(err.Error())
		return
	}
	if len(paths) == 0 {
		return
	}
	if local {
		a.local.Set(paths[0])
		if a.phase.Peek() == "error" {
			a.start()
		}
	} else {
		a.dir.Set(paths[0])
	}
}

func (a *setup) status() string {
	p := a.progress.Get()
	if a.opts.Uninstall {
		if p.Stage == installer.StageRemoveFiles || p.Detail == "" {
			return "正在卸载 PiliFlow…"
		}
		return p.Detail + "…"
	}
	switch p.Stage {
	case installer.StageLibMPV:
		if a.local.Get() != "" {
			return "正在安装本地播放引擎…"
		}
		if p.Total > 0 {
			return fmt.Sprintf("正在下载播放引擎 libmpv (%.1f / %.1f MB)…", float64(p.Done)/(1<<20), float64(p.Total)/(1<<20))
		}
		return "正在下载播放引擎 libmpv…"
	default:
		if p.Detail != "" {
			return p.Detail + "…"
		}
		return "正在安装 PiliFlow…"
	}
}

func (a *setup) view() {
	icon := aboutIcon()
	p := theme.Light
	ui.Themed(ui.LightTheme()).Style(s.Size(s.Fill), s.Background(p.Surface), s.Padding(4, 24, 20), s.Gap(12)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(30)).Children(func() {
			ui.Spacer().DragWindow().Style(s.Height(s.Fill))
			w.IconButton(w.Minus, "最小化", func() { a.win.Minimize() })
			w.IconButton(w.X, "关闭窗口", a.close, s.Hover(s.Background(theme.Light.Danger), s.TextColor(p.Surface)))
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(14), s.Align(s.Center)).Children(func() {
			size := float32(54)
			sub := "原生多标签哔哩哔哩桌面客户端"
			if a.opts.Uninstall {
				size = 48
				sub = "移除 PiliFlow 程序文件、快捷方式和卸载项"
			}
			if icon != nil {
				ui.Image(icon).Style(s.Size(size), s.Shrink(0))
			}
			ui.Column().Style(s.Grow(1), s.Width(0), s.Gap(4)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
					ui.Text(func() string {
						if a.opts.Uninstall {
							return "卸载 PiliFlow"
						}
						if a.isUpdate(a.dir.Get()) {
							return "更新 PiliFlow"
						}
						return "安装 PiliFlow"
					}).Style(s.FontSize(22), s.FontWeight(700))
					if !a.opts.Uninstall {
						pill("v"+version.Normalize(a.opts.Version), p)
					}
				})
				ui.Text(sub).Tooltip(sub).Style(s.TextColor(theme.Light.TextSecondary), s.FontSize(13), s.Width(s.Fill), s.MaxLines(2))
			})
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.Hairline))
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Gap(10)).Children(func() {
			ui.DynamicOn(a.phase.Get, a.body)
		})
	})
}

func (a *setup) body(phase string) {
	p := theme.Light
	switch phase {
	case "idle":
		if !a.opts.Uninstall {
			a.installOptions()
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Padding(10, 12), s.Gap(3), s.Radius(theme.RadiusMD), s.Background(p.Bg), s.BorderWidth(1), s.BorderColor(p.Hairline)).Children(func() {
			ui.Text("安装位置").Style(theme.Micro, s.TextColor(p.TextMuted))
			ui.Text(a.dir.Get).Tooltip(a.dir.Peek()).Style(theme.Caption, s.TextColor(p.TextSecondary), s.Width(s.Fill), s.MaxLines(1))
		})
		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			ui.Checkbox(a.purge, "同时删除本地配置、缓存与浏览记录")
			ui.Text("不勾选将保留账号登录与个人设置").Style(theme.Caption, s.TextColor(p.TextMuted))
		})
		ui.Spacer()
		ui.Row().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
			ui.Button("取消").OnClick(a.close).Style(s.Height(38), s.Grow(1))
			ui.PrimaryButton("确认卸载").OnClick(a.start).Style(s.Height(38), s.Grow(1), s.Background(p.Danger), s.Hover(s.Background(s.Hex("#ac2535"))))
		})
	case "busy":
		ui.Text(a.status).Style(theme.Body, s.TextColor(p.Text))
		ui.ProgressBar(func() float64 {
			pr := a.progress.Get()
			if pr.Total <= 0 {
				return -1
			}
			return float64(pr.Done) / float64(pr.Total)
		}).Style(s.Width(s.Fill))
		ui.Spacer()
		ui.Button("取消").OnClick(func() {
			if a.cancel != nil {
				a.cancel()
			}
		}).Style(s.AlignSelf(s.End))
	case "error", "launchError":
		ui.Text(a.failure).Tooltip(a.failure).Style(theme.Caption, s.TextColor(p.Danger), s.Width(s.Fill), s.MaxLines(4))
		ui.Spacer()
		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Button("关闭").OnClick(a.close)
			ui.Spacer()
			if phase == "launchError" {
				ui.PrimaryButton("重试").OnClick(a.launch)
				return
			}
			if a.progress.Peek().Stage == installer.StageLibMPV {
				ui.Button("选择本地 libmpv-2.dll").OnClick(func() { a.browse(true) })
			}
			ui.PrimaryButton("重试").OnClick(a.start)
		})
	case "launch":
		ui.Text("安装完成，正在启动 PiliFlow…").Style(theme.Body, s.TextColor(p.TextSecondary))
	case "done":
		if a.opts.Uninstall {
			ui.Text("PiliFlow 已从本机移除").Style(theme.Body, s.TextColor(p.Text))
			ui.Text("如有残留窗口，关闭本窗口后会自动清理剩余文件").Style(theme.Caption, s.TextColor(p.TextMuted))
		} else {
			ui.Text("PiliFlow 已安装就绪").Style(theme.Body, s.TextColor(p.Text))
			ui.Text(a.dir.Get).Style(theme.Caption, s.TextColor(p.TextMuted), s.Width(s.Fill), s.MaxLines(1))
		}
		ui.Spacer()
		ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			ui.Spacer()
			closeLabel := "关闭"
			if a.opts.Uninstall {
				closeLabel = "完成"
			}
			ui.Button(closeLabel).OnClick(a.close)
			if !a.opts.Uninstall {
				ui.PrimaryButton("立即启动").OnClick(a.launch)
			}
		})
	}
}

func (a *setup) isUpdate(dir string) bool {
	return a.meta.Dir != "" && strings.EqualFold(filepath.Clean(dir), filepath.Clean(a.meta.Dir))
}

func (a *setup) installOptions() {
	p := theme.Light
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.TextInput(a.dir).Label("安装目录").Style(s.Width(0), s.Grow(1))
		ui.Button("浏览…").OnClick(func() { a.browse(false) })
	})
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text(func() string {
			dir, local := a.dir.Get(), a.local.Get()
			switch {
			case installer.HasLibMPV(dir):
				return "目标目录已有播放引擎，无需重复下载"
			case local != "":
				return "将使用本地播放引擎：" + filepath.Base(local)
			default:
				return "首次安装将自动下载播放引擎（约 10 MB），后续更新无需重复下载"
			}
		}).Style(theme.Caption, s.TextColor(p.TextSecondary), s.Width(0), s.Grow(1), s.MaxLines(2))
		ui.Button("本地 DLL…").Label("选择本地 libmpv-2.dll").Tooltip("选择本地 libmpv-2.dll").OnClick(func() { a.browse(true) })
	})
	ui.Checkbox(a.desktop, "创建桌面快捷方式")
	ui.Spacer()
	ui.DynamicOn(a.dir.Get, func(dir string) {
		label := "立即安装"
		if a.isUpdate(dir) {
			label = "立即更新"
		}
		ui.PrimaryButton(label).Style(s.Width(s.Fill), s.Height(40), s.Radius(10), s.FontWeight(600)).Disabled(strings.TrimSpace(dir) == "").OnClick(a.start)
	})
}
