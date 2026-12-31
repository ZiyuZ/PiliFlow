//go:build !release

package app

import (
	"fmt"

	"github.com/ZiyuZ/PiliFlow/internal/dev"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo/ui"
)

func (a *App) watchDevTools() {
	if dev.Enabled() {
		a.watchPlaybackLog()
	}
}

func buildSettingIndex() []settingGroupIndex {
	if !dev.Enabled() {
		return nil
	}
	return []settingGroupIndex{{8, "开发工具", "播放诊断记录|卡顿|日志|掉帧|CPU,组件预览"}}
}

func (a *App) devSettings(group func(string, func())) {
	if !dev.Enabled() {
		return
	}
	group("开发工具", func() {
		a.settingRow("播放诊断记录", "在内存中保留最近约 2 分钟的记录和最近一次卡顿前后的数据，仅导出时写入文件", func() {
			ui.Button("导出记录").OnClick(a.exportPlaybackLog)
		})
		a.settingRow("组件预览", "查看当前主题下的界面组件和交互状态", func() {
			ui.Button("打开预览").OnClick(func() { a.selectPage(tabs.SectionDevPreview) })
		})
	})
}

func (a *App) devMenu(m *w.Menu) {
	if dev.Enabled() {
		m.Item("导出播放诊断…").OnClick(a.exportPlaybackLog)
	}
}

func (a *App) devMetrics(metric func(string, func(player.Diagnostics) string)) {
	if !dev.Enabled() {
		return
	}
	metric("CPU（整机 / 应用）", func(player.Diagnostics) string { return a.playLog.latest.Get().cpu })
	metric("界面响应延迟", func(player.Diagnostics) string {
		load := a.playLog.latest.Get()
		if load.cpu == "" {
			return ""
		}
		return fmt.Sprintf("%d ms", load.delay.Milliseconds())
	})
}
