# 开发文档

## 环境要求与快速启动

- **系统**：Windows（amd64 / arm64，主要开发环境为 Windows amd64）
- **Go**：1.27+（见 [go.mod](../go.mod)）

首次开发前先拉取裁剪版 `libmpv-2.dll`（下载至 `.local/bin/`），然后启动开发模式：

```sh
go run ./scripts/fetch-libmpv
go tool mygo dev
```

未带 `-tags release` 的构建使用独立的 `dev-YYYYMMDD.HHMMSS` 版本号，取自本地可执行文件的修改时间。开发版不检查应用或播放引擎更新，不显示更新入口，也不会修改正式版的更新偏好。

## 开发工具

正式版和开发版都可在「设置 → 数据与诊断 → 开发工具」开启「开发者模式」，默认关闭。开启后可用播放诊断、组件预览和新标签页搜索栏的本地视频入口。仅通过 `go tool mygo dev` 启动时提供主题热重载。

- 遇到卡顿，记下时间或播放进度，几秒后右键选择「播放线路与诊断 → 导出播放诊断」，也可从「设置 → 数据与诊断 → 开发工具 → 导出播放诊断」导出。播放期间每 50 毫秒探测界面响应，每秒汇总一次。内存保留最近 120 条记录，并单独保留最近一次触发异常的采样及前 6 条、后 5 条记录，退出应用即清空。记录器会把最慢一帧的取帧耗时分成渲染前、libmpv 绘制和绘制后提交三段。D3D11 播放时这些耗时发生在后台渲染线程，请与界面响应延迟分别对照，不能直接视为 GPU 执行时间。导出时按采样时间合并重叠记录，直接写入系统下载目录。CSV 不含视频标题、网址或账号凭据，不会自动上传。最后六列为媒体与版本信息，空值沿用上一行，`-` 表示清空。
- 对照卡顿前后几秒的数据。缓冲见底且在等待缓存，先看线路或文件读取。缓冲充足而掉帧增加，看看解码和渲染。整机 CPU 高而应用占用低时，查看其他进程。界面响应延迟升高说明界面任务排队变久，也可能受系统负载影响。GPU 占用需另看任务管理器。

开发工具入口集中在 `internal/app/dev_tools.go`。关闭「记录运行诊断」会停止采样并保留已有记录。关闭「开发者模式」或退出应用会清空内存记录。版本号和更新策略仍由构建类型决定。

`internal/app/dev_incidents.go` 将异常记录写入 `data/logs/diagnostics`。播放卡顿、持续等待约 5 秒或播放器报错时，保存包含 `event` 列的播放采样。切换视频或暂停时提前结束采样窗口。播放地址请求、手动检查更新、更新下载与应用、播放引擎安装失败时，只记录时间、事件、错误类别或状态码及版本。每类事件 30 秒内最多保存一份，目录中保留最近 10 份自动记录。手动导出不受此限制。

## 播放引擎

[引擎构建流程](../.github/workflows/build-libmpv.yml) 固定 mpv、FFmpeg 和 libplacebo 的正式版标签。FFmpeg 只构建所需的静态库，并链接进 `libmpv-2.dll`。安装器在缺少引擎时自动下载和校验压缩包，用户无需安装 `ffmpeg.exe` 或配置 PATH。

升级时检查裁剪选项、关键编解码器和 DLL 导入导出表。引擎发布前在 Windows 测试新压缩包，应用发布前用安装器同源的线上引擎测试。两条流程都会验证视频出帧、独立音轨和播放器冷启动逻辑，失败时停止发布。

构建将函数和数据拆到独立节，链接 DLL 时用 `--gc-sections` 删除未引用的节，保留原有优化级别、软硬解码和着色器优化。对比裁剪前后的 `config_components.h`、导出函数和实际播放结果，避免只看文件大小。

引擎工作流留空 `release_tag` 时只构建和测试。发布使用独立标签，例如 `libmpv-slim-0.42.0-r1`，同一上游版本再次构建时递增修订号。保留旧版客户端使用的 `libmpv-slim` 资源。新包发布并核对校验和后，再将 `internal/installer/mpv_fetch.go` 中的 `mpvReleaseURL` 和 `mpvArchiveSHA256` 一起更新。默认下载直接校验内置摘要。现有安装默认复用本地 DLL。

## 测试

日常排查在本地复现相关问题。推送和拉取请求不运行测试，发布流程单独验证播放引擎和冷启动。

Windows 下的独立音轨启动测试默认使用 mpv 空音频输出，便于在没有声卡的环境中运行。要验证系统音频设备，可在 PowerShell 中设置 `$env:PILIFLOW_TEST_AUDIO_DEVICE = "1"`，再运行 `go test ./internal/player/mpv -run '^TestWindowsSeparateAudioStartup$' -count=1 -v`。

## 升级后重新登录

默认保留登录状态。需要强制重新登录时，将 internal/bili/secrets.go 的 forceReloginID 设为目标版本号（不含 v 前缀）。仅该版本要求旧账号重新登录一次，其他版本和空标记均不触发。

## 构建发布版

在项目根目录执行以下命令，生成与 [Release 工作流](../.github/workflows/release.yml) 相同的 `build/release/PiliFlow.exe`。

```sh
go run ./scripts/package v0.1.0
```

构建脚本使用 MyGo 分别编译带安装向导的主程序（`release`）和首次启动程序（`bootstrap`），将 Brotli 压缩的主程序附在启动程序末尾。首次打开时在同一卷临时展开主程序，由它显示运行方式向导。选便携时直接原地替换，选安装时复用安装流程。

发布时用带注释的版本标签保存面向用户的更新说明。将 Markdown 正文写入本地文件后，用 `git tag -a <版本号> --cleanup=verbatim -F <说明文件>` 创建标签并推送。Release 工作流从标签注释读取正文，直接提交到主分支的改动也能写入发布说明。

更新说明同时显示在 GitHub 和应用内「软件更新」中。起草时对照上一个发行标签以来的改动，补齐合并在同一提交里的用户可见变化。应用内阅读区最高 220 像素，版本号和日期已在上方显示。用 `##` 短标题按功能分组，把常用功能和操作变化放在首屏。每条以 `- ` 开头，一句话写清一个变化，必要时给出操作入口。组间留一空行，升级注意事项放在末尾。避免行首粗体标签、行内代码拼接和表格，防止窄窗下断行错位。

带有 Alpha、Beta 等后缀的标签默认发布为预发布版本。若某一版需要作为普通 Release 并设为 Latest，在推送标签前将 GitHub Actions 仓库变量 `PUBLIC_RELEASE_TAG` 设为该完整标签名。其他版本仍按默认规则发布。

安装包分发规则：

- 传入 `--portable`、`--install` 或 `--uninstall` 可跳过运行方式选择。脚本只需原地展开时使用 `--portable --no-launch`，示例见[使用说明](usage.md#命令行部署)。
- 所有运行方式都以可执行文件所在目录为基准。配置、会话和窗口状态放在 `data/`，崩溃日志放在 `data/logs/`，图片缓存放在 `cache/mygo-netimage/`。安装与应用内升级保留这些目录，许可文本嵌入主程序。
- 版本发现与应用内升级相互独立。Windows x64 客户端按附件 ID 从 GitHub Releases 下载同一份 `PiliFlow.exe`，直接提取主程序并原地更新，跳过向导。没有适用包时仍展示更新说明和发行页入口。
- 通过 `--restore-session` 参数可在应用内原地更新重启后强制恢复上次标签页。

## 目录结构

| 路径 | 职责 |
| --- | --- |
| `cmd/piliflow` | 程序入口、安装模式分发、单实例锁、配置与会话加载 |
| `internal/app` | 应用主状态机、界面视图、交互控制器、安装/更新 UI |
| `internal/bili` | B 站 Web API、WBI 签名、登录认证、DASH/直播流、Protobuf 弹幕与直播 WebSocket |
| `internal/media` | 视频身份、元数据、分集与观看进度 |
| `internal/mediacache` | 按内存预算复用压缩音视频数据，播放器各自维护读取位置 |
| `internal/player` | 播放控制器、原生引擎池、标签保活、连播预加载与静音预览 |
| `internal/player/mpv` | Windows 下基于 purego + D3D11 共享纹理的 `libmpv` 封装与软件回退 |
| `internal/danmaku` | 弹幕文本规范化、模糊合并聚类、本地评论时间点提取与空降投票 |
| `internal/sponsorblock` | 社区空降片段获取、分类与跳过区间合并 |
| `internal/bangumi` | 番剧匹配、评分和观看状态同步 |
| `internal/filter` | 面向视频、动态与评论的纯 Go 内容过滤引擎 |
| `internal/store` | 配置、会话及 Bangumi 评分缓存，共用串行后台写入器 |
| `internal/tabs` | 多标签页状态管理与会话快照导出/恢复 |
| `internal/theme` | 浅色/深色/影院调色板、强调色、动效与设计 Token |
| `internal/ui` | 通用原生控件、视频卡片、骨架屏、Markdown 与图片查看器 |
| `internal/installer` | Windows 安装/卸载逻辑、快捷方式、注册表项、`libmpv` 拉取与系统代理读取 |
| `internal/updater` | GitHub Releases 版本发现、按附件 ID 下载与原地更新 |
| `internal/version` | 版本号解析与 SemVer 2.0 比较 |
| `internal/dev` | 仅开发构建包含的组件与动效预览页、Token 热重载 |

## 视频数据与生命周期

- `media.Video` 组合视频身份、元数据和实际播放进度。列表返回的观看百分比只用于展示和筛选。普通投稿用 BVID 标识，具体分 P 用 CID 区分。番剧入口解析到具体剧集后使用剧集 ID。
- `tabs.Tab` 管理抽屉、音频模式等标签状态。`app.videoTabData` 保存评论与回复草稿、列表滚动位置和各分 P 的字幕选择。回收播放器时保留这些数据，关闭标签、连续观看切换内容或更换账号时释放。
- 同一登录会话内，播放页、后台阅读与预载通过 `videoResources` 复用只读接口结果。相同请求合并，最后一个使用者离开时取消未完成的请求。需要筛选或改写共享切片时先复制。
- `mediaMemory` 管理视频缓冲和已解析的播放地址。普通标签与连续观看可以共用同一视频，关闭其中一个仍保留另一方使用的数据。内存预算可以提前逐出媒体块，过期地址需要重新解析。
- `store.RecentVideo` 和 `store.SavedVideo` 负责历史、书签、队列与标签的持久化转换。播放地址、媒体缓存、评论草稿和本地字幕内容只保存在内存中。

## 工程与文档约定

开发与文档维护规则见仓库根目录的 [AGENTS.md](../AGENTS.md)。
