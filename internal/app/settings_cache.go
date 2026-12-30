package app

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/netimage"
)

func imageCacheSize() string {
	root, err := mygo.App.Path(mygo.PathCache)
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
	return cacheSizeLabel(total)
}

func cacheSizeLabel(total int64) string {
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

func (a *App) cacheSettings(p theme.Palette, group func(string, func())) {
	ctx := ui.Current()
	usage := func(label func() string, busy func() bool, clear func()) {
		ui.Text(label).Style(theme.Caption, theme.Tabular, s.TextColor(p.TextSecondary))
		ui.Button("清理缓存").Disabled(busy).OnClick(clear)
	}
	group("视频缓存与预加载", func() {
		settingSelect(a, p, "视频缓存上限", "所有点播标签页共享，优先保留最近播放的片段", []string{"关闭", "128 MB", "256 MB", "512 MB", "1 GB", "2 GB"}, store.VideoCacheLimitsMB, func(c *store.Config) *int { return &c.Player.VideoCacheMB })
		conditionalSettings(func() bool { return a.cfg.Get().Player.VideoCacheMB > 0 }, func() {
			settingSelect(a, p, "视频预加载", "智能模式只预载下一条，预载全部标签页会消耗更多流量", []string{"关闭", "智能", "全部标签页"}, []string{"off", "smart", "all"}, func(c *store.Config) *string { return &c.Player.VideoPreload })
		})
		a.settingRow("视频缓存占用", "仅清理共享的音视频片段，正在播放的视频会继续缓冲", func() {
			// Sample only while this page is mounted. Decoder reads never signal the UI.
			used := ui.NewSignal(a.media.pool.Bytes())
			busy := ui.NewSignal(false)
			var tick, stop func()
			tick = func() {
				used.Set(a.media.pool.Bytes())
				stop = ctx.After(time.Second, tick)
			}
			stop = ctx.After(time.Second, tick)
			mounted := true
			ui.OnCleanup(func() { mounted = false; stop() })
			usage(func() string { return "内存 " + cacheSizeLabel(used.Get()) }, func() bool { return busy.Get() || used.Get() == 0 }, func() {
				a.media.stopPreload()
				pool := a.media.pool
				busy.Set(true)
				go func() {
					pool.Clear()
					ctx.Post(func() {
						if !mounted {
							return
						}
						busy.Set(false)
						used.Set(a.media.pool.Bytes())
						if a.media.pool == pool {
							ctx.Toast("已清理视频缓存")
						}
					})
				}()
			})
		})
	})
	group("图片缓存", func() {
		size := ui.NewSignal("正在计算…")
		busy := ui.NewSignal(false)
		var revision int
		ui.OnCleanup(func() { revision++ })
		scan := func(clear bool) {
			revision++
			key := revision
			if clear {
				a.imageCache.Clear()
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
		settingSelect(a, p, "图片查看器缓存上限", "仅限制查看器的内存占用。关闭查看器 30 分钟后自动释放", []string{"128 MB", "256 MB", "512 MB", "1 GB", "2 GB", "4 GB", "不限"}, store.ImageCacheLimitsMB, func(c *store.Config) *int { return &c.ImageCacheMB })
		a.settingRow("图片缓存占用", "清理查看器和缩略图缓存，保留已保存的图片", func() {
			usage(func() string { return "查看器 " + cacheSizeLabel(a.imageCache.Bytes()) + " · 磁盘 " + size.Get() }, busy.Get, func() { scan(true) })
		})
	})
}
