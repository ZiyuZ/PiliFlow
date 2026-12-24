<div align="center">

  <img src="resources/icon.png" width="112" alt="PiliFlow Logo">

  # PiliFlow

  **轻盈、现代的第三方哔哩哔哩原生桌面客户端**

  [![Status](https://img.shields.io/badge/status-WIP-f59e0b?style=flat-square)](#)
  [![Platform](https://img.shields.io/badge/platform-Windows-181b22?style=flat-square)](#)
  [![Go](https://img.shields.io/badge/Go-1.27%2B-00add8?style=flat-square&logo=go&logoColor=white)](https://go.dev/)
  [![MyGo](https://img.shields.io/badge/UI-MyGo%20Native-fb7299?style=flat-square)](https://github.com/egoist/mygo)
  [![License](https://img.shields.io/badge/license-MIT-4b5563?style=flat-square)](LICENSE)

</div>

---

PiliFlow 是一个基于 Go 与 [MyGo](https://github.com/egoist/mygo) 原生绘制引擎构建的第三方哔哩哔哩桌面客户端，优先面向 Windows，追求简洁精致的日间桌面体验、流畅的动效反馈与低资源占用。

> 项目目前处于早期开发阶段（WIP），暂未达到日常完整可用状态。

## 设计理念

- **播放器优先**：沉浸式观影界面配合可切换的右侧抽屉（自适应 / 挤压 / 覆盖），查阅简介、评论、选集与推荐时不打断视频观看。
- **原生多标签页**：融合式无边框顶栏与多标签浏览，支持批量后台打开视频、独立页面状态与后台音频播放。
- **轻盈高效**：纯 Go 原生渲染与硬件视频解码，兼顾桌面交互质感与资源占用。

## 本地运行

需要 Go 1.27+，拉取 LGPL 版 `libmpv` 后启动开发模式：

```sh
go run ./scripts/fetch-libmpv
go tool mygo dev
```

## 许可证

本项目基于 [MIT License](LICENSE) 开源。
