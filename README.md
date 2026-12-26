<div align="center">

  <img src="resources/icon.png" width="112" alt="PiliFlow Logo">

# PiliFlow

**原生多标签页哔哩哔哩桌面客户端**

[![Platform](https://img.shields.io/badge/platform-Windows-181b22?style=flat-square)](#)
[![Go](https://img.shields.io/badge/Go-1.27%2B-00add8?style=flat-square&logo=go&logoColor=white)](https://go.dev/)
[![MyGo](https://img.shields.io/badge/UI-MyGo%20Native-fb7299?style=flat-square)](https://github.com/egoist/mygo)
[![License](https://img.shields.io/badge/license-MIT-4b5563?style=flat-square)](LICENSE)

</div>

---

PiliFlow 是一个基于 [MyGo](https://github.com/egoist/mygo) 构建的第三方哔哩哔哩桌面客户端，面向 Windows。

> [!WARNING]
> PiliFlow 目前处于 **Alpha 测试阶段**，部分功能尚不稳定，可能出现播放异常、闪退或设置丢失。欢迎通过 [Issues](https://github.com/ZiyuZ/PiliFlow/issues) 反馈问题。

## 界面预览

> 以下预览图使用示例数据渲染。

![首页多标签浏览](docs/screenshots/home.jpg)

<table>
  <tr>
    <td width="50%"><img src="docs/screenshots/player.jpg" alt="播放页与自适应抽屉"></td>
    <td width="50%"><img src="docs/screenshots/dynamic.jpg" alt="动态瀑布流"></td>
  </tr>
</table>

## 主要特性

- **搜索**　按 `Ctrl+T` 打开搜索页，输入关键词或粘贴 B 站链接。用方向键选择联想词，回车提交，`Esc` 收起建议。浏览结果时按 `Ctrl+K` 可选中搜索词重新输入。每个搜索标签独立保留筛选条件和滚动位置。
- **标签与会话**　标签过多时，右侧露出半个标签提示还有内容。在「设置 → 浏览与标签」切换「启动时恢复上次会话」。开发版和发布版共用这项设置。恢复后点「继续播放」从上次进度观看。无痕模式不保存标签页。
- **观看进度**　搜索页的「最近观看」和「观看历史」在封面底部显示进度。本机最多保留最近 100 条在线视频记录，关闭标签页或重启后仍可查看。无痕模式和暂停记录期间不会新增观看历史。
- **图片查看器**　点开动态或评论配图，用滚轮缩放、拖动平移，双击切换原始大小和适应窗口。单击长图后可滚动阅读。左右方向键切图，`Ctrl+C` 复制图片，`Ctrl+S` 保存原图，`Esc` 关闭。
- **连播队列**　支持将动态、稍后再看、收藏夹或合集视频加入队列。在「设置 → 播放与画质」选择关闭、顺序连播或推荐连播。自动切换后，快退越过开头或把进度条拖出左端，能回到仍然打开的上一条视频。
- **自适应播放抽屉**：右侧可查看简介、评论、选集、推荐、UP 主的最新投稿、弹幕和队列。右侧黑边够宽时，打开抽屉不会移动画面。
- **播放控制**　进度条浅色段表示向前缓冲的时长。播放诊断提供提交帧率、最长帧间隔和掉帧统计。支持桌面画中画、画面比例、循环模式、定时关闭与快捷键自定义。切回已经播完或暂停的标签页时，视频会保持停止。
- **仅音频与章节模式**：支持仅音频播放，自动读取视频分段章节作为曲目列表，支持按章节跳转、单段循环，以及 Windows 系统媒体控制（SMTC）与托盘常驻。
- **弹幕合并与本地空降**：内置相似弹幕合并、同屏密度限制及关键词/正则/发送者屏蔽；可在本地提取弹幕与评论中的时间点提示，在进度条标记并提供一键跳转。
- **直播、动态与内容管理**：支持关注及分区直播观看、实时弹幕与清晰度切换；支持动态瀑布流、收藏夹、稍后再看、观看历史管理及搜索，提供内容屏蔽与无痕模式。
- **纯 Go 原生与硬解**：无内置浏览器主界面、配合裁剪版 `libmpv` 进行硬件解码渲染。提供一键「性能模式」以降低图形开销，登录凭据存储在系统凭据管理器中。

## 下载与安装

前往 [GitHub Releases](https://github.com/ZiyuZ/PiliFlow/releases) 下载对应版本：

- **`piliflow-<version>-windows-amd64-setup.exe`**：单文件安装程序，默认安装至 `%LOCALAPPDATA%\PiliFlow`，首次安装时自动下载约 10 MB 的播放引擎（`libmpv-2.dll`），后续更新直接复用。
- **`piliflow-<version>-windows-amd64-portable.zip`**：解压即用的便携版，首次播放前可按提示一键拉取或指定本地 `libmpv-2.dll`；如需转为系统安装版，运行 `PiliFlow.exe --install` 即可。

客户端内置 GitHub Releases 更新检查与升级功能，可在「设置 → 关于」中查看。

## 本地开发

需要 Go 1.27+，拉取 `libmpv` 后启动开发模式：

```sh
go run ./scripts/fetch-libmpv
go tool mygo dev
```

## 许可证

本项目基于 [MIT License](LICENSE) 开源，播放引擎 `libmpv` 遵循其自身的 LGPL-2.1+ 许可证。
