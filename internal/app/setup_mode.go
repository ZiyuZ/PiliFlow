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

const (
	setupInstallW, setupInstallH     = 440, 440
	setupUninstallW, setupUninstallH = 440, 378
)

var ErrPortable = errors.New("选择便携运行")

type SetupOptions struct {
	FirstRun, Portable                           bool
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
	f.BoolVar(&o.FirstRun, "first-run", false, "选择运行方式")
	f.BoolVar(&o.Portable, "portable", false, "在当前目录展开并便携运行")
	f.BoolVar(&explicitInstall, "install", false, "安装 PiliFlow")
	f.BoolVar(&explicitInstall, "setup", false, "安装 PiliFlow")
	f.BoolVar(&explicitUninstall, "uninstall", false, "卸载 PiliFlow")
	f.BoolVar(&o.Purge, "purge", false, "卸载时删除个人数据")
	f.BoolVar(&o.Quiet, "quiet", false, "静默运行")
	f.BoolVar(&o.Quiet, "silent", false, "静默运行")
	f.StringVar(&o.Dir, "dir", "", "安装目录")
	f.StringVar(&o.LocalLibMPVPath, "libmpv", "", "本地 libmpv-2.dll")
	f.BoolVar(&o.NoDesktop, "no-desktop", false, "不创建桌面快捷方式")
	f.BoolVar(&o.NoLaunch, "no-launch", false, "安装或展开后不启动")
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
	f.Bool(strings.TrimPrefix(RestoreSessionArg, "--"), false, "恢复上次会话")
	if err := f.Parse(args); err != nil {
		return o, true, err
	}
	if f.NArg() != 0 {
		return o, true, fmt.Errorf("未知参数 %q", f.Arg(0))
	}
	if o.Portable {
		if explicitInstall || explicitUninstall {
			return o, true, errors.New("--portable 不能与安装或卸载同时使用")
		}
		if o.Dir != "" || o.LocalLibMPVPath != "" || o.NoDesktop || o.Purge {
			return o, true, errors.New("便携模式在程序所在目录展开，不接受安装或卸载选项")
		}
		// Once expanded, --portable is an ordinary app launch.
		return o, o.FirstRun || o.NoLaunch, nil
	}
	if o.FirstRun && o.Quiet && !explicitInstall && !explicitUninstall {
		return o, true, errors.New("静默运行请指定 --portable、--install 或 --uninstall")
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
		return o, true, errors.New("请指定 --portable、--install 或 --uninstall")
	}
	o.Uninstall = explicitUninstall || uninstall && !explicitInstall
	o.FirstRun = o.FirstRun && !o.Uninstall && !explicitInstall && !o.Quiet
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
		width, height := setupInstallW, setupInstallH
		if o.Uninstall {
			title = "卸载 PiliFlow"
			width, height = setupUninstallW, setupUninstallH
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
	if err == nil && a.portable {
		return ErrPortable
	}
	if a.uninstalled && o.deferDelete() {
		return errors.Join(err, installer.ScheduleSelfDelete(o.ExePath, o.Dir))
	}
	return err
}

type setup struct {
	opts                           SetupOptions
	meta                           installer.InstallMeta
	win                            *mygo.Window
	local                          *ui.Signal[string]
	dir, phase                     *ui.Signal[string]
	desktop, purge                 *ui.Signal[bool]
	entered                        *ui.Signal[bool]
	progress                       *ui.Signal[installer.Progress]
	failure                        string
	cancel                         context.CancelFunc
	closing, uninstalled, portable bool
}

func newSetup(o SetupOptions, meta installer.InstallMeta) *setup {
	phase := "idle"
	if o.FirstRun {
		phase = "choose"
	}
	return &setup{
		opts: o, meta: meta, dir: ui.NewSignal(o.Dir), phase: ui.NewSignal(phase),
		desktop: ui.NewSignal(!o.NoDesktop), local: ui.NewSignal(o.LocalLibMPVPath),
		purge:    ui.NewSignal(o.Purge),
		entered:  ui.NewSignal(false),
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
	time.AfterFunc(450*time.Millisecond, func() { mygo.RunOnMain(a.close) })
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
			return fmt.Sprintf("正在下载播放引擎（%.1f / %.1f MB）", float64(p.Done)/(1<<20), float64(p.Total)/(1<<20))
		}
		return "正在下载播放引擎…"
	default:
		if p.Detail != "" {
			return p.Detail + "…"
		}
		return "正在准备安装…"
	}
}

func (a *setup) stepIndex(stage string) int {
	if a.opts.Uninstall {
		switch stage {
		case installer.StageShortcuts, installer.StageUnregister:
			return 0
		case installer.StageRemoveFiles:
			return 1
		case installer.StageCleanup:
			return 2
		case installer.StageDone:
			return 3
		default:
			return 0
		}
	}
	switch stage {
	case installer.StagePrepare, installer.StageCopy:
		return 0
	case installer.StageLibMPV:
		return 1
	case installer.StageShortcuts, installer.StageRegister:
		return 2
	case installer.StageDone:
		return 3
	default:
		return 0
	}
}

func (a *setup) progressFraction() float64 {
	pr := a.progress.Get()
	if a.opts.Uninstall {
		switch pr.Stage {
		case installer.StageShortcuts:
			return 0.18
		case installer.StageUnregister:
			return 0.35
		case installer.StageRemoveFiles:
			if pr.Total > 0 {
				return 0.35 + 0.50*clamp01(float64(pr.Done)/float64(pr.Total))
			}
			return 0.60
		case installer.StageCleanup:
			return 0.92
		case installer.StageDone:
			return 1
		default:
			return 0.10
		}
	}
	switch pr.Stage {
	case installer.StagePrepare:
		return 0.06
	case installer.StageCopy:
		if pr.Total > 0 {
			return 0.08 + 0.24*clamp01(float64(pr.Done)/float64(pr.Total))
		}
		return 0.20
	case installer.StageLibMPV:
		if pr.Total > 0 {
			return 0.32 + 0.54*clamp01(float64(pr.Done)/float64(pr.Total))
		}
		return -1
	case installer.StageShortcuts:
		return 0.90
	case installer.StageRegister:
		return 0.96
	case installer.StageDone:
		return 1
	default:
		return 0.05
	}
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func (a *setup) view() {
	icon := aboutIcon()
	p := theme.Resolve(ui.Current().Theme().Dark)
	ctx := ui.Current()
	ui.Effect(func() {
		if !a.entered.Peek() {
			ctx.Post(func() { a.entered.Set(true) })
		}
	})
	enterMotion := &ui.Transition{
		Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 340 * time.Millisecond, Bounce: 0.08}},
		Pose:      true, Opacity: true,
	}
	bodyMotion := &ui.Transition{
		Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 420 * time.Millisecond, Bounce: 0.06}},
		Pose:      true, Opacity: true,
	}
	heroFrom := p.Bg.Mix(p.Accent, .10)
	if a.opts.Uninstall {
		heroFrom = p.Surface
	}

	ui.Themed(ui.Untrack(p.Theme)).Style(s.Size(s.Fill), s.Background(p.Bg), s.Overflow(s.Clip)).Children(func() {
		// Main vertical flow: Hero banner + Content card + Actions (zero top/side padding so chrome sits flush)
		ui.Column().Style(s.Size(s.Fill)).Children(func() {
			// Hero Banner (draggable)
			ui.Column().DragWindow().Style(
				s.Width(s.Fill), s.Padding(26, 24, 14), s.Align(s.Center), s.Gap(8),
				ui.GradientFill(ui.LinearGradient{From: heroFrom, To: p.Bg, Angle: 180}),
			).Children(func() {
				iconSize := float32(58)
				sub := "原生多标签页哔哩哔哩桌面客户端"
				if a.opts.Uninstall {
					iconSize = 50
					sub = "移除程序文件、快捷方式和系统卸载项"
				}
				ui.Column().Style(
					s.Align(s.Center), s.Gap(8),
					s.When(func() bool { return !a.entered.Get() }, s.Opacity(0), s.Y(8)),
					ui.Animate(enterMotion),
				).Children(func() {
					if icon != nil {
						ui.Box().Style(s.Size(iconSize), s.Radius(14), s.Overflow(s.Clip), theme.CardShadow).Children(func() {
							ui.Image(icon).Style(s.Size(s.Fill))
						})
					}
					ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Text(func() string {
							if a.opts.Uninstall {
								return "卸载 PiliFlow"
							}
							if a.phase.Get() == "choose" {
								return "如何运行 PiliFlow？"
							}
							if a.isUpdate(a.dir.Get()) {
								return "更新 PiliFlow"
							}
							return "安装 PiliFlow"
						}).Style(s.FontSize(20), s.FontWeight(700), s.TextColor(p.Text))
						if !a.opts.Uninstall {
							ui.Text("v"+version.Normalize(a.opts.Version)).Style(
								theme.Micro, theme.Tabular, s.FontWeight(600),
								s.Padding(3, 8), s.Radius(theme.RadiusPill),
								s.Background(p.AccentSoft), s.TextColor(p.AccentText),
							)
						}
					})
					ui.Text(sub).Style(s.FontSize(12.5), s.TextColor(p.TextSecondary))
				})
			})

			// Body container directly beneath hero, natural fixed rhythm
			ui.Column().Style(
				s.Width(s.Fill), s.Grow(1), s.Padding(2, 22, 18), s.Gap(14),
				s.When(func() bool { return !a.entered.Get() }, s.Opacity(0), s.Y(12)),
				ui.Animate(bodyMotion),
			).Children(func() {
				ui.DynamicOn(a.phase.Get, func(phase string) { a.body(p, phase) })
			})
		})

		// Flush top-right Windows caption controls (0px top, 0px right)
		ui.Row().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(34)).Children(func() {
			ui.Spacer().DragWindow().Style(s.Height(s.Fill))
			captionBtn := func(glyph *ui.SVG, title string, fn func(), danger bool) {
				hover := s.Hover(s.Background(p.TabHoverBg))
				if danger {
					hover = s.Hover(s.Background(p.DangerHover), s.TextColor(p.OverlayText))
				}
				ui.ButtonBase().Label(title).OnClick(fn).Style(
					s.Width(44), s.Height(s.Fill), s.Radius(0),
					s.Align(s.Center), s.Justify(s.Center),
					s.TextColor(p.TextSecondary), hover,
					ui.Animate(ui.Untrack(theme.TransitionHover)),
				).Children(func() {
					ui.Icon(glyph).Style(s.Size(14))
				})
			}
			captionBtn(w.Minus, "最小化", func() { a.win.Minimize() }, false)
			captionBtn(w.X, "关闭窗口", a.close, true)
		})
	})
}

func (a *setup) cardBox(p theme.Palette, body func()) {
	ui.Column().Style(
		s.Width(s.Fill), s.Background(p.Surface), s.Radius(theme.RadiusMD),
		s.BorderWidth(1), s.BorderColor(p.Hairline), theme.CardShadow, s.Overflow(s.Clip),
		s.Enter(s.Opacity(0), s.Y(8), s.Scale(0.985)),
		s.Exit(s.Opacity(0), s.Scale(0.985)),
		ui.Animate(ui.Untrack(theme.TransitionDrawer)),
	).Children(body)
}

func (a *setup) body(p theme.Palette, phase string) {
	btnMotion := ui.Untrack(theme.TransitionCard)
	switch phase {
	case "choose":
		install, detail := "安装到系统", "可选安装位置，添加开始菜单快捷方式"
		if a.isUpdate(a.dir.Peek()) {
			install, detail = "更新已安装的 PiliFlow", "保留原安装位置、设置和观看历史"
		}
		a.modeCard(p, w.Monitor, install, detail, func() { a.phase.Set("idle") })
		a.modeCard(p, w.FolderOpen, "便携运行", "程序与数据保存在 "+filepath.Dir(a.opts.ExePath), func() {
			a.portable = true
			a.close()
		})

	case "idle":
		if !a.opts.Uninstall {
			a.installOptions(p)
			return
		}
		a.cardBox(p, func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(11, 14), s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Icon(w.FolderOpen).Style(s.Size(16), s.Shrink(0), s.TextColor(p.TextSecondary))
				ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(2)).Children(func() {
					ui.Text("安装位置").Style(theme.Micro, s.TextColor(p.TextMuted))
					ui.Text(a.dir.Get).TooltipTruncated().Style(theme.Caption, s.TextColor(p.Text), s.Width(s.Fill), s.MaxLines(1))
				})
			})
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.Hairline))
			ui.Row().Style(s.Width(s.Fill), s.Padding(11, 14), s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Icon(w.Trash2).Style(s.Size(16), s.Shrink(0), s.TextColor(p.Danger))
				ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(2)).Children(func() {
					ui.Text("同时删除设置、缓存、使用记录和登录凭据").Style(s.FontSize(13), s.FontWeight(500), s.TextColor(p.Text))
					ui.Text("包括此 Windows 用户共享的 B 站登录和 Bangumi 令牌").Style(theme.Micro, s.TextColor(p.TextMuted))
				})
				ui.Switch(a.purge, "").Label("同时删除设置、缓存、使用记录和登录凭据")
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			ui.Button("取消").OnClick(a.close).Style(
				s.Height(40), s.Grow(1), s.Radius(10),
				s.Pressed(s.Scale(0.985)), ui.Animate(btnMotion),
			)
			ui.ButtonBase().Label("确认卸载").OnClick(a.start).Style(
				s.Height(40), s.Grow(1), s.Radius(10), s.Cursor(s.CursorPointer),
				s.Align(s.Center), s.Justify(s.Center),
				s.Background(p.DangerFill),
				s.Hover(s.Background(p.DangerHover)),
				s.Pressed(s.Scale(0.985)), ui.Animate(btnMotion),
			).Children(func() {
				ui.Text("确认卸载").Style(s.FontSize(14), s.FontWeight(600), s.TextColor(p.OverlayText))
			})
		})

	case "busy":
		steps := []string{"复制程序文件", "准备播放引擎", "创建快捷方式与卸载项"}
		if a.opts.Uninstall {
			steps = []string{"移除快捷方式与卸载项", "清理程序文件", "完成卸载"}
		}
		a.cardBox(p, func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(14, 16), s.Gap(10)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text(a.status).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(p.Text), s.Width(0), s.Grow(1), s.MaxLines(1))
					ui.Text(func() string {
						f := a.progressFraction()
						if f < 0 {
							return ""
						}
						return fmt.Sprintf("%d%%", int(f*100+0.5))
					}).Style(theme.Caption, theme.Tabular, s.FontWeight(600), s.TextColor(p.AccentText))
				})
				ui.ProgressBar(a.progressFraction).Style(s.Width(s.Fill), s.TextColor(p.Accent))
			})
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.Hairline))
			ui.Column().Style(s.Width(s.Fill), s.Padding(10, 16, 12), s.Gap(8)).Children(func() {
				for idx, label := range steps {
					stepIdx := idx
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
						ui.DynamicOn(func() int {
							cur := a.stepIndex(a.progress.Get().Stage)
							switch {
							case stepIdx < cur:
								return 2
							case stepIdx == cur:
								return 1
							default:
								return 0
							}
						}, func(state int) {
							switch state {
							case 2:
								ui.Box().Style(s.Size(18), s.Radius(9), s.Background(s.Hex("#ECFDF5")), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
									ui.Icon(w.Check).Style(s.Size(11), s.TextColor(s.Hex("#059669")))
								})
							case 1:
								ui.Box().Style(s.Size(18), s.Radius(9), s.Background(p.AccentSoft), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
									ui.Box().Style(s.Size(7), s.Radius(4), s.Background(p.Accent))
								})
							default:
								ui.Box().Style(s.Size(18), s.Radius(9), s.BorderWidth(1.5), s.BorderColor(p.HairlineStrong))
							}
						})
						ui.Text(label).Style(
							s.FontSize(12.5),
							s.TextColor(p.TextMuted),
							s.When(func() bool { return stepIdx <= a.stepIndex(a.progress.Get().Stage) }, s.TextColor(p.Text)),
							s.When(func() bool { return stepIdx == a.stepIndex(a.progress.Get().Stage) }, s.FontWeight(600)),
						)
					})
				}
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
			ui.Button("取消").OnClick(func() {
				if a.cancel != nil {
					a.cancel()
				}
			}).Style(s.Height(34), s.Padding(0, 16), s.Radius(theme.RadiusSM))
		})

	case "error", "launchError":
		a.cardBox(p, func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(6)).Children(func() {
				ui.Text("操作未能完成").Style(s.FontSize(14), s.FontWeight(600), s.TextColor(p.Danger))
				ui.Text(a.failure).TooltipTruncated().Style(theme.Caption, s.TextColor(p.TextSecondary), s.Width(s.Fill), s.MaxLines(4))
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Button("关闭").OnClick(a.close).Style(s.Height(38), s.Radius(theme.RadiusSM))
			ui.Spacer()
			if phase == "launchError" {
				ui.ButtonBase().Label("重试").OnClick(a.launch).Style(s.Height(38), s.Padding(0, 18), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.Align(s.Center), s.Justify(s.Center), s.Background(p.Accent), s.Hover(s.Background(p.AccentHover)), s.Focused(s.Background(p.AccentHover))).Children(func() {
					ui.Text("重试").Style(s.FontSize(13), s.FontWeight(600), s.TextColor(p.OnAccent))
				})
				return
			}
			if !a.opts.Uninstall {
				ui.Button("修改选项").OnClick(func() { a.phase.Set("idle") }).Style(s.Height(38))
			}
			if a.progress.Peek().Stage == installer.StageLibMPV {
				ui.Button("本地 DLL").Label("选择本地 DLL").OnClick(func() { a.browse(true) }).Style(s.Height(38), s.Radius(theme.RadiusSM))
			}
			ui.ButtonBase().Label("重试").OnClick(a.start).Style(s.Height(38), s.Padding(0, 18), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.Align(s.Center), s.Justify(s.Center), s.Background(p.Accent), s.Hover(s.Background(p.AccentHover)), s.Focused(s.Background(p.AccentHover))).Children(func() {
				ui.Text("重试").Style(s.FontSize(13), s.FontWeight(600), s.TextColor(p.OnAccent))
			})
		})

	case "launch":
		a.cardBox(p, func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(22, 16), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Box().Style(s.Size(40), s.Radius(20), s.Background(p.AccentSoft), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Icon(w.Play).Style(s.Size(18), s.TextColor(p.AccentText))
				})
				ui.Text("正在启动 PiliFlow…").Style(s.FontSize(14), s.FontWeight(600), s.TextColor(p.Text))
			})
		})

	case "done":
		a.cardBox(p, func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(18, 16), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Box().Style(s.Size(42), s.Radius(21), s.Background(s.Hex("#ECFDF5")), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Icon(w.Check).Style(s.Size(22), s.TextColor(s.Hex("#059669")))
				})
				if a.opts.Uninstall {
					ui.Text("PiliFlow 已从本机移除").Style(s.FontSize(15), s.FontWeight(600), s.TextColor(p.Text))
					ui.Text("关闭窗口后将自动清理剩余文件").Style(theme.Caption, s.TextColor(p.TextMuted))
				} else {
					ui.Text("PiliFlow 已安装完成").Style(s.FontSize(15), s.FontWeight(600), s.TextColor(p.Text))
					ui.Text(a.dir.Get).TooltipTruncated().Style(theme.Caption, s.TextColor(p.TextMuted), s.MaxLines(1))
				}
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			if a.opts.Uninstall {
				ui.ButtonBase().Label("完成").OnClick(a.close).Style(
					s.Height(40), s.Width(s.Fill), s.Radius(10), s.Cursor(s.CursorPointer),
					s.Align(s.Center), s.Justify(s.Center),
					s.Background(p.Accent),
					s.Hover(s.Background(p.AccentHover)), s.Focused(s.Background(p.AccentHover)), s.Pressed(s.Scale(0.985)), ui.Animate(btnMotion),
				).Children(func() {
					ui.Text("完成").Style(s.FontSize(14), s.FontWeight(600), s.TextColor(p.OnAccent))
				})
				return
			}
			ui.Button("关闭").OnClick(a.close).Style(s.Height(40), s.Grow(1), s.Radius(10), s.Pressed(s.Scale(0.985)), ui.Animate(btnMotion))
			ui.ButtonBase().Label("立即启动").OnClick(a.launch).Style(
				s.Height(40), s.Grow(2), s.Radius(10), s.Gap(6), s.Cursor(s.CursorPointer),
				s.Align(s.Center), s.Justify(s.Center),
				s.Background(p.Accent),
				s.Hover(s.Background(p.AccentHover)), s.Focused(s.Background(p.AccentHover)), s.Pressed(s.Scale(0.985)), ui.Animate(btnMotion),
			).Children(func() {
				ui.Icon(w.Play).Style(s.Size(15), s.TextColor(p.OnAccent))
				ui.Text("立即启动").Style(s.FontSize(14), s.FontWeight(600), s.TextColor(p.OnAccent))
			})
		})
	}
}

func (a *setup) modeCard(p theme.Palette, icon *ui.SVG, title, detail string, choose func()) {
	a.cardBox(p, func() {
		ui.ButtonBase().Label(title).OnClick(choose).Style(
			s.Width(s.Fill), s.Height(86), s.Padding(0, 16), s.Gap(14), s.Align(s.Center),
			s.Cursor(s.CursorPointer), s.Hover(s.Background(p.TabHoverBg)), s.Focused(s.Background(p.AccentSoft)), s.Pressed(s.Scale(0.985)),
			ui.Animate(ui.Untrack(theme.TransitionCard)),
		).Children(func() {
			ui.Box().Style(s.Size(40), s.Radius(12), s.Background(p.AccentSoft), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Icon(icon).Style(s.Size(21), s.TextColor(p.AccentText))
			})
			ui.Column().Style(s.Grow(1), s.Gap(5), s.Align(s.Start)).Children(func() {
				ui.Text(title).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(p.Text))
				ui.Text(detail).TooltipTruncated().Style(theme.Caption, s.MaxLines(2), s.TextColor(p.TextSecondary))
			})
			ui.Icon(w.ChevronRight).Style(s.Size(17), s.TextColor(p.TextMuted))
		})
	})
}

func (a *setup) isUpdate(dir string) bool {
	return a.meta.Dir != "" && strings.EqualFold(filepath.Clean(dir), filepath.Clean(a.meta.Dir))
}

func (a *setup) installOptions(p theme.Palette) {
	view := ui.Current()
	installed := ui.NewSignal(false)
	ctx, cancel := context.WithCancel(context.Background())
	var revision uint64
	var stop func()
	ui.OnCleanup(func() {
		cancel()
		if stop != nil {
			stop()
		}
	})
	ui.Watch(a.dir.Get, func(dir, _ string) {
		revision++
		id := revision
		installed.Set(false)
		if stop != nil {
			stop()
		}
		stop = view.After(250*time.Millisecond, func() {
			go func() {
				ok := installer.HasLibMPV(dir)
				if ctx.Err() != nil {
					return
				}
				view.Post(func() {
					if ctx.Err() == nil && revision == id {
						installed.Set(ok)
					}
				})
			}()
		})
	})
	btnMotion := ui.Untrack(theme.TransitionCard)
	a.cardBox(p, func() {
		// Row 1: Install directory
		ui.Row().Style(s.Width(s.Fill), s.Padding(10, 14), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Icon(w.FolderOpen).Style(s.Size(16), s.Shrink(0), s.TextColor(p.AccentText))
			ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(3)).Children(func() {
				ui.Text("安装位置").Style(theme.Micro, s.TextColor(p.TextMuted))
				ui.TextInput(a.dir).Label("安装目录").Style(s.Width(s.Fill), s.Height(28), s.FontSize(12))
			})
			ui.Button("浏览…").OnClick(func() { a.browse(false) }).Style(
				s.Height(28), s.Padding(0, 10), s.Radius(theme.RadiusSM), s.FontSize(12),
				s.AlignSelf(s.End), ui.Animate(btnMotion),
			)
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.Hairline))
		// Row 2: libmpv engine
		ui.Row().Style(s.Width(s.Fill), s.Padding(10, 14), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Icon(w.Zap).Style(s.Size(16), s.Shrink(0), s.TextColor(p.AccentText))
			ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(2)).Children(func() {
				ui.Text("播放引擎（libmpv）").Style(s.FontSize(12.5), s.FontWeight(500), s.TextColor(p.Text))
				ui.Text(func() string {
					local := a.local.Get()
					switch {
					case installed.Get():
						return "将使用安装目录中已有的播放引擎"
					case local != "":
						return "使用本地文件 · " + filepath.Base(local)
					default:
						return "首次安装会自动下载播放引擎（约 10 MB）"
					}
				}).Style(theme.Micro, s.TextColor(p.TextMuted), s.Width(s.Fill), s.MaxLines(1))
			})
			ui.Button("本地 DLL").Label("选择本地 libmpv-2.dll").Tooltip("选择本地 libmpv-2.dll").OnClick(func() { a.browse(true) }).Style(
				s.Height(26), s.Padding(0, 9), s.Radius(theme.RadiusSM), s.FontSize(11.5),
				ui.Animate(btnMotion),
			)
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.Hairline))
		// Row 3: Desktop shortcut
		ui.Row().Style(s.Width(s.Fill), s.Padding(10, 14), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Icon(w.Monitor).Style(s.Size(16), s.Shrink(0), s.TextColor(p.TextSecondary))
			ui.Text("创建桌面快捷方式").Style(s.FontSize(13), s.TextColor(p.Text), s.Grow(1))
			ui.Switch(a.desktop, "").Label("创建桌面快捷方式")
		})
	})

	ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		if a.opts.FirstRun {
			ui.Button("返回").OnClick(func() { a.phase.Set("choose") }).Style(s.Height(42), s.Width(90), s.Radius(10))
		}
		ui.DynamicOn(a.dir.Get, func(dir string) {
			label := "立即安装"
			if a.isUpdate(dir) {
				label = "立即更新"
			}
			ui.ButtonBase().Label(label).Style(
				s.Grow(1), s.Height(42), s.Radius(10), s.Cursor(s.CursorPointer),
				s.Align(s.Center), s.Justify(s.Center),
				s.Background(p.Accent),
				s.Hover(s.Background(p.AccentHover)), s.Focused(s.Background(p.AccentHover)),
				s.Pressed(s.Scale(0.985)), ui.Animate(btnMotion),
			).Disabled(strings.TrimSpace(dir) == "").OnClick(a.start).Children(func() {
				ui.Text(label).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(p.OnAccent))
			})
		})
	})
}
