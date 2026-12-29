package app

import (
	"fmt"
	"slices"

	"github.com/ZiyuZ/PiliFlow/internal/sponsorblock"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Use the same legend in the editor, the skip prompt and the timeline.
var communityKinds = map[string]struct {
	name  string
	color s.Color
}{
	"sponsor":              {"赞助广告", s.Hex("#43CE82")},
	"selfpromo":            {"自我推广", s.Hex("#F4C044")},
	"interaction":          {"三连提醒", s.Hex("#BB8CFF")},
	"intro":                {"片头与过场", s.Hex("#52C9F5")},
	"outro":                {"片尾与鸣谢", s.Hex("#687DFF")},
	"preview":              {"回顾与预告", s.Hex("#EF75C0")},
	"padding":              {"黑屏与填充", s.Hex("#A2B3C4")},
	"filler":               {"离题闲聊", s.Hex("#FF8E52")},
	"music_offtopic":       {"音乐视频中的非音乐部分", s.Hex("#2EC7B8")},
	sponsorblock.Highlight: {"精彩时刻", s.Hex("#FF5367")},
}

func (a *App) communitySettings(p theme.Palette) {
	a.settingsToggle("启用社区空降", "向 bsb.prts.cc 发送视频 BV 号查询标注。无痕模式下不查询。", func(c *store.Config) *bool { return &c.Player.CommunitySkip })
	conditionalSettings(func() bool { return a.cfg.Get().Player.CommunitySkip }, func() { a.communityOptions(p) })
}

func (a *App) communityOptions(p theme.Palette) {
	open := ui.NewSignal(false)
	a.settingRow("自动跳过", "进度条用不同颜色区分类别，鼠标悬停可查看详情", func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Text(func() string {
				return fmt.Sprintf("已选 %d 类", len(a.cfg.Get().Player.CommunityAuto))
			}).Style(theme.Caption, s.TextColor(p.TextMuted))
			ui.Button("选择分类").Label("选择空降分类").OnClick(func() { open.Set(true) })
		})
	})
	w.DialogFrame(p, open, "空降分类设置", 472, 8, func(panel ui.Element, p theme.Palette) {
		panel.Style(s.MaxHeight(s.Percent(94)), s.TextColor(p.Text))
		w.DialogTitle("自动跳过的片段", "关闭空降分类", func() { open.Set(false) }, func() {
			ui.Button("恢复默认").Label("恢复默认空降分类").OnClick(func() {
				a.change(func(c *store.Config) {
					d := store.DefaultConfig().Player
					c.Player.CommunityAuto, c.Player.CommunityPrompt, c.Player.CommunityHighlights = d.CommunityAuto, d.CommunityPrompt, d.CommunityHighlights
				})
			})
		})
		ui.Text("自动跳过勾选的片段。其他片段仍会标在进度条上。").Style(theme.Caption, s.Width(s.Fill), s.TextColor(p.TextMuted))
		ui.ScrollView().Style(s.Width(s.Fill), s.MinHeight(0), s.Shrink(1), s.PaddingRight(8)).Children(func() {
			row := func(id, label string, read func() bool, write func(*store.PlayerConfig, bool)) {
				ui.Row().Style(s.Height(36), s.Width(s.Fill), s.Padding(0, 8), s.Gap(10), s.Align(s.Center), theme.HoverMotion(), s.Radius(theme.RadiusSM), s.Hover(s.Background(p.TabHoverBg))).Children(func() {
					if id != "" {
						ui.Box().Style(s.Size(10), s.Radius(theme.RadiusPill), s.Background(communityKinds[id].color))
					}
					ui.Text(label).Style(theme.Body, s.Grow(1), s.TextColor(p.Text))
					on := ui.NewSignal(ui.Untrack(read))
					ui.Watch(read, func(v, _ bool) { on.Set(v) })
					ui.Switch(on, "").Label(label).OnChange(func() { a.change(func(c *store.Config) { write(&c.Player, on.Peek()) }) })
				})
			}
			for _, id := range sponsorblock.Skippable {
				row(id, communityKinds[id].name, func() bool { return slices.Contains(a.cfg.Get().Player.CommunityAuto, id) }, func(c *store.PlayerConfig, on bool) {
					if on {
						c.CommunityAuto = append(c.CommunityAuto, id)
					} else {
						c.CommunityAuto = slices.DeleteFunc(c.CommunityAuto, func(key string) bool { return key == id })
					}
				})
			}
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.Hairline), s.Margin(6, 0))
			row(sponsorblock.Highlight, "标记精彩时刻", func() bool { return a.cfg.Get().Player.CommunityHighlights }, func(c *store.PlayerConfig, on bool) { c.CommunityHighlights = on })
			row("", "为未自动跳过的片段显示跳过按钮", func() bool { return a.cfg.Get().Player.CommunityPrompt }, func(c *store.PlayerConfig, on bool) { c.CommunityPrompt = on })
		})
	})
}
