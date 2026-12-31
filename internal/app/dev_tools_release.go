//go:build release

package app

import (
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/player"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
)

// Release builds have no recorder storage, sampling or developer UI.
const tracePlayback = false

type playbackLog struct{}

func (*playbackLog) finishDanmakuDraw(time.Time) {}

func (a *App) watchDevTools() {}
func buildSettingIndex() []settingGroupIndex {
	return []settingGroupIndex{{9, "软件更新", "启动时自动检查更新,接收预发布版本|Beta,同时检查播放引擎更新|libmpv"}}
}
func (a *App) devSettings(func(string, func()))                         {}
func (a *App) devMenu(*w.Menu)                                          {}
func (a *App) devMetrics(func(string, func(player.Diagnostics) string)) {}
