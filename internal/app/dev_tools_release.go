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

func (a *App) watchDevTools()                                           {}
func devSettingIndex() []settingGroupIndex                              { return nil }
func (a *App) devSettings(func(string, func()))                         {}
func (a *App) devMenu(*w.Menu)                                          {}
func (a *App) devMetrics(func(string, func(player.Diagnostics) string)) {}
