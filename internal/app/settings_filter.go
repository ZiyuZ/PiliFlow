package app

import (
	"fmt"
	"regexp"
	"slices"

	"github.com/ZiyuZ/PiliFlow/internal/filter"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) filterSettings(p theme.Palette, group func(string, func())) {
	ui.Text("支持普通关键词（不区分大小写）或 /正则表达式/。手动屏蔽的视频和 UP 主始终隐藏。").Style(theme.Caption, s.Padding(12), s.Width(s.Fill), s.Background(p.AccentSoft), s.TextColor(p.AccentText), s.Radius(theme.RadiusSM))
	group("生效范围", func() {
		a.settingsToggle("首页推荐", "", func(c *store.Config) *bool { return &c.Filter.Scopes.Home })
		a.settingsToggle("热门榜单", "", func(c *store.Config) *bool { return &c.Filter.Scopes.Hot })
		a.settingsToggle("搜索结果", "", func(c *store.Config) *bool { return &c.Filter.Scopes.Search })
		a.settingsToggle("相关推荐", "", func(c *store.Config) *bool { return &c.Filter.Scopes.Related })
		a.settingsToggle("动态流", "", func(c *store.Config) *bool { return &c.Filter.Scopes.Dynamic })
		a.settingsToggle("评论区", "", func(c *store.Config) *bool { return &c.Filter.Scopes.Comments })
	})
	group("视频过滤", func() {
		intSlider(a, p, "首页最低点赞率", "隐藏点赞数占播放量比例低于此值的推荐，缺少数据时保留", w.SliderInputOptions{Max: 20, Step: 1, Unit: "%", ZeroLabel: "不限"}, func(c *store.Config) *int { return &c.Filter.HomeMinLikePct })
		intSlider(a, p, "隐藏过短视频（秒）", "", w.SliderInputOptions{Max: 600, Step: 10, ZeroLabel: "不限"}, func(c *store.Config) *int { return &c.Filter.MinDurationSec })
		intSlider(a, p, "隐藏过长视频（分钟）", "", w.SliderInputOptions{Max: 240, Step: 5, ZeroLabel: "不限"}, func(c *store.Config) *int { return &c.Filter.MaxDurationMin })
		a.filterRules(p, "标题关键词黑名单", "", func(f *store.FilterConfig) *[]string { return &f.BlockedKeywords }, false)
		a.filterRules(p, "标题关键词白名单", "命中后跳过关键词、UP 主名称、时长和点赞率规则", func(f *store.FilterConfig) *[]string { return &f.WhitelistKeywords }, false)
		a.filterRules(p, "UP 主名称规则", "", func(f *store.FilterConfig) *[]string { return &f.BlockedAuthorRules }, false)
		a.authorChips(p, "已屏蔽 UP 主", videoAuthors)
		a.filterRules(p, "已屏蔽视频（BV 号）", "", func(f *store.FilterConfig) *[]string { return &f.BlockedBVIDs }, true)
	})
	group("评论过滤", func() {
		intSlider(a, p, "最低用户等级", "", w.SliderInputOptions{Max: 6, Step: 1, Unit: "级", ZeroLabel: "不限"}, func(c *store.Config) *int { return &c.Filter.CommentMinLevel })
		a.settingsToggle("隐藏带图评论", "", func(c *store.Config) *bool { return &c.Filter.CommentHidePictures })
		a.filterRules(p, "评论关键词黑名单", "", func(f *store.FilterConfig) *[]string { return &f.CommentBlockKeywords }, false)
		a.authorChips(p, "已屏蔽评论用户", commentUsers)
		sample := ui.NewSignal("")
		a.settingRow("试用评论关键词", "模拟 6 级用户发布的纯文字评论，仅在本地匹配", func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.TextInput(sample).Label("试用评论关键词").Placeholder("输入一段评论").Style(s.Width(186))
				ui.Text(func() string {
					if sample.Get() == "" {
						return ""
					}
					if a.filterEngine().MatchComment(filter.CommentInput{AuthorLevel: 6, Content: sample.Get()}) {
						return "会屏蔽"
					}
					return "会显示"
				}).Style(theme.Caption, s.TextColor(p.AccentText))
			})
		})
	})
	group("动态过滤", func() {
		a.settingsToggle("隐藏转发动态", "", func(c *store.Config) *bool { return &c.Filter.DynamicHideForward })
		a.settingsToggle("隐藏纯图文动态", "", func(c *store.Config) *bool { return &c.Filter.DynamicHideImages })
		a.filterRules(p, "动态关键词黑名单", "", func(f *store.FilterConfig) *[]string { return &f.DynamicBlockKeywords }, false)
		a.authorChips(p, "动态屏蔽 UP 主", dynamicAuthors)
	})
}

var validBV = regexp.MustCompile("(?i)^BV[0-9a-z]{10}$")

func (a *App) filterRules(p theme.Palette, title, desc string, field func(*store.FilterConfig) *[]string, bv bool) {
	filterChips(a, p, title, desc, field, func(v string) string { return v }, func(v string) string {
		if bv {
			if !validBV.MatchString(v) {
				return "请输入有效的 12 位 BV 号"
			}
			v = "BV" + v[2:]
		} else if err := filter.ValidateRule(v); err != nil {
			return "正则表达式无效 · " + err.Error()
		}
		a.change(func(c *store.Config) { addUnique(field(&c.Filter), v) })
		return ""
	})
}

func (a *App) authorChips(p theme.Palette, title string, field authorField) {
	filterChips(a, p, title, "", field, func(u store.BlockedAuthor) string {
		if u.Name != "" {
			return u.Name
		}
		return fmt.Sprintf("UID %d", u.MID)
	}, nil)
}

func filterChips[T comparable](a *App, p theme.Palette, title, desc string, field func(*store.FilterConfig) *[]T, label func(T) string, insert func(string) string) {
	values := func() []T { f := a.cfg.Get().Filter; return *field(&f) }
	remove := func(value *T) {
		a.change(func(c *store.Config) {
			list := field(&c.Filter)
			if value == nil {
				*list = nil
				return
			}
			*list = slices.DeleteFunc(slices.Clone(*list), func(v T) bool { return v == *value })
		})
	}
	w.TagRuleEditor(p, title, desc, values, label, insert, remove)
}
