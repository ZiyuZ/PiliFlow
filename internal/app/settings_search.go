package app

import (
	"strings"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type settingHit struct {
	page         int
	group, query string
}

// Index sections without mounting inactive pages or starting their background work.
var settingIndex = []struct {
	page         int
	group, terms string
}{
	{0, "", "主题 主题色 深色 浅色 性能模式 减少动效"},
	{0, "界面材质", "玻璃 磨砂 纯净 效果强度"},
	{0, "播放器外观", "播放器抽屉页面 自定义控制栏按钮 " + strings.Join(controlLabels, " ") + " 缩放 旋转 视频环境光 抽屉默认模式 黑边空间不足时 抽屉外观主题 抽屉背景不透明度 鼠标移至右边缘自动呼出抽屉 控制栏自动隐藏"},
	{0, "页面与排版", "首页分区 首页视频卡片 侧边栏 自定义排序 消息角标分类 未读气泡 界面缩放 内容最大宽度 内容宽度 视频封面大小 封面目标宽度 动态布局 瀑布流 动态卡片样式"},
	{1, "", "启动时恢复上次会话 启动默认页 折叠连续动态 隐藏已看完的视频 首页封面悬停预览 动态视频悬停预览 直播悬停预览 首页连续观看入口 折叠已屏蔽评论 横移定位 评论树状显示 楼中楼"},
	{1, "点击打开新标签行为", "浏览页点击视频 点击UP主空间 点击推荐合集视频 后台打开反馈 后台新开"},
	{1, "标签页与窗口", "新标签插入位置 关闭标签后焦点落到 播放时自动隐藏顶栏 播放时自动隐藏侧栏 关闭窗口行为 托盘"},
	{2, "播放结束后", "后台音量 播完退出全屏 自动播放下一个视频 连播时的上一标签页 自动关闭 立即关闭 延迟关闭 3 秒后关闭 保留 播完移出稍后再看"},
	{2, "视频源与解码", "默认清晰度 画质 偏好视频编码 硬件解码 硬解 标签页保活数量 画面渲染质量"},
	{2, "播放倍速", "播放策略 倍速规则 切换原速 记忆播放倍速 长按临时倍速"},
	{2, "音轨与进度条", "偏好音轨 杜比 无损 Hi-Res 进度条缩略图 高能进度条"},
	{2, "画面调节与均衡器", "亮度 对比度 饱和度 锐化 低音 中音 高音 音效 EQ 自动响度均衡 音量标准化"},
	{2, "播放策略", "画面比例 自动续播上次观看进度 后台标签保持音频播放"},
	{2, "字幕", "自动字幕偏好 字幕字号 字幕背景不透明度 字幕底边距"},
	{3, "画面手势与步进", "快进 快退 滚轮音量步进 单击画面切换播放暂停 分区双击 画布拖动 画面滚轮调节音量"},
	{3, "自定义播放快捷键", "逐帧 上一帧 下一帧 书签 截图 全屏 静音 画中画 恢复默认快捷键"},
	{3, "全局快捷键速查", "快捷搜索 切换标签"},
	{4, "显示", "弹幕预设 开启弹幕 弹幕不透明度 弹幕字号 弹幕字体 字重 粗体 弹幕预览 文字效果 描边 柔影 弹幕滚动速度 弹幕速度 显示区域 同屏密度上限"},
	{4, "智能合并与空降（Pakku 引擎）", "合并重复弹幕 合并时间窗口 合并弹幕按热度适度放大 弹幕语义空降提示"},
	{4, "屏蔽规则", "避让字幕 使用云端屏蔽规则 刷新云端规则 本地屏蔽规则 关键词屏蔽 正则屏蔽 屏蔽顶部弹幕 屏蔽底部弹幕 屏蔽滚动弹幕 已屏蔽发送者 正则 关键词"},
	{5, "生效范围", "首页推荐 热门榜单 搜索结果 相关推荐 动态流 评论区"},
	{5, "视频过滤", "首页最低点赞率 点赞播放比 赞播比 隐藏过短视频 隐藏过长视频 时长 标题关键词黑名单 白名单 UP主名称规则 已屏蔽UP主 已屏蔽视频 BV"},
	{5, "评论过滤", "最低用户等级 隐藏带图评论 评论关键词黑名单 试用评论关键词 已屏蔽评论用户"},
	{5, "动态过滤", "隐藏转发动态 隐藏纯图文动态 动态关键词黑名单 动态屏蔽UP主"},
	{6, "", "登录 退出 账号 切换 添加账号"},
	{6, "隐私与历史", "无痕模式 上报观看历史"},
	{7, "社区空降助手", "自动跳过 广告 片段 分类 赞助"},
	{7, "Bangumi 番组计划", "评分 追番 令牌 看完后自动标记"},
	{8, "缓存与数据", "封面图片缓存 清理缓存 应用数据目录"},
	{8, "播放引擎诊断", "libmpv DLL 下载"},
	{9, "", "版本 项目主页"},
	{9, "软件更新", "启动时自动检查更新 接收预发布版本 Beta 检查播放引擎更新 libmpv"},
	{9, "许可与致谢", "开源 查看许可证"},
}

func searchKey(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), "")) }

func (a *App) settingsSearch(p theme.Palette, pages func()) {
	query := ui.NewSignal("")
	var first settingHit
	open := func(hit settingHit) {
		if hit.query == "" {
			return
		}
		a.settingsPage.Set(hit.page)
		a.settingTarget.Set(hit)
		query.Set("")
	}
	ui.TextInput(query).Placeholder("搜索设置").OnSubmit(func() { open(first) }).Label("搜索设置").Style(s.Width(s.Fill))
	ui.OnCleanup(func() { a.settingTarget.Set(settingHit{}) })
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(0), s.Grow(1), s.Gap(4)).Children(func() {
		ui.DynamicOn(func() string { return searchKey(query.Get()) }, func(q string) {
			first = settingHit{}
			if q == "" {
				pages()
				return
			}
			for _, e := range settingIndex {
				page := settingsPages[e.page].title
				if !strings.Contains(searchKey(page+" "+e.group+" "+e.terms), q) {
					continue
				}
				hit := settingHit{e.page, e.group, q}
				if first.query == "" {
					first = hit
				}
				title := e.group
				if title == "" {
					title = page
				}
				ui.ButtonBase().Label(title).OnClick(func() { open(hit) }).Style(theme.HoverMotion(), s.Width(s.Fill), s.Padding(8), s.Justify(s.Start), s.Radius(theme.RadiusSM), s.Hover(s.Background(p.TabHoverBg)), s.Cursor(s.CursorPointer)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
						ui.Text(title).Style(theme.Body, s.TextColor(p.Text))
						if title != page {
							ui.Text(page).Style(theme.Caption, s.TextColor(p.TextMuted))
						}
					})
				})
			}
			if first.query == "" {
				ui.Text("没有匹配的设置").Style(theme.Caption, s.TextColor(p.TextMuted))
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
		if group && title != hit.group || !group && searchKey(title) != hit.query {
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
			return hit.group == title
		}
		return strings.Contains(searchKey(title), hit.query)
	}, s.Background(s.RGBA(232, 104, 146, .14))))
}
