package resources

import _ "embed"

// MITLicenseText is the verbatim MIT license of this repository.
//
//go:embed mit.txt
var MITLicenseText string

// LGPL21LicenseText is the verbatim GNU Lesser General Public License v2.1.
//
//go:embed lgpl-2.1.txt
var LGPL21LicenseText string

// Credit describes a third-party component and its licensing terms.
type Credit struct {
	Name         string
	Role         string
	License      string
	URL          string
	LicenseTitle string
	LicenseText  string
}

const libmpvLicenseNotice = `libmpv 开源许可与源码说明

PiliFlow 在运行时动态加载开源媒体播放引擎 libmpv（GNU LGPL v2.1 或更高版本），用户可在安装目录自行替换为兼容版本的 libmpv-2.dll。
上游源码：https://github.com/mpv-player/mpv
构建脚本：https://github.com/ZiyuZ/PiliFlow/blob/main/.github/workflows/build-libmpv.yml

`

// Credits returns attribution metadata for PiliFlow and its third-party
// dependencies. The returned slice is freshly allocated.
func Credits() []Credit {
	return []Credit{
		{
			Name:         "PiliFlow",
			Role:         "本应用（界面与交互）",
			License:      "MIT License",
			URL:          "https://github.com/ZiyuZ/PiliFlow",
			LicenseTitle: "MIT License (PiliFlow)",
			LicenseText:  MITLicenseText,
		},
		{
			Name:         "libmpv",
			Role:         "媒体播放引擎",
			License:      "LGPL-2.1+",
			URL:          "https://mpv.io",
			LicenseTitle: "GNU LGPL v2.1 (libmpv)",
			LicenseText:  libmpvLicenseNotice + LGPL21LicenseText,
		},
		{
			Name:         "Go",
			Role:         "编程语言运行时与工具链",
			License:      "BSD-3-Clause",
			URL:          "https://go.dev",
			LicenseTitle: "BSD 3-Clause License (Go)",
		},
		{
			Name:         "MyGo",
			Role:         "Go 原生桌面 UI 框架",
			License:      "MIT License",
			URL:          "https://github.com/egoist/mygo",
			LicenseTitle: "MIT License (MyGo)",
		},
		{
			Name:         "BurntSushi/toml",
			Role:         "TOML 配置解析",
			License:      "MIT License",
			URL:          "https://github.com/BurntSushi/toml",
			LicenseTitle: "MIT License (BurntSushi/toml)",
		},
		{
			Name:         "andybalholm/brotli",
			Role:         "直播弹幕解码与程序包解压",
			License:      "BSD-2-Clause",
			URL:          "https://github.com/andybalholm/brotli",
			LicenseTitle: "BSD 2-Clause License (andybalholm/brotli)",
		},
		{
			Name:         "ebitengine/purego",
			Role:         "动态库加载",
			License:      "Apache-2.0",
			URL:          "https://github.com/ebitengine/purego",
			LicenseTitle: "Apache License 2.0 (ebitengine/purego)",
		},
	}
}
