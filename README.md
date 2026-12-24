<div align="center">

  <img src="resources/icon.png" width="112" alt="PiliFlow Logo">

  # PiliFlow

  **多标签页的第三方哔哩哔哩原生桌面客户端**

  [![Platform](https://img.shields.io/badge/platform-Windows-181b22?style=flat-square)](#)
  [![Go](https://img.shields.io/badge/Go-1.27%2B-00add8?style=flat-square&logo=go&logoColor=white)](https://go.dev/)
  [![MyGo](https://img.shields.io/badge/UI-MyGo%20Native-fb7299?style=flat-square)](https://github.com/egoist/mygo)
  [![License](https://img.shields.io/badge/license-MIT-4b5563?style=flat-square)](LICENSE)

</div>

---

PiliFlow 是一个基于 Go 与 [MyGo](https://github.com/egoist/mygo) 原生绘制引擎构建的第三方哔哩哔哩桌面客户端，优先面向 Windows，采用简洁的浅色界面与多标签布局，专注于视频观看、直播与音频收听。

## 主要特性

- **多标签与连播队列**：无边框融合顶栏支持后台打开、标签去重、拖拽排序与关闭恢复；可将动态、稍后再看、收藏夹或合集视频加入可编辑的连播队列，切换回浏览页时支持继续后台播放音频。
- **自适应播放抽屉**：右侧抽屉整合简介、评论、选集、推荐、弹幕与队列，提供自适应（优先利用黑边）、挤压和覆盖三种显示方式，并支持桌面小窗画中画、画面比例、循环模式、定时关闭与快捷键自定义。
- **仅音频与章节模式**：支持关闭视频画面解码切入仅音频播放，自动读取视频分段章节作为曲目列表，支持按章节跳转、单段循环，以及 Windows 系统媒体控制（SMTC）与托盘常驻。
- **弹幕合并与本地空降**：内置相似弹幕合并、同屏密度限制及关键词/正则/发送者屏蔽；可在本地提取弹幕与评论中的时间点提示，在进度条标记并提供一键跳转。
- **直播与内容管理**：支持关注及分区直播观看、实时弹幕与清晰度切换；支持收藏夹、稍后再看、观看历史管理及多条件搜索，提供无痕模式。
- **纯 Go 原生与硬解**：无内置浏览器主界面、零 CGO 构建，动态加载 LGPL 版 `libmpv` 并通过 Windows D3D11 共享纹理进行硬件解码渲染；提供一键「性能模式」以降低图形开销，登录凭据存储在系统凭据管理器中。

## 本地运行

需要 Go 1.27+，拉取 LGPL 版 `libmpv` 后启动开发模式：

```sh
go run ./scripts/fetch-libmpv
go tool mygo dev
```

## 许可证

本项目基于 [MIT License](LICENSE) 开源。运行时动态加载的 `libmpv` 遵循其自身的 LGPL-2.1+ 许可证。
