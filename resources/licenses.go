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

var (
	//go:embed licenses/go.txt
	goLicense string
	//go:embed licenses/mygo.txt
	mygoLicense string
	//go:embed licenses/toml.txt
	tomlLicense string
	//go:embed licenses/brotli.txt
	brotliLicense string
	//go:embed licenses/purego.txt
	puregoLicense string
	//go:embed licenses/go-qrcode.txt
	qrcodeLicense string
)

// Credit describes a third-party component and its licensing terms.
type Credit struct {
	Name         string
	Role         string
	License      string
	URL          string
	LicenseTitle string
	LicenseText  string
	Notice       string
	SourceURL    string
	BuildURL     string
}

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
			LicenseText:  LGPL21LicenseText,
			Notice:       "PiliFlow 在运行时动态加载 libmpv，采用 GNU LGPL 2.1 或更高版本。退出应用后，可在应用目录替换兼容的 libmpv-2.dll。",
			SourceURL:    "https://github.com/mpv-player/mpv",
			BuildURL:     "https://github.com/ZiyuZ/PiliFlow/blob/main/.github/workflows/build-libmpv.yml",
		},
		{
			Name:         "Go",
			Role:         "编程语言运行时与工具链",
			License:      "BSD-3-Clause",
			URL:          "https://go.dev",
			LicenseTitle: "BSD 3-Clause License (Go)",
			LicenseText:  goLicense,
		},
		{
			Name:         "MyGo",
			Role:         "Go 原生桌面 UI 框架",
			License:      "MIT License",
			URL:          "https://github.com/egoist/mygo",
			LicenseTitle: "MIT License (MyGo)",
			LicenseText:  mygoLicense,
		},
		{
			Name:         "BurntSushi/toml",
			Role:         "TOML 配置解析",
			License:      "MIT License",
			URL:          "https://github.com/BurntSushi/toml",
			LicenseTitle: "MIT License (BurntSushi/toml)",
			LicenseText:  tomlLicense,
		},
		{
			Name:         "andybalholm/brotli",
			Role:         "直播弹幕解码与程序包解压",
			License:      "MIT License",
			URL:          "https://github.com/andybalholm/brotli",
			LicenseTitle: "MIT License (andybalholm/brotli)",
			LicenseText:  brotliLicense,
		},
		{
			Name:         "ebitengine/purego",
			Role:         "动态库加载",
			License:      "Apache-2.0",
			URL:          "https://github.com/ebitengine/purego",
			LicenseTitle: "Apache License 2.0 (ebitengine/purego)",
			LicenseText:  puregoLicense,
		},
		{
			Name:         "skip2/go-qrcode",
			Role:         "登录二维码生成",
			License:      "MIT License",
			URL:          "https://github.com/skip2/go-qrcode",
			LicenseTitle: "MIT License (skip2/go-qrcode)",
			LicenseText:  qrcodeLicense,
		},
		{
			Name:         "Go 扩展库",
			Role:         "图像处理、网络和系统接口（x/image、x/net、x/sys）",
			License:      "BSD-3-Clause",
			URL:          "https://go.dev/pkg/#subrepo",
			LicenseTitle: "BSD 3-Clause License (Go 扩展库)",
			LicenseText:  goLicense,
		},
	}
}
