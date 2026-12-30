package app

import (
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var shortcutActions = [][2]string{
	{"play_pause", "播放 / 暂停"},
	{"seek_back", "快退"},
	{"seek_forward", "快进"},
	{"toggle_rate", "切换原速"}, {"frame_back", "上一帧"},
	{"frame_forward", "下一帧"},
	{"vol_up", "增大音量"},
	{"vol_down", "减小音量"},
	{"fullscreen", "切换全屏"},
	{"drawer", "打开或收起右侧抽屉"},
	{"mute", "静音 / 取消静音"},
	{"audio_mode", "仅音频"},
	{"pip", "画中画"},
	{"bookmark", "添加时间书签"},
	{"screenshot", "截图"},
	{"danmaku", "弹幕"},
}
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

func (a *App) bindShortcut(action string, run func()) {
	ui.DynamicOn(func() ui.Key { return shortcutKeys[a.binding(action)] }, func(key ui.Key) {
		ui.Shortcut(0, key, run)
	})
}

// A menu is rebuilt on each open, so its hints use that moment's bindings.
func (a *App) menuShortcut(action string) string {
	key := ui.Untrack(func() ui.Key { return shortcutKeys[a.binding(action)] })
	return ui.ShortcutText(0, key)
}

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
				for _, pair := range shortcutActions {
					if pair[0] == k {
						a.toast("已与「" + pair[1] + "」交换快捷键")
						break
					}
				}
			}
			break
		}
	}
	keys[action] = name
	a.change(func(c *store.Config) { c.Shortcuts = keys })
}

func (a *App) shortcutSettings(p theme.Palette) {
	for _, pair := range shortcutActions {
		action := pair[0]
		a.settingRow(pair[1], "", func() {
			recording := ui.NewSignal(false)
			button := ui.Button("").Label(pair[1] + "快捷键")
			ui.Watch(button.FocusWithin, func(focused, _ bool) {
				if !focused {
					recording.Set(false)
				}
			})
			// A focused button handles Space and Enter before window shortcuts.
			// Capture on the button itself, only while recording.
			button.OnClick(func() {
				button.Focus(ui.FocusOptions{PreventScroll: true})
				recording.Set(true)
			}).OnKey(func(e ui.KeyEvent) bool {
				if !recording.Peek() || e.Mods != 0 {
					return false
				}
				if e.Key == ui.KeyEscape {
					recording.Set(false)
					return true
				}
				for name, key := range shortcutKeys {
					if e.Key == key {
						if !e.Repeat {
							recording.Set(false)
							a.bind(action, name)
						}
						return true
					}
				}
				return false
			}).Children(func() {
				ui.Text(func() string {
					if recording.Get() {
						return "按下新快捷键，Esc 取消"
					}
					return a.binding(action)
				})
			})
		})
	}
	a.markSetting(w.SettingsAction("恢复默认快捷键", w.ConfirmDialog(p, "恢复默认快捷键", "所有播放快捷键都将恢复默认，自定义按键会被覆盖。", func() {
		a.change(func(c *store.Config) { c.Shortcuts = store.DefaultShortcuts() })
	})), "恢复默认快捷键", false)
}

func globalShortcuts(p theme.Palette) {
	shortcuts := [][2]string{{"Esc", "退出全屏 / 收起抽屉"}, {"Ctrl+T", "新标签页"}, {"Home", "回到顶部"}, {"Ctrl+V", "打开剪贴板中的链接"}, {"Ctrl+W", "关闭标签页"}, {"Ctrl+Shift+T", "恢复最近关闭的标签页"}, {"Ctrl+K", "快捷搜索与跳转"}, {"Ctrl+Tab / Ctrl+Shift+Tab", "下一个 / 上一个标签页"}, {"Ctrl+1", "返回浏览页"}, {"Ctrl+2–8 / Ctrl+9", "指定位置 / 最后一个标签页"}, {"Ctrl+= / Ctrl+-", "放大 / 缩小界面"}, {"Ctrl+0", "重置界面缩放"}, {"Alt+←", "后退"}, {"Alt+→", "前进"}, {"Ctrl+R / F5", "刷新页面或重新加载视频"}}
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
}
