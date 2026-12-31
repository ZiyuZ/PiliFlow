package app

import (
	"fmt"

	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/ZiyuZ/PiliFlow/internal/version"
	"github.com/egoist/mygo/ui"
)

func (a *App) developerMode() bool { return a.cfg.Get().DeveloperMode }

func (a *App) recordingEnabled() bool {
	c := a.cfg.Get()
	return c.DeveloperMode && c.RecordPlayback
}

func (a *App) watchDevTools() {
	a.playLog.latest = ui.NewSignal(playbackLoad{})
	ui.Watch(a.developerMode, func(on, _ bool) {
		if !on {
			a.playLog = playbackLog{latest: a.playLog.latest}
			a.playLog.latest.Set(playbackLoad{})
			return
		}
		ui.Watch(func() bool { return a.cfg.Get().RecordPlayback }, func(record, _ bool) {
			a.playLog.latest.Set(playbackLoad{})
			if record {
				a.watchPlaybackLog()
			}
		})
	})
}

func buildSettingIndex() []settingGroupIndex {
	if version.Development {
		return nil
	}
	return []settingGroupIndex{{9, "软件更新", "启动时自动检查更新,接收预发布版本|Beta,同时检查播放引擎更新|libmpv"}}
}

func (a *App) devSettings(group func(string, func())) {
	group("开发工具", func() {
		a.settingsToggle("开发者模式", "启用运行诊断、组件预览和本地视频入口。关闭后清空内存记录，保留已保存的文件", func(c *store.Config) *bool { return &c.DeveloperMode })
		conditionalSettings(a.developerMode, func() {
			a.settingsToggle("记录运行诊断", "保留最近约 2 分钟的播放数据，遇到卡顿、长时间等待、播放或更新失败时自动保存到本地", func(c *store.Config) *bool { return &c.RecordPlayback })
			a.settingRow("异常记录", "保留最近 10 份 CSV 文件，不会自动上传。反馈时可手动附上对应时间的文件", func() {
				ui.Button("打开目录").Disabled(a.path == "").OnClick(a.openIncidents)
			})
			a.settingRow("导出播放诊断", "CSV 文件直接保存到系统下载目录，不含视频标题、链接或账号凭据", func() {
				ui.Button("导出 CSV").OnClick(a.exportPlaybackLog)
			})
			a.settingRow("组件预览", "查看当前主题下的界面组件和交互状态", func() {
				ui.Button("打开预览").OnClick(func() { a.selectPage(tabs.SectionDevPreview) })
			})
		})
	})
}

func (a *App) devMenu(m *w.Menu) {
	if a.cfg.Peek().DeveloperMode {
		m.Item("导出播放诊断…").OnClick(a.exportPlaybackLog)
	}
}

func (a *App) devMetrics(metric func(string, func(player.Diagnostics) string)) {
	ui.Show(a.recordingEnabled, func() {
		metric("CPU（整机 / 应用）", func(player.Diagnostics) string {
			cpu := a.playLog.latest.Get().cpu
			if cpu.system == "" {
				return ""
			}
			return cpu.system + "% / " + cpu.app + "%"
		})
		metric("GPU（整卡 / 应用）", func(player.Diagnostics) string {
			g := a.playLog.latest.Get().gpu
			if g.busy == "" {
				return ""
			}
			if g.app == "" {
				return g.busy + "% / —"
			}
			return g.busy + "% / " + g.app + "%"
		})
		metric("界面响应延迟", func(player.Diagnostics) string {
			load := a.playLog.latest.Get()
			if load.delayAt.IsZero() && load.cpu.system == "" {
				return ""
			}
			return fmt.Sprintf("%d ms", load.delay.Milliseconds())
		})
	})
}
