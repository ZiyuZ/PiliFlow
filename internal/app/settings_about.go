package app

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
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

func (a *App) aboutSettings(p theme.Palette, group func(string, func())) {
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
	group("播放引擎", func() {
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
	group("快捷键速查", func() {
		ui.Dynamic(func() {
			var shortcuts [][2]string
			for _, pair := range shortcutActions {
				shortcuts = append(shortcuts, [2]string{a.binding(pair[0]), pair[1]})
			}
			shortcuts = append(shortcuts, [][2]string{{"Esc", "退出全屏/关闭抽屉"}, {"Ctrl+T", "新标签页"}, {"Ctrl+W", "关闭标签页"}, {"Ctrl+Shift+T", "恢复已关标签"}, {"Ctrl+1", "返回浏览页"}}...)
			for i := 0; i < len(shortcuts); i += 2 {
				ui.Row().Style(s.Width(s.Fill), s.Padding(8, 16), s.Gap(12)).Children(func() {
					for _, pair := range shortcuts[i:min(i+2, len(shortcuts))] {
						ui.Row().Style(s.Width(0), s.Grow(1), s.Gap(10)).Children(func() {
							ui.Text(pair[0]).Style(theme.Caption, theme.Tabular, s.FontWeight(600), s.TextColor(p.Text), s.Padding(3, 8), s.Radius(theme.RadiusXS), s.BorderWidth(1), s.BorderColor(p.Hairline), s.Background(p.RailBg))
							ui.Text(pair[1]).Style(theme.Body, s.TextColor(p.TextSecondary))
						})
					}
				})
			}
		})
	})
}
