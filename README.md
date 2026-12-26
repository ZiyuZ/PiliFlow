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

- **多标签浏览与连播队列**：支持快捷搜索与跳转、后台打开、拖拽排序、会话恢复与观看进度记录。支持番剧与影视连播，也可将动态、稍后再看、收藏夹或合集加入队列，切回浏览页时可继续听音。
- **自适应播放抽屉**：右侧抽屉整合简介、评论、选集、推荐、UP 主投稿、弹幕与队列，支持自适应、挤压与覆盖模式，同时提供桌面画中画、界面缩放、画面比例、循环模式、定时关闭与快捷键自定义。
- **仅音频与章节模式**：支持仅音频播放，自动读取视频分段章节作为曲目列表并按段跳转或循环，集成 Windows 系统媒体控制（SMTC）与托盘常驻。
- **弹幕合并与本地空降**：内置相似弹幕合并、同屏密度限制及关键词/正则/发送者屏蔽；纯本地提取弹幕与评论中的时间点提示，在进度条标记并支持一键跳转。
- **直播、动态与内容管理**：支持关注及分区直播、实时弹幕与清晰度切换。提供动态瀑布流、图片查看器、关注管理、消息中心、收藏夹、追番追剧、稍后再看、观看历史与全站搜索，支持内容屏蔽与无痕模式。
- **纯 Go 原生与硬件解码**：无内置浏览器主界面，配合裁剪版 `libmpv` 进行硬件解码渲染；提供一键「性能模式」降低图形开销，登录凭据保存在系统凭据管理器中。

更详细的操作技巧、快捷键与进阶设置请查看 [使用指南](docs/usage.md)。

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

构建发布包、测试命令与目录说明请查看 [开发文档](docs/development.md)。

## 许可证

本项目基于 [MIT License](LICENSE) 开源，播放引擎 `libmpv` 遵循其自身的 LGPL-2.1+ 许可证。
