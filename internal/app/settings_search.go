package app

import (
	"strings"
	"sync"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/text/encoding/simplifiedchinese"
)

type settingHit struct {
	page                 int
	group, query, target string
}

// Titles match the rendered rows. Aliases after | make common search terms
// discoverable without mounting inactive pages or starting their requests.
type settingGroupIndex struct {
	page        int
	group, rows string
}

var settingIndex = append([]settingGroupIndex{
	{0, "主题与显示", "主题|深色|浅色,主题强调色|主题色,界面缩放,性能模式,减少动效"},
	{0, "界面材质", "材质|玻璃|磨砂|纯净,效果强度|玻璃强度"},
	{0, "导航与页面", "导航栏|侧边栏|自定义排序|消息角标|数字气泡|未读消息|数字角标,首页分区,首页视频卡片"},
	{0, "内容排版", "内容宽度,内容最大宽度,视频封面大小,封面目标宽度,动态布局|瀑布流,动态卡片样式"},
	{0, "播放器外观", "控制栏样式|悬浮|贴地|贴底|控制栏布局,播放器抽屉页面,控制栏按钮|播放信息|播放模式|自定义|缩放|旋转|" + strings.Join(controlLabels, "|") + ",视频环境光|氛围灯|背光,抽屉默认模式,黑边空间不足时,抽屉主题,抽屉背景不透明度|抽屉不透明度|抽屉透明度"},
	{1, "启动与会话", "启动时恢复上次会话,启动默认页"},
	{1, "标签页布局", "标签栏方向|标签页布局|纵向标签页|横向标签页|垂直标签页|折叠标签栏,显示纵向标签页缩略图|标签页封面|标签页缩略图|纯文字,显示标签页播放进度|标签页进度条|标签栏进度|观看进度|横向滚动条"},
	{1, "标签页打开方式", "在浏览页点击视频,点击 UP 主空间,点击推荐或合集中的视频,后台打开反馈|后台新开"},
	{1, "标签页管理", "新标签页位置|插入位置,关闭标签页后切换到"},
	{1, "浏览体验", "首页推荐接口|推荐来源|推荐流|桌面端|网页端|web|app|手机端,再次点击导航刷新|再次点击侧边栏刷新|重复点击|回到顶部|换一换,折叠连续动态,隐藏已看完的视频,首页封面悬停预览,动态视频悬停预览,直播悬停预览,首页连续观看入口,评论树状显示|楼中楼"},
	{1, "窗口行为", "播放时自动隐藏顶栏,播放时自动隐藏侧边栏,关闭窗口时|托盘"},
	{2, "播放结束后", "播完退出全屏,自动播放下一个视频|顺序连播|推荐连播,连播时如何处理上一标签页|自动关闭|立即关闭|延迟关闭|3 秒后关闭|保留,播完移出稍后再看"},
	{2, "视频源与解码", "默认清晰度|画质,默认播放线路|备用线路|线路|路线|播放渠道|主线路,偏好视频编码,硬件解码|硬解|软解,保持活跃的视频标签页数|保活,画面渲染质量"},
	{2, "播放倍速", "倍速规则|播放策略,记忆播放倍速,长按临时倍速"},
	{2, "音轨与进度条", "偏好音轨|杜比|无损|Hi-Res,进度条缩略图,高能进度条,章节吸附|进度条吸附|章节定位"},
	{2, "画面调节与均衡器", "亮度,对比度,饱和度,锐化,低音 · 120 Hz|音效|EQ,中音 · 1 kHz,高音 · 8 kHz,自动响度均衡|音量标准化,恢复原始画面和声音"},
	{2, "播放策略", "画面比例,自动续播上次观看进度"},
	{2, "后台播放", "后台继续播放音频|后台标签页继续播放音频|后台播放|返回首页,切换视频标签页时保持原视频播放|切换标签页|切换视频标签页|保持播放|后台听歌,后台音量"},
	{2, "字幕", "自动加载字幕|自动字幕|人工字幕|AI 字幕,字幕字号,字幕背景不透明度,字幕底边距"},
	{3, "画面手势与步进", "每次快进或快退|步进|快退步长,每次调节音量|音量步进,单击画面播放或暂停,分区双击|双击全屏|双击快进,拖动画面|拖动进度|拖动音量,滚轮调节音量"},
	{3, "抽屉与控制栏", "鼠标移至右边缘自动呼出抽屉|悬停呼出抽屉,控制栏自动隐藏|控制栏隐藏时间"},
	{3, "自定义播放快捷键", shortcutTitles() + ",恢复默认快捷键"},
	{3, "全局快捷键速查", "|快捷搜索|切换标签|回到顶部"},
	{4, "显示", "开启弹幕,弹幕预设,弹幕不透明度,字号|弹幕字号,字体|弹幕字体,字重|粗体,文字效果|描边|柔影,滚动速度|弹幕速度,显示区域,同屏密度上限"},
	{4, "弹幕合并与空降", "合并重复弹幕|Pakku,合并时间窗口,放大合并后的弹幕,从弹幕和评论中提取空降提示|弹幕空降|语义空降"},
	{4, "屏蔽规则", "避让字幕,使用云端屏蔽规则,云端规则|刷新云端规则,本地屏蔽规则|关键词屏蔽|正则屏蔽,屏蔽顶部弹幕,屏蔽底部弹幕,屏蔽滚动弹幕,已屏蔽发送者"},
	{5, "生效范围", "首页推荐,热门榜单,搜索结果,相关推荐,动态流,评论区"},
	{5, "视频过滤", "首页豁免已关注的 UP 主|关注豁免,首页分区过滤|屏蔽分区,首页最低播放量|播放量过滤,首页最低点赞率|点赞播放比|赞播比,隐藏过短视频（秒）|时长,隐藏过长视频（分钟）|时长,标题关键词黑名单,标题关键词白名单,UP 主名称规则,已屏蔽 UP 主,已屏蔽视频（BV 号）|BV"},
	{5, "评论过滤", "折叠已屏蔽评论,最低用户等级,隐藏带图评论,评论关键词黑名单|预览过滤效果|试用评论关键词,已屏蔽评论用户"},
	{5, "动态过滤", "隐藏转发动态,隐藏纯图文动态,动态关键词黑名单,动态屏蔽 UP 主"},
	{6, "", "|登录|退出|账号|切换|添加账号"},
	{6, "隐私与历史", "无痕模式,上报观看历史"},
	{7, "社区空降助手", "启用社区空降|广告,自动跳过|片段|分类|赞助"},
	{7, "Bangumi 番组计划", "启用 Bangumi|评分|追番,Bangumi 账号|令牌,看完后自动标记"},
	{8, "视频预加载", "视频预加载|视频缓存|视频预载|预加载|预载|智能预加载|全部标签页|续播预载"},
	{8, "图片缓存", "图片查看器缓存上限|图片缓存上限|内存上限|内存缓存|不限,图片缓存占用|封面图片缓存|清理缓存|清理图片缓存|清空缓存|磁盘缓存"},
	{8, "应用数据", "导入与导出|配置迁移|导入配置|导出配置|配置导入|配置导出|备份|恢复配置|快捷键导出|快捷键导入|账号信息,应用数据目录"},
	{8, "播放引擎诊断", "libmpv 版本,播放引擎文件|DLL|下载"},
	{8, "开发工具", "开发者模式|开发模式|本地视频,记录运行诊断|记录播放诊断|卡顿|掉帧|CPU,异常记录|诊断目录|转储|日志,导出播放诊断|日志,组件预览"},
	{9, "", "|版本|项目主页,问题与建议|反馈问题|问题反馈|功能建议|复制版本信息|GitHub|Issue|Bug"},
	{9, "许可与致谢", "|开源|查看许可证"},
}, buildSettingIndex()...)

func shortcutTitles() string {
	var titles []string
	for _, pair := range shortcutActions {
		titles = append(titles, pair[1])
	}
	return strings.Join(titles, ",")
}

func searchKey(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), "")) }

// GB 2312 level-one characters are sorted by pinyin. Index only our fixed
// settings vocabulary, keeping Latin acronyms and alias separators intact.
var settingKeys = sync.OnceValue(func() map[string]string {
	encoder := simplifiedchinese.GBK.NewEncoder()
	// First character for each initial, in GB 2312 order.
	const letters = "abcdefghjklmnopqrstwxyz"
	bounds, _ := encoder.Bytes([]byte("啊芭擦搭蛾发噶哈击喀垃妈拿哦啪期然撒塌挖昔压匝"))
	initial := func(r rune) rune {
		switch r {
		case '长':
			return 'c'
		case '浏':
			return 'l'
		case '渲':
			return 'x'
		}
		if r < 128 {
			return r
		}
		b, err := encoder.Bytes([]byte(string(r)))
		if err != nil || len(b) != 2 || b[0] < 0xb0 || b[0] > 0xd7 || b[1] < 0xa1 {
			return r
		}
		for i := len(letters) - 1; i >= 0; i-- {
			if b[0] > bounds[2*i] || b[0] == bounds[2*i] && b[1] >= bounds[2*i+1] {
				return rune(letters[i])
			}
		}
		return r
	}
	// Resolve polyphones by word rather than changing 字重 or 强调色.
	words := strings.NewReplacer("重复", "cf", "重新", "cx", "调节", "tj", "强调", "qd", "字重", "zz")
	keys := make(map[string]string)
	add := func(text string) {
		key := searchKey(text)
		keys[text] = key + "|" + strings.Map(initial, words.Replace(key))
	}
	for _, page := range settingsPages {
		add(page.title)
	}
	for _, e := range settingIndex {
		add(e.group)
		for row := range strings.SplitSeq(e.rows, ",") {
			add(row)
		}
	}
	return keys
})

func (a *App) settingHint(title string) string {
	c := a.cfg.Get()
	switch {

	case title == "显示纵向标签页缩略图" && c.Appearance.TabLayout != "vertical":
		return "将标签栏方向设为纵向后可调"
	case (title == "记录运行诊断" || title == "异常记录" || title == "导出播放诊断" || title == "组件预览") && !c.DeveloperMode:
		return "请先开启「开发者模式」"
	case (title == "抽屉背景不透明度" || title == "抽屉主题") && theme.Liquid():
		return "切换为磨砂或纯净材质后可调"
	case title == "效果强度" && !theme.Liquid():
		return "启用玻璃材质后可调"
	case title == "视频环境光" && c.Appearance.LiteMode:
		return "关闭性能模式后可调"
	case title == "黑边空间不足时" && c.Player.DrawerMode != "adaptive":
		return "抽屉设为自适应后可调"
	case title == "内容最大宽度" && c.Appearance.ContentWidth != "custom":
		return "内容宽度设为自定义后可调"
	case title == "封面目标宽度" && c.Appearance.CardSize != "custom":
		return "封面大小设为自定义后可调"
	case title == "启动默认页" && c.Navigation.StartupPage == "restore":
		return "关闭「启动时恢复上次会话」后可调"
	case title == "切换视频标签页时保持原视频播放" && !c.Player.BackgroundAudioOnly:
		return "开启「后台继续播放音频」后可调"
	case title == "连播时如何处理上一标签页" && c.Player.AutoPlayNext == "off":
		return "开启「自动播放下一个视频」后可调"
	case title == "上报观看历史" && c.Player.Incognito:
		return "关闭无痕模式后可调"
	case (title == "合并时间窗口" || title == "放大合并后的弹幕") && !c.Player.DanmakuMerge:
		return "开启「合并重复弹幕」后可调"
	case title == "云端规则" && !c.Player.DanmakuCloud:
		return "开启「使用云端屏蔽规则」后可调"
	case title == "自动跳过" && !c.Player.CommunitySkip:
		return "启用社区空降后可调"
	}
	return ""
}

func (a *App) settingsSearch(p theme.Palette, pages func()) {
	query := ui.NewSignal("")
	var first settingHit
	open := func(hit settingHit) {
		if hit.query == "" {
			return
		}
		a.settingsPage.Set(hit.page)
		if hit.group == "开发工具" && !a.cfg.Peek().DeveloperMode {
			hit.target = "开发者模式"
		}
		a.settingTarget.Set(hit)
		if hint := a.settingHint(hit.target); hint != "" {
			a.toast(hint)
		}
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(3)).Children(func() {
		w.SearchField(query, "搜索设置", w.SearchOptions{Enter: func() { open(first) }}).Tooltip("支持拼音首字母，例如输入 spyjz 查找视频预加载")
	})
	ui.OnCleanup(func() { a.settingTarget.Set(settingHit{}) })
	scroll := ui.NewScrollState()
	viewport := ui.ScrollView().TrackScroll(scroll).Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Gap(4))
	viewport.Children(func() {
		ui.DynamicOn(func() string { return searchKey(query.Get()) }, func(q string) {
			scroll.ScrollTo(0, 0)
			first = settingHit{}
			if q == "" {
				pages()
				return
			}
			keys := settingKeys()
			for _, e := range settingIndex {
				page := settingsPages[e.page].title
				group := e.group
				if group == "" {
					group = page
				}
				result := func(target string) {
					hit := settingHit{e.page, e.group, q, target}
					if first.query == "" {
						first = hit
					}
					title, path := target, page
					if title == "" {
						title = group
					} else if group != page {
						path += " · " + group
					}
					ui.ButtonBase().Label(title).OnClick(func() { open(hit) }).Style(theme.HoverMotion(), s.Width(s.Fill), s.Padding(8), s.Justify(s.Start), s.Radius(theme.RadiusSM), s.Hover(s.Background(p.TabHoverBg)), s.Focused(s.Background(p.AccentSoft)), s.Cursor(s.CursorPointer)).Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
							ui.Text(title).Style(theme.Body, s.TextColor(p.Text))
							if title != path {
								ui.Text(path).Style(theme.Caption, s.TextColor(p.TextMuted))
							}
							ui.DynamicOn(func() string { return a.settingHint(target) }, func(hint string) {
								if hint != "" {
									ui.Text(hint).Style(theme.Caption, s.TextColor(p.AccentText))
								}
							})
						})
					})
				}
				found := false
				for row := range strings.SplitSeq(e.rows, ",") {
					if strings.Contains(keys[row], q) {
						title, _, _ := strings.Cut(row, "|")
						result(title)
						found = true
					}
				}
				if !found && (strings.Contains(keys[group], q) || strings.Contains(keys[page], q)) {
					result("")
				}
			}
			if first.query == "" {
				w.EmptyState(p, w.Search, "没有匹配的设置").Style(w.ViewportMinHeight(viewport))
			}
		})
	})
}

func (a *App) settingRow(title, desc string, control func()) {
	a.markSetting(w.SettingsRow(title, desc, control), title, false)
}

func (a *App) markSetting(el ui.Element, title string, group bool) {
	ctx := ui.Current()
	ui.Effect(func() {
		hit := a.settingTarget.Get()
		if hit.query == "" || a.settingsPage.Get() != hit.page {
			return
		}
		if group && title != hit.group || !group && title != hit.target {
			return
		}
		// First reveal the group, then refine to a visible control.
		delay := time.Duration(0)
		if !group {
			delay = 32 * time.Millisecond
		}
		ui.OnCleanup(ctx.After(delay, func() { el.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Center}) }))
		ui.OnCleanup(ctx.After(1400*time.Millisecond, func() {
			if a.settingTarget.Peek() == hit {
				a.settingTarget.Set(settingHit{})
			}
		}))
	})
	el.Style(s.When(func() bool {
		hit := a.settingTarget.Get()
		if hit.query == "" || hit.page != a.settingsPage.Get() {
			return false
		}
		if group {
			return hit.group == title && (hit.target == "" || a.settingHint(hit.target) != "")
		}
		return title == hit.target
	}, s.Background(ui.Untrack(func() s.Color { return theme.Resolve(ctx.Theme().Dark).AccentSoft }))))
}
