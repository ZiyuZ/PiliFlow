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

const libmpvLicenseNotice = `libmpv 动态加载与源码获取声明（Dynamic loading & source availability）

本应用在运行时动态加载 libmpv（不静态链接），用户可自行替换为兼容版本的 libmpv-2.dll。
libmpv 依据 GNU Lesser General Public License v2.1 或更高版本授权。
libmpv 源码 / Source code: https://github.com/mpv-player/mpv
Windows 构建 / Windows builds: https://github.com/zhongfly/mpv-winbuild
用户可自行替换兼容版本的 libmpv 动态库。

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
			Role:         "媒体播放引擎（动态加载）",
			License:      "LGPL-2.1+（动态加载）",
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
			Role:         "Brotli 解压缩",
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
