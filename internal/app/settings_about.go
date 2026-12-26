package app

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/ZiyuZ/PiliFlow/internal/version"
	"github.com/ZiyuZ/PiliFlow/resources"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/netimage"
)

func imageCacheSize() string {
	root, err := os.UserCacheDir()
	if err != nil {
		return "不可用"
	}
	var total int64
	err = filepath.WalkDir(filepath.Join(root, "mygo-netimage"), func(path string, d fs.DirEntry, err error) error {
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			info, err := d.Info()
			if os.IsNotExist(err) {
				return nil
			}
			if err != nil {
				return err
			}
			total += info.Size()
		}
		return nil
	})
	if err != nil {
		return "不可用"
	}
	if total < 1024 {
		return fmt.Sprintf("%d B", total)
	}
	n := float64(total) / 1024
	for _, unit := range []string{"KB", "MB", "GB", "TB"} {
		if n < 1024 || unit == "TB" {
			return fmt.Sprintf("%.1f %s", n, unit)
		}
		n /= 1024
	}
	return ""
}

func (a *App) dataSettings(p theme.Palette, group func(string, func())) {
	ctx := ui.Current()
	size := ui.NewSignal("正在计算…")
	busy := ui.NewSignal(false)
	var revision int
	ui.OnCleanup(func() { revision++ })
	scan := func(clear bool) {
		revision++
		key := revision
		if clear {
			busy.Set(true)
		}
		go func() {
			if clear {
				netimage.Clear()
			}
			label := imageCacheSize()
			ctx.Post(func() {
				if revision != key {
					return
				}
				size.Set(label)
				busy.Set(false)
				if clear {
					ctx.Toast("已清理图片缓存")
				}
			})
		}()
	}
	scan(false)
	group("缓存与数据", func() {
		w.SettingsRow("封面图片缓存", "清除本地缓存后按需重新下载图片", func() {
			ui.Text(size.Get).Style(theme.Caption, theme.Tabular, s.TextColor(p.TextSecondary))
			ui.Button("清理缓存").Disabled(busy.Get).OnClick(func() { scan(true) })
		})
		dir := "未设置"
		if a.path != "" {
			dir = filepath.Dir(a.path)
		}
		ui.Row().Style(s.Width(s.Fill), s.Padding(10, 16), s.Gap(12)).Children(func() {
			ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(4)).Children(func() {
				ui.Text("配置文件目录").Style(theme.Body, s.FontWeight(500))
				ui.Text(dir).Tooltip(dir).Style(theme.Caption, s.TextColor(p.TextSecondary), s.Width(s.Fill))
			})
			ui.Button("打开目录").Disabled(a.path == "").OnClick(func() {
				err := os.MkdirAll(dir, 0700)
				if err == nil {
					err = mygo.Shell.OpenPath(dir)
				}
				if err != nil {
					ctx.Toast("无法打开目录 · " + err.Error())
				}
			})
		})
	})
	group("播放引擎诊断", func() {
		if m := a.mpvSetup; m != nil {
			ui.DynamicOn(m.installedPath.Get, func(path string) {
				label := "管理 / 替换"
				if path == "" {
					path = "未安装（首次播放时可一键下载）"
					label = "下载引擎"
				}
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(10, 16), s.Gap(12)).Children(func() {
					ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(4)).Children(func() {
						ui.Text("播放引擎文件").Style(theme.Body, s.FontWeight(500))
						ui.Text(path).Tooltip(path).Style(theme.Caption, s.TextColor(p.TextSecondary), s.Width(s.Fill), s.MaxLines(2))
					})
					ui.Button(label).OnClick(a.openMPVManager)
				})
			})
		}
		metric := func(name string, value func() string) {
			w.SettingsRow(name, "", func() { ui.Text(value).Style(theme.Caption, s.TextColor(p.TextSecondary)) })
		}
		metric("libmpv 版本", func() string {
			d := a.ctrl.Diag.Get()
			if d.EngineVersion != "" && d.BackendName != "mock" {
				return d.EngineVersion
			}
			return "按需加载（首次播放真实视频时初始化）"
		})
		metric("渲染路径", func() string {
			d := a.ctrl.Diag.Get()
			if d.RenderPath != "" && d.BackendName != "mock" {
				return d.RenderPath
			}
			return "D3D11 共享纹理"
		})
		metric("硬件解码", func() string {
			d := a.ctrl.Diag.Get()
			if d.HWDec != "" && d.BackendName != "mock" {
				return d.HWDec
			}
			if a.cfg.Get().Player.HardwareDecode == "no" {
				return "关闭（软解）"
			}
			return "自动"
		})
	})
}

var aboutIcon = sync.OnceValue(func() *ui.Bitmap {
	icon, _ := ui.DecodeBitmapScaled(resources.IconPNG, 128)
	return icon
})

func (a *App) aboutPage(p theme.Palette, group func(string, func())) {
	info := version.Current()
	pill := func(text string) {
		ui.Text(text).Style(theme.Caption, theme.Tabular, s.Padding(3, 8), s.Radius(theme.RadiusPill), s.Background(p.AccentSoft), s.TextColor(p.AccentText))
	}
	openLink := func(url string) {
		if err := mygo.Shell.OpenExternal(url); err != nil {
			a.toast("无法打开浏览器")
		}
	}
	open := func(url string) func() { return func() { openLink(url) } }
	group("", func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(18), s.Gap(14)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Center)).Children(func() {
				if icon := aboutIcon(); icon != nil {
					ui.Image(icon).Style(s.Size(64), s.Shrink(0))
				}
				ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(6)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text("PiliFlow").Style(theme.PageTitle, s.TextColor(p.Text))
						pill("v" + info.Version)
						if info.Commit != "" {
							pill(info.Commit)
						}
					})
					ui.Text("原生多标签哔哩哔哩桌面客户端").Style(theme.Body, s.TextColor(p.TextSecondary))
				})
			})
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8)).Children(func() {
				ui.Button("GitHub 仓库").OnClick(open(version.RepoURL))
				ui.Button("发行说明").OnClick(open(version.ReleasesURL))
				ui.Button("复制版本信息").OnClick(func() {
					mygo.Clipboard.WriteText(a.versionDetails(info))
					a.toast("已复制版本与环境信息")
				})
			})
		})
	})
	group("软件更新", func() {
		a.settingsToggle("启动时自动检查更新", "启动后静默检查，发现新版本时在设置旁显示提示", func(c *store.Config) *bool { return &c.Update.AutoCheck })
		a.settingsToggle("接收预发布版本（Alpha / Beta）", "预发布版本可能不稳定", func(c *store.Config) *bool { return &c.Update.IncludePrerelease })
		ui.Column().Style(s.Width(s.Fill), s.Padding(14, 16), s.Gap(10), s.BorderWidth(1, 0, 0, 0), s.BorderColor(p.Hairline)).Children(func() {
			ui.DynamicOn(func() string { return a.update.state.Get().status }, func(status string) {
				st := a.update.state.Peek()
				r := st.release
				url := version.ReleasesURL
				if r != nil && strings.HasPrefix(r.HTMLURL, version.ReleasesURL+"/") {
					url = r.HTMLURL
				}
				switch status {
				case "available":
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Text("发现新版本 v"+r.Version).Style(theme.SectionTitle, s.TextColor(p.Text))
						if r.Prerelease {
							pill("预发布")
						}
						if !r.PublishedAt.IsZero() {
							ui.Text(r.PublishedAt.Local().Format("2006-01-02")).Style(theme.Caption, s.TextColor(p.TextMuted))
						}
					})
					if notes := strings.TrimSpace(r.Body); notes != "" {
						ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(220), s.Padding(10, 12), s.Radius(theme.RadiusSM), s.Background(p.Bg), s.BorderWidth(1), s.BorderColor(p.Hairline)).Children(func() {
							w.Markdown(p, notes, openLink)
						})
					}
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
						if info.IsDev {
							ui.PrimaryButton("打开下载页面").OnClick(open(url))
							ui.Text("开发构建不支持原地替换").Style(theme.Caption, s.TextColor(p.TextMuted))
						} else {
							ui.PrimaryButton("下载并更新").OnClick(a.startUpdateDownload)
							ui.Button("浏览器查看").OnClick(open(url))
						}
						ui.Spacer()
						ui.Button("检查更新").OnClick(func() { a.checkUpdates(true) })
					})
				case "downloading":
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
						ui.Text(func() string {
							state := a.update.state.Get()
							mb := float64(state.downloaded) / (1 << 20)
							if state.total <= 0 {
								return fmt.Sprintf("已下载 %.1f MB", mb)
							}
							return fmt.Sprintf("%.1f / %.1f MB · %.0f%%", mb, float64(state.total)/(1<<20), min(100, 100*float64(state.downloaded)/float64(state.total)))
						}).Style(theme.Body, theme.Tabular)
						ui.Spacer()
						ui.Button("取消").OnClick(a.cancelUpdateDownload)
					})
					ui.ProgressBar(func() float64 {
						state := a.update.state.Get()
						if state.total <= 0 {
							return -1
						}
						return float64(state.downloaded) / float64(state.total)
					}).Style(s.Width(s.Fill), s.TextColor(p.Accent))
				case "applying", "relaunching":
					ui.Text("正在保存会话并更新…").Style(theme.Body, s.TextColor(p.Text))
				case "ready":
					ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Wrap(true), s.Align(s.Center)).Children(func() {
						ui.Text("v"+r.Version+" 已下载并校验完成").Style(theme.Body, s.TextColor(p.Text))
						ui.Spacer()
						ui.PrimaryButton("立即重启并更新").OnClick(a.applyUpdateAndRelaunch)
					})
				default:
					label := "当前版本 v" + info.Version
					switch status {
					case "checking":
						label = "正在检查更新…"
					case "latest":
						label = "已是最新版本"
					case "error":
						ui.Text(st.errText).Style(theme.Body, s.Width(s.Fill), s.TextColor(p.Danger))
					}
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(label).Style(theme.Body, s.TextColor(p.TextSecondary))
						ui.Spacer()
						if status == "error" {
							download := "前往下载页面"
							if st.notWritable {
								download = "打开下载页面"
							}
							ui.Button(download).OnClick(open(url))
						}
						ui.Button("检查更新").Disabled(status == "checking").OnClick(func() { a.checkUpdates(true) })
					})
				}
			})
		})
	})
	group("许可与致谢", func() {
		show := ui.NewSignal(false)
		var selected resources.Credit
		for _, credit := range resources.Credits() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Padding(12, 16), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Width(0), s.Grow(1), s.Gap(4)).Children(func() {
					ui.Text(credit.Name).Style(theme.Body, s.FontWeight(600))
					ui.Text(credit.Role).Style(theme.Caption, s.TextColor(p.TextSecondary))
				})
				pill(credit.License)
				if credit.URL != "" {
					label := "官网"
					if strings.Contains(credit.URL, "github.com/") {
						label = "仓库"
					}
					ui.Button(label).Label(credit.Name + " " + label).Tooltip(credit.URL).OnClick(open(credit.URL))
				}
				if credit.LicenseText != "" {
					ui.Button("查看许可证").Label("查看许可证 " + credit.Name).OnClick(func() { selected = credit; show.Set(true) })
				}
			})
		}
		ui.Dialog(show, func(panel ui.Element) {
			panel.Style(s.Width(s.Percent(84)), s.MaxWidth(880), s.Height(s.Percent(82)), s.Padding(20), s.Gap(14), s.Radius(theme.RadiusLG), s.Background(p.Surface))
			ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.Text(selected.LicenseTitle).Style(theme.SectionTitle, s.Width(0), s.Grow(1))
				ui.Button("复制许可证").OnClick(func() { mygo.Clipboard.WriteText(selected.LicenseText); a.toast("已复制许可证") })
				w.IconButton(w.X, "关闭许可证", func() { show.Set(false) })
			})
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.MinHeight(0), s.Padding(16, 18), s.Radius(theme.RadiusMD), s.Background(p.Bg), s.BorderWidth(1), s.BorderColor(p.Hairline)).Children(func() {
				for _, paragraph := range strings.Split(selected.LicenseText, "\n\n") {
					ui.Text(paragraph).Style(theme.Mono, s.Width(s.Fill), s.TextColor(p.TextSecondary), s.PaddingBottom(12))
				}
			})
		})
	})
}

func (a *App) versionDetails(info version.Info) string {
	name := "PiliFlow v" + info.Version
	if info.Commit != "" {
		name += " (" + info.Commit + ")"
	}
	platform := info.OS
	if platform == "windows" {
		platform = "Windows"
	}
	d := a.ctrl.Diag.Peek()
	engine, path := d.EngineVersion, d.RenderPath
	if engine == "" || d.BackendName == "mock" {
		engine = "未加载"
	}
	if path == "" || d.BackendName == "mock" {
		path = "D3D11 共享纹理"
	}
	return fmt.Sprintf("%s / %s %s / Go %s / libmpv %s / %s", name, platform, info.Arch, strings.TrimPrefix(info.GoVersion, "go"), engine, path)
}
