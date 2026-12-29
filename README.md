<div align="center">

  <img src="resources/icon.png" width="100" alt="PiliFlow">

# PiliFlow

**Windows 上的多标签页哔哩哔哩客户端**

[下载 Windows x64 版](https://github.com/ZiyuZ/PiliFlow/releases/latest/download/PiliFlow.exe) · [发行说明](https://github.com/ZiyuZ/PiliFlow/releases/latest) · [使用指南](docs/usage.md) · [问题与建议](https://github.com/ZiyuZ/PiliFlow/issues/new/choose)

</div>

PiliFlow 是一款开源的第三方桌面客户端，使用 [MyGo](https://github.com/egoist/mygo) 构建原生界面，由 libmpv 负责播放。你可以一边浏览动态，一边把感兴趣的视频在后台打开，拖动标签页排好顺序，再连续播放。下次启动时，还能恢复标签页和观看进度。

## 界面预览

![在首页浏览推荐，同时保留已打开的视频标签页](docs/screenshots/home.jpg)

<table>
  <tr>
    <td width="50%"><img src="docs/screenshots/player.jpg" alt="播放视频时在右侧抽屉浏览内容"></td>
    <td width="50%"><img src="docs/screenshots/dynamic.jpg" alt="以瀑布流浏览关注动态"></td>
  </tr>
</table>

<sub>界面预览使用示例数据。</sub>

## 主要功能

- **浏览与收藏**　在首页、动态和 UP 主空间发现视频，查看直播、番剧和影视，管理收藏夹与稍后再看。
- **多标签连播**　用快捷搜索找到视频或切到已打开的标签页，按标签顺序连播，也可以从合集、动态或收藏夹开始播放。
- **边看边查**　在右侧抽屉查看简介、评论和选集。搜索字幕全文，点击结果跳到对应画面，给重要片段加上书签。
- **弹幕与字幕**　合并重复弹幕，按关键词、正则或发送者过滤。支持双语字幕和本地字幕，弹幕可自动避让字幕。
- **桌面播放**　支持硬件解码、画中画、仅音频模式和 Windows 媒体控制。可自定义侧边栏、快捷键与倍速规则。

## 下载与安装

下载 [PiliFlow.exe](https://github.com/ZiyuZ/PiliFlow/releases/latest/download/PiliFlow.exe)，首次打开时选择运行方式。安装版和便携版使用同一个文件。

- **安装到系统**　默认安装到 `%LOCALAPPDATA%\PiliFlow`，自动准备播放引擎并创建开始菜单快捷方式。
- **便携运行**　先把文件放到独立文件夹，再双击运行。程序会在原地展开，首次播放时可下载引擎或选择本地 DLL。

两种方式都可在「设置 → 关于」中更新。登录凭据保存在 Windows 凭据管理器中，换电脑后需重新登录。迁移配置、使用快捷键或从旧版升级，请参阅[使用指南](docs/usage.md)。

## 本地开发

在 Windows 上安装 Go 1.27.5 或更高版本，在仓库根目录运行以下命令。

```sh
go run ./scripts/fetch-libmpv
go tool mygo dev
```

项目结构和构建方法见[开发文档](docs/development.md)。

## 许可证

PiliFlow 采用 [MIT 许可证](LICENSE)。播放引擎 libmpv 遵循 LGPL-2.1+ 许可证。
