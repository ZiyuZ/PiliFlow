package app

import (
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/filter"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) filterSettings(p theme.Palette, group func(string, func())) {
	ui.Text("在「管理」中添加关键词或正则表达式。手动屏蔽的视频和 UP 主优先于白名单。").Style(theme.Caption, s.Padding(12), s.Width(s.Fill), s.Background(p.AccentSoft), s.TextColor(p.AccentText), s.Radius(theme.RadiusSM))
	group("生效范围", func() {
		a.settingsToggle("首页推荐", "", func(c *store.Config) *bool { return &c.Filter.Scopes.Home })
		a.settingsToggle("热门榜单", "", func(c *store.Config) *bool { return &c.Filter.Scopes.Hot })
		a.settingsToggle("搜索结果", "", func(c *store.Config) *bool { return &c.Filter.Scopes.Search })
		a.settingsToggle("相关推荐", "", func(c *store.Config) *bool { return &c.Filter.Scopes.Related })
		a.settingsToggle("动态流", "", func(c *store.Config) *bool { return &c.Filter.Scopes.Dynamic })
		a.settingsToggle("评论区", "", func(c *store.Config) *bool { return &c.Filter.Scopes.Comments })
	})
	group("视频过滤", func() {
		a.settingsToggle("首页豁免已关注的 UP 主", "登录后按批次确认关注关系。手动屏蔽和隐藏已看完仍生效", func(c *store.Config) *bool { return &c.Filter.HomeExemptFollowing })
		a.filterRules(p, "首页分区过滤", "按分区名称屏蔽。设置规则后按批次补充分区信息，缺少信息时保留", func(f *store.FilterConfig) *[]string { return &f.HomeRegions }, nil)
		intSlider(a, p, "首页最低播放量", "不影响缺少播放数据的视频", w.SliderInputOptions{Max: 1000000, Step: 100, ZeroLabel: "不限"}, func(c *store.Config) *int { return &c.Filter.HomeMinViews })
		intSlider(a, p, "首页最低点赞率", "隐藏点赞率低于此值的推荐视频。缺少点赞数或播放量时保留。", w.SliderInputOptions{Max: 20, Step: 1, Unit: "%", ZeroLabel: "不限"}, func(c *store.Config) *int { return &c.Filter.HomeMinLikePct })
		intSlider(a, p, "隐藏过短视频（秒）", "", w.SliderInputOptions{Max: 600, Step: 10, ZeroLabel: "不限"}, func(c *store.Config) *int { return &c.Filter.MinDurationSec })
		intSlider(a, p, "隐藏过长视频（分钟）", "", w.SliderInputOptions{Max: 240, Step: 5, ZeroLabel: "不限"}, func(c *store.Config) *int { return &c.Filter.MaxDurationMin })
		a.filterRules(p, "标题关键词黑名单", "", func(f *store.FilterConfig) *[]string { return &f.BlockedKeywords }, nil)
		a.filterRules(p, "标题关键词白名单", "标题符合白名单时，忽略自动过滤规则", func(f *store.FilterConfig) *[]string { return &f.WhitelistKeywords }, nil)
		a.filterRules(p, "UP 主名称规则", "", func(f *store.FilterConfig) *[]string { return &f.BlockedAuthorRules }, nil)
		a.authorRules(p, "已屏蔽 UP 主", videoAuthors)
		a.videoRules(p)
	})
	group("评论过滤", func() {
		a.settingsToggle("折叠已屏蔽评论", "开启后可点击提示临时展开评论。关闭后直接隐藏已屏蔽的评论。", func(c *store.Config) *bool { return &c.Navigation.FoldFiltered })
		intSlider(a, p, "最低用户等级", "", w.SliderInputOptions{Max: 6, Step: 1, Unit: "级", ZeroLabel: "不限"}, func(c *store.Config) *int { return &c.Filter.CommentMinLevel })
		a.settingsToggle("隐藏带图评论", "", func(c *store.Config) *bool { return &c.Filter.CommentHidePictures })
		a.filterRules(p, "评论关键词黑名单", "", func(f *store.FilterConfig) *[]string { return &f.CommentBlockKeywords }, a.previewComment)
		a.authorRules(p, "已屏蔽评论用户", commentUsers)
	})
	group("动态过滤", func() {
		a.settingsToggle("隐藏转发动态", "", func(c *store.Config) *bool { return &c.Filter.DynamicHideForward })
		a.settingsToggle("隐藏纯图文动态", "", func(c *store.Config) *bool { return &c.Filter.DynamicHideImages })
		a.filterRules(p, "动态关键词黑名单", "", func(f *store.FilterConfig) *[]string { return &f.DynamicBlockKeywords }, nil)
		a.authorRules(p, "动态屏蔽 UP 主", dynamicAuthors)
	})
}

var validBV = regexp.MustCompile("(?i)^BV[0-9a-z]{10}$")

func ruleProblem(err error) string {
	var detail *syntax.Error
	if errors.As(err, &detail) {
		switch detail.Code {
		case syntax.ErrMissingBracket:
			return "正则表达式缺少右方括号 ]"
		case syntax.ErrMissingParen, syntax.ErrUnexpectedParen:
			return "正则表达式中的圆括号不匹配"
		case syntax.ErrTrailingBackslash, syntax.ErrInvalidEscape:
			return "正则表达式中有无效的转义符"
		case syntax.ErrInvalidRepeatOp, syntax.ErrInvalidRepeatSize, syntax.ErrMissingRepeatArgument:
			return "请检查正则表达式的重复符号或次数"
		}
	}
	return "正则表达式无效，请检查输入"
}

func (a *App) previewComment(sample string) string {
	if !a.cfg.Get().Filter.Scopes.Comments {
		return "评论过滤已关闭，这条评论会正常显示"
	}
	if sample == "" {
		return "按 6 级用户的纯文字评论预览，仅在本机处理，不会发布"
	}
	if a.filterEngine().MatchComment(filter.CommentInput{AuthorLevel: 6, Content: sample}) {
		return "这条评论会被屏蔽"
	}
	return "这条评论会正常显示"
}

func filterList[T comparable](a *App, field func(*store.FilterConfig) *[]T) w.RuleEditor[T] {
	return w.RuleEditor[T]{
		Unit:   "条",
		Values: func() []T { f := a.cfg.Get().Filter; return *field(&f) },
		Remove: func(value *T) {
			a.change(func(c *store.Config) { removeRule(field(&c.Filter), value) })
		},
	}
}

func removeRule[T comparable](list *[]T, value *T) {
	if value == nil {
		*list = nil
		return
	}
	*list = slices.DeleteFunc(*list, func(v T) bool { return v == *value })
}

func (a *App) filterRules(p theme.Palette, title, desc string, field func(*store.FilterConfig) *[]string, preview func(string) string) {
	e := filterList(a, field)
	e.Placeholder = "输入关键词，按回车添加"
	e.Preview = preview
	e.Regex = filter.IsRegexRule
	e.Label = func(v string) string {
		if filter.IsRegexRule(v) {
			return v[1 : len(v)-1]
		}
		return v
	}
	e.Insert = func(v string, regex bool) string {
		if regex && !filter.IsRegexRule(v) {
			v = "/" + v + "/"
		}
		if err := filter.ValidateRule(v); err != nil {
			return ruleProblem(err)
		}
		return a.insertFilter(field, v)
	}
	a.settingRow(title, desc, func() { e.Manage(p, title) })
}

func (a *App) insertFilter(field func(*store.FilterConfig) *[]string, v string) string {
	cfg := a.cfg.Peek().Filter
	if slices.ContainsFunc(*field(&cfg), func(s string) bool { return strings.EqualFold(s, v) }) {
		return "这条规则已存在"
	}
	a.change(func(c *store.Config) { list := field(&c.Filter); *list = append(*list, v) })
	return ""
}

func (a *App) videoRules(p theme.Palette) {
	const title = "已屏蔽视频（BV 号）"
	field := func(f *store.FilterConfig) *[]string { return &f.BlockedBVIDs }
	e := filterList(a, field)
	e.Unit = "个"
	e.Label = func(v string) string { return v }
	e.Placeholder = "输入 BV 号，按回车添加"
	e.Insert = func(v string, _ bool) string {
		if !validBV.MatchString(v) {
			return "请输入有效的 12 位 BV 号"
		}
		return a.insertFilter(field, "BV"+v[2:])
	}
	a.settingRow(title, "", func() { e.Manage(p, title) })
}

func (a *App) authorRules(p theme.Palette, title string, field authorField) {
	e := filterList(a, field)
	e.Unit = "人"
	e.Hint = "在视频、动态或评论中屏蔽用户后，可在这里解除屏蔽。"
	e.Label = func(u store.BlockedAuthor) string {
		if u.Name != "" && u.MID > 0 {
			return fmt.Sprintf("%s · UID %d", u.Name, u.MID)
		}
		if u.Name != "" {
			return u.Name
		}
		return fmt.Sprintf("UID %d", u.MID)
	}
	a.settingRow(title, "", func() { e.Manage(p, title) })
}

func (a *App) danmakuRuleSettings(p theme.Palette) {
	const title = "本地屏蔽规则"
	type rule struct {
		text  string
		regex bool
	}
	lastRegex := ui.NewSignal(false)
	e := w.RuleEditor[rule]{
		Unit: "条", Placeholder: "输入弹幕关键词，按回车添加",
		Values: func() []rule {
			cfg := a.cfg.Get()
			items := make([]rule, 0, len(cfg.Player.DanmakuBlockKeywords)+len(cfg.Player.DanmakuBlockRegex))
			// The editor shows the end of the list first.
			last := lastRegex.Get()
			for _, regex := range []bool{!last, last} {
				for _, v := range *danmakuRules(&cfg, regex) {
					items = append(items, rule{v, regex})
				}
			}
			return items
		},
		Label: func(v rule) string { return v.text },
		Regex: func(v rule) bool { return v.regex },
		Insert: func(v string, regex bool) string {
			cfg := a.cfg.Peek()
			if slices.Contains(*danmakuRules(&cfg, regex), v) {
				return "这条规则已存在"
			}
			if err := a.addDanmakuRule(v, regex); err != nil {
				return ruleProblem(err)
			}
			lastRegex.Set(regex)
			return ""
		},
		Remove: func(v *rule) {
			a.change(func(c *store.Config) {
				if v == nil {
					c.Player.DanmakuBlockKeywords = nil
					c.Player.DanmakuBlockRegex = nil
					return
				}
				removeRule(danmakuRules(c, v.regex), &v.text)
			})
		},
	}
	a.settingRow(title, "按关键词或正则表达式屏蔽弹幕", func() { e.Manage(p, title) })
	clearSenders := w.ConfirmDialog(p, "清空名单", "将清空本机的弹幕发送者屏蔽名单。云端规则不受影响。", func() {
		a.change(func(c *store.Config) { c.Player.DanmakuBlockUsers = nil })
	})
	a.settingRow("已屏蔽发送者", "在弹幕列表中右键屏蔽发送者", func() {
		count := func() int { return len(a.cfg.Get().Player.DanmakuBlockUsers) }
		ui.Text(func() string { return fmt.Sprintf("%d 人", count()) }).Style(theme.Caption, theme.Tabular, s.TextColor(p.TextMuted))
		ui.Button("清空").Label("清空已屏蔽发送者").Disabled(func() bool { return count() == 0 }).OnClick(clearSenders)
	})
}

func (a *App) cloudRuleSettings(p theme.Palette) {
	a.settingsToggle("使用云端屏蔽规则", "读取哔哩哔哩账号的弹幕规则，与本地规则一起使用", func(c *store.Config) *bool { return &c.Player.DanmakuCloud })
	conditionalSettings(func() bool { return a.cfg.Get().Player.DanmakuCloud }, func() {
		ui.DynamicOn(func() bool { return a.auth.Get().IsSignedIn() }, func(signed bool) {
			if !signed {
				a.settingRow("云端规则", "登录后自动加载", func() {
					ui.Button("立即登录").OnClick(func() { a.loginOpen.Set(true) })
				})
				return
			}
			ui.DynamicOn(a.cloudSync.Get, func(state cloudSyncState) {
				rules := a.cloudRules.Peek()
				count := 0
				if rules != nil {
					count = rules.Count()
				}
				status, action := "尚未加载", "刷新"
				switch {
				case state.loading:
					status = "正在加载云端规则…"
				case state.failed:
					action = "重试"
					status = "刷新失败，当前仅使用本地规则"
					if rules != nil {
						status = fmt.Sprintf("刷新失败，继续使用上次的 %d 条规则", count)
					}
				case !state.updated.IsZero():
					status = state.updated.Format("15:04:05") + " 已刷新 · " + fmt.Sprint(count) + " 条规则"
					if count == 0 {
						status = state.updated.Format("15:04:05") + " 已刷新 · 云端暂无规则"
					}
				}
				a.settingRow("云端规则", status, func() {
					if state.loading {
						ui.Spinner().Label("正在刷新云端规则").Style(s.Size(18), s.TextColor(p.AccentText))
						ui.Button("刷新中").Disabled(func() bool { return true })
						return
					}
					w.ActionButton(ui.Button(""), w.RefreshCw, action).Label(action + "云端屏蔽规则").OnClick(func() { a.refreshCloudRules(true) })
				})
			})
		})
	})
}
