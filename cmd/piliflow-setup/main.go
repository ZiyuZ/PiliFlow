package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/installer"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/ZiyuZ/PiliFlow/internal/version"
	"github.com/ZiyuZ/PiliFlow/resources"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type options struct {
	exe, dir, dll, ver                           string
	uninstall, quiet, noDesktop, noLaunch, purge bool
}

func parse(args []string, exe string) (options, error) {
	o := options{exe: exe, ver: version.Current().Version}
	f := flag.NewFlagSet("PiliFlow", flag.ContinueOnError)
	f.BoolVar(&o.uninstall, "uninstall", strings.EqualFold(filepath.Base(exe), "uninstall.exe"), "卸载 PiliFlow")
	f.BoolVar(&o.quiet, "quiet", false, "静默运行")
	f.BoolVar(&o.quiet, "silent", false, "静默运行")
	f.StringVar(&o.dir, "dir", "", "安装目录")
	f.StringVar(&o.dll, "libmpv", "", "本地 libmpv-2.dll")
	f.BoolVar(&o.noDesktop, "no-desktop", false, "不创建桌面快捷方式")
	f.BoolVar(&o.noLaunch, "no-launch", false, "安装后不启动")
	if err := f.Parse(args); err != nil {
		return o, err
	}
	if f.NArg() != 0 {
		return o, fmt.Errorf("未知参数 %q", f.Arg(0))
	}
	if o.dir != "" {
		var err error
		o.dir, err = filepath.Abs(o.dir)
		if err != nil {
			return o, err
		}
	}
	return o, nil
}

func (o options) deferDelete() bool {
	return o.uninstall && !o.quiet && strings.EqualFold(filepath.Join(o.dir, "uninstall.exe"), o.exe)
}

func (o options) run(ctx context.Context, report func(installer.Progress)) error {
	if o.uninstall {
		// The cleanup helper only waits two seconds. Start it after the
		// completion window closes, however long the user leaves it open.
		self := o.exe
		if o.deferDelete() {
			self = ""
		}
		err := installer.Uninstall(ctx, installer.UninstallOptions{SelfExePath: self, InstallDir: o.dir, RemoveUserData: o.purge}, report)
		// The running uninstaller keeps its directory nonempty, even on
		// systems where the localized Windows error isn't recognized.
		const dirNotEmpty = syscall.Errno(145) // ERROR_DIR_NOT_EMPTY
		var pathErr *os.PathError
		if o.deferDelete() && errors.As(err, &pathErr) && pathErr.Path == o.dir && errors.Is(err, dirNotEmpty) {
			return nil
		}
		return err
	}
	return installer.Install(ctx, installer.InstallOptions{ExePath: o.exe, InstallDir: o.dir, Version: o.ver, CreateDesktopShortcut: !o.noDesktop, LocalLibMPVPath: o.dll}, report)
}

func (o options) launch() error {
	return installer.LaunchDetached(filepath.Join(o.dir, "PiliFlow.exe"))
}

func main() {
	if err := run(); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	o, err := parse(os.Args[1:], exe)
	if err != nil {
		return err
	}
	meta, installed := installer.ReadInstalledInfo()
	if o.dir == "" {
		switch {
		case o.uninstall && strings.EqualFold(filepath.Base(exe), "uninstall.exe"):
			o.dir = filepath.Dir(exe)
		case installed && meta.Dir != "":
			o.dir = meta.Dir
		default:
			o.dir = installer.DefaultInstallDir()
		}
	}
	if o.quiet {
		last := ""
		err := o.run(context.Background(), func(p installer.Progress) {
			if p.Stage != last {
				fmt.Println(p.Detail)
				last = p.Stage
			}
		})
		if err == nil && !o.uninstall && !o.noLaunch {
			return o.launch()
		}
		return err
	}
	a := newSetup(o, meta)
	if !o.uninstall {
		if _, err := installer.ReadTrailer(exe); err != nil {
			a.notice = err.Error()
			if errors.Is(err, installer.ErrNoPayload) {
				a.notice = "当前为未打包的安装器外壳（缺少内嵌安装包）"
			}
		}
	}
	mygo.App.WhenReady(func() {
		title := "PiliFlow 安装程序"
		if o.uninstall {
			title = "卸载 PiliFlow"
		}
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title: title, Width: 460, Height: 368, DisableResize: true, DisableMaximize: true,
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
		a.win.OnClosed(func() { a.closed = true })
	})
	err = mygo.App.Run()
	if a.uninstalled && o.deferDelete() {
		return errors.Join(err, installer.ScheduleSelfDelete(o.exe, o.dir))
	}
	return err
}

type setup struct {
	opts                                  options
	meta                                  installer.InstallMeta
	win                                   *mygo.Window
	notice                                string
	dir, phase                            *ui.Signal[string]
	desktop, launchAfter, purge, expanded *ui.Signal[bool]
	progress                              *ui.Signal[installer.Progress]
	failure                               string
	cancel                                context.CancelFunc
	closing, closed, uninstalled          bool
	height                                int
}

func newSetup(o options, meta installer.InstallMeta) *setup {
	return &setup{
		opts: o, meta: meta, dir: ui.NewSignal(o.dir), phase: ui.NewSignal("idle"),
		desktop: ui.NewSignal(!o.noDesktop), launchAfter: ui.NewSignal(!o.noLaunch),
		purge: ui.NewSignal(false), expanded: ui.NewSignal(false),
		progress: ui.NewSignal(installer.Progress{}), height: 368,
	}
}

func (a *setup) resize() {
	if a.win == nil || a.closed {
		return
	}
	target := 368
	if a.expanded.Peek() && a.phase.Peek() == "idle" {
		target = 456
	}
	if target == a.height {
		return
	}
	a.height += max(-14, min(14, target-a.height))
	a.win.SetSize(460, a.height)
	time.AfterFunc(16*time.Millisecond, func() { mygo.RunOnMain(a.resize) })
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
	o.dir = a.dir.Peek()
	o.noDesktop = !a.desktop.Peek()
	o.purge = a.purge.Peek()
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.progress.Set(installer.Progress{})
	a.phase.Set("busy")
	a.resize()
	go func() {
		defer cancel()
		err := o.run(ctx, func(p installer.Progress) { mygo.RunOnMain(func() { a.progress.Set(p) }) })
		mygo.RunOnMain(func() {
			a.cancel = nil
			a.uninstalled = o.uninstall && err == nil
			switch {
			case a.closing:
				a.close()
			case errors.Is(err, context.Canceled):
				a.phase.Set("idle")
				a.resize()
			case err != nil:
				a.failure = err.Error()
				a.phase.Set("error")
			case !o.uninstall && a.launchAfter.Peek():
				a.launch()
			default:
				a.phase.Set("done")
			}
		})
	}()
}

func (a *setup) launch() {
	if err := (options{dir: a.dir.Peek()}).launch(); err != nil {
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
		opts = mygo.OpenDialogOptions{Parent: a.win, Title: "选择本地 libmpv-2.dll", Filters: []mygo.FileFilter{{Name: "Windows DLL", Extensions: []string{"dll"}}}}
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
		a.opts.dll = paths[0]
		a.start()
	} else {
		a.dir.Set(paths[0])
	}
}

func (a *setup) status() string {
	p := a.progress.Get()
	if a.opts.uninstall {
		if p.Stage == installer.StageRemoveFiles || p.Detail == "" {
			return "正在卸载 PiliFlow…"
		}
		return p.Detail + "…"
	}
	switch p.Stage {
	case installer.StageLibMPV:
		if a.opts.dll != "" {
			return "正在安装本地播放引擎…"
		}
		if p.Total > 0 {
			return fmt.Sprintf("正在下载播放引擎 libmpv (%.1f / %.1f MB)…", float64(p.Done)/(1<<20), float64(p.Total)/(1<<20))
		}
		return "正在下载播放引擎 libmpv…"
	case installer.StageShortcuts, installer.StageRegister:
		return "正在创建快捷方式…"
	}
	return "正在安装 PiliFlow…"
}

var muted = s.TextColor(s.Hex("#58667b"))
var danger = s.Hex("#c53547")

func pill(text string) {
	ui.Text(text).Style(s.FontSize(12), s.Padding(4, 9), s.Radius(14), s.Background(s.Hex("#eaf1ff")), s.TextColor(s.Hex("#2356b6")))
}

func (a *setup) view() {
	icon, _ := ui.DecodeBitmapScaled(resources.IconPNG, 128)
	ui.Themed(ui.LightTheme()).Style(s.Size(s.Fill), s.Background(s.Hex("#ffffff")), s.Padding(4, 24, 24), s.Gap(12)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(34)).Children(func() {
			ui.Spacer().DragWindow().Style(s.Height(s.Fill))
			w.IconButton(w.Minus, "最小化", func() { a.win.Minimize() })
			w.IconButton(w.X, "关闭窗口", a.close, s.Hover(s.Background(danger), s.TextColor(s.Hex("#ffffff"))))
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(15), s.Align(s.Center)).Children(func() {
			size := float32(60)
			title := "PiliFlow"
			sub := "多标签页的第三方哔哩哔哩原生桌面客户端"
			if a.opts.uninstall {
				size = 56
				title = "卸载 PiliFlow"
				sub = a.dir.Peek()
			}
			if icon != nil {
				ui.Image(icon).Style(s.Size(size), s.Shrink(0))
			}
			ui.Column().Style(s.Grow(1), s.Width(0), s.Gap(5)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
					ui.Text(title).Style(s.FontSize(25), s.FontWeight(700))
					if !a.opts.uninstall {
						pill("v" + a.opts.ver)
					}
				})
				ui.Text(sub).Tooltip(sub).Style(muted, s.FontSize(13), s.Width(s.Fill), s.MaxLines(2))
			})
		})
		ui.Spacer()
		ui.DynamicOn(a.phase.Get, a.body)
	})
}

func (a *setup) body(phase string) {
	switch phase {
	case "idle":
		if !a.opts.uninstall {
			a.installOptions()
			return
		}
		ui.Checkbox(a.purge, "同时清除配置文件与图片缓存")
		ui.Text("默认保留个人设置与登录状态").Style(muted, s.FontSize(13), s.PaddingBottom(14))
		ui.Row().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
			ui.Button("取消").OnClick(a.close).Style(s.Height(42), s.Grow(1))
			ui.PrimaryButton("确认卸载").OnClick(a.start).Style(s.Height(42), s.Grow(1), s.Background(danger), s.Hover(s.Background(s.Hex("#ac2535"))))
		})
	case "busy":
		ui.Text(a.status)
		ui.ProgressBar(func() float64 {
			p := a.progress.Get()
			if p.Total <= 0 {
				return -1
			}
			return float64(p.Done) / float64(p.Total)
		}).Style(s.Width(s.Fill))
		ui.Button("取消").OnClick(func() {
			if a.cancel != nil {
				a.cancel()
			}
		}).Style(s.AlignSelf(s.End))
	case "error", "launchError":
		ui.Text(a.failure).Tooltip(a.failure).Style(s.TextColor(danger), s.Width(s.Fill), s.MaxLines(4))
		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Button("关闭").OnClick(a.close)
			ui.Spacer()
			if phase == "launchError" {
				ui.PrimaryButton("重试").OnClick(a.launch)
				return
			}
			if a.progress.Peek().Stage == installer.StageLibMPV {
				ui.Button("手动选择本地 libmpv-2.dll").OnClick(func() { a.browse(true) })
			}
			ui.PrimaryButton("重试").OnClick(a.start)
		})
	case "launch":
		ui.Text("安装完成，正在启动 PiliFlow…")
	case "done":
		if a.opts.uninstall {
			ui.Text("PiliFlow 已卸载")
		} else {
			ui.Text("安装完成")
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			ui.Spacer()
			ui.Button("完成").OnClick(a.close)
			if !a.opts.uninstall {
				ui.PrimaryButton("立即启动").OnClick(a.launch)
			}
		})
	}
}

func (a *setup) installOptions() {
	ui.DynamicOn(a.dir.Get, func(dir string) {
		update := a.meta.Dir != "" && strings.EqualFold(filepath.Clean(dir), filepath.Clean(a.meta.Dir))
		if update {
			pill("已安装 v" + version.Normalize(a.meta.Version) + " · 将原地更新")
		}
		note := "首次安装将下载播放引擎 libmpv（约 10 MB）"
		switch {
		case a.notice != "":
			note = a.notice
		case a.opts.dll != "":
			note = "将使用本地播放引擎"
		case installer.HasLibMPV(dir):
			note = "已有播放引擎，无需重复下载"
		}
		ui.Text(note).Style(muted, s.FontSize(13), s.MaxLines(2), s.Width(s.Fill))
		ui.ButtonBase().Label("安装选项").Style(s.Width(s.Fill), s.Height(30), s.Align(s.Center), s.Cursor(s.CursorPointer)).OnClick(func() { a.expanded.Set(!a.expanded.Peek()); a.resize() }).Children(func() {
			ui.Text("安装选项").Style(s.FontWeight(600))
			ui.Spacer()
			ui.DynamicOn(a.expanded.Get, func(open bool) {
				if open {
					ui.Icon(w.ChevronDown).Style(s.Size(16))
				} else {
					ui.Icon(w.ChevronRight).Style(s.Size(16))
				}
			})
		})
		ui.Show(a.expanded.Get, func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(dir).Tooltip(dir).Style(s.Width(0), s.Grow(1), s.MaxLines(1), s.FontSize(13), muted)
					ui.Button("浏览…").OnClick(func() { a.browse(false) })
				})
				ui.Checkbox(a.desktop, "创建桌面快捷方式")
				ui.Checkbox(a.launchAfter, "安装完成后启动 PiliFlow")
			})
		})
		label := "立即安装"
		if update {
			label = "立即更新"
		}
		ui.PrimaryButton(label).Style(s.Width(s.Fill), s.Height(42), s.Radius(10), s.FontWeight(600)).Disabled(func() bool { return a.notice != "" }).OnClick(a.start)
	})
}
