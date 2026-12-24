package app

import (
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/store"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo/ui"
)

var shortcutActions = [][2]string{{"play_pause", "播放 / 暂停"}, {"seek_back", "快退"}, {"seek_forward", "快进"}, {"vol_up", "增大音量"}, {"vol_down", "减小音量"}, {"fullscreen", "切换全屏"}, {"drawer", "切换抽屉"}, {"mute", "静音"}, {"audio_mode", "仅音频"}, {"pip", "画中画"}, {"screenshot", "截图"}, {"danmaku", "弹幕"}}
var shortcutKeys = func() map[string]ui.Key {
	keys := map[string]ui.Key{"Space": ui.KeySpace, "Left": ui.KeyLeft, "Right": ui.KeyRight, "Up": ui.KeyUp, "Down": ui.KeyDown, "Enter": ui.KeyEnter, ",": ui.KeyComma, ".": ui.KeyPeriod, "[": ui.KeyBracketLeft, "]": ui.KeyBracketRight}
	for i, r := range "ABCDEFGHIJKLMNOPQRSTUVWXYZ" {
		keys[string(r)] = ui.KeyA + ui.Key(i)
	}
	for i, r := range "0123456789" {
		keys[string(r)] = ui.Key0 + ui.Key(i)
	}
	return keys
}()

func (a *App) binding(action string) string {
	name := a.cfg.Get().Shortcuts[action]
	for k := range shortcutKeys {
		if strings.EqualFold(k, name) {
			return k
		}
	}
	return store.DefaultShortcuts()[action]
}

func (a *App) key(action string) ui.Key { return shortcutKeys[a.binding(action)] }

func (a *App) bind(action, name string) {
	if _, ok := shortcutKeys[name]; !ok {
		return
	}
	keys := store.DefaultShortcuts()
	for k := range keys {
		keys[k] = a.binding(k)
	}
	for k, v := range keys {
		if v == name && k != action {
			keys[k] = keys[action]
			if a.toast != nil {
				a.toast("已交换重复的快捷键")
			}
			break
		}
	}
	keys[action] = name
	a.change(func(c *store.Config) { c.Shortcuts = keys })
}

func (a *App) shortcutSettings() {
	capture := ui.NewSignal("")
	ui.DynamicOn(capture.Get, func(action string) {
		if action == "" {
			return
		}
		ui.Shortcut(0, ui.KeyEscape, func() { capture.Set("") })
		for name, key := range shortcutKeys {
			ui.Shortcut(0, key, func() { a.bind(action, name); capture.Set("") })
		}
	})
	for _, pair := range shortcutActions {
		action := pair[0]
		w.SettingsRow(pair[1], "", func() {
			ui.Button("").Label(pair[1] + "快捷键").OnClick(func() { capture.Set(action) }).Children(func() {
				ui.Text(func() string {
					if capture.Get() == action {
						return "请按键… Esc 取消"
					}
					return a.binding(action)
				})
			})
		})
	}
	ui.Button("恢复默认快捷键").OnClick(func() { capture.Set(""); a.change(func(c *store.Config) { c.Shortcuts = store.DefaultShortcuts() }) })
}
