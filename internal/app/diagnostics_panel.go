package app

import (
	"fmt"

	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func cacheSpeed(d player.Diagnostics) string {
	bps := d.CacheSpeedBps
	if bps < 0 || bps == 0 && !d.CacheSpeedKnown {
		return ""
	}
	if bps < 1024 {
		return fmt.Sprintf("%d B/s", bps)
	}
	if bps >= 1024*1024 {
		return fmt.Sprintf("%.2f MB/s", float64(bps)/(1024*1024))
	}
	return fmt.Sprintf("%.0f KB/s", float64(bps)/1024)
}

func (a *App) diagnosticsPanel(p theme.Palette, material func() ui.Material, closePanel func()) {
	c := a.ctrl
	diagnose := func() (player.StutterKind, string) {
		return c.Diag.Get().StutterDiagnosis(c.Source.Get().Kind == player.KindLive, c.Status.Get(), c.Rate.Get())
	}
	ui.Column().OnPointer(blockStage).Style(s.Position(s.Absolute), s.Left(18), s.Top(18), s.Width(312), s.Padding(12, 16, 16), s.Gap(8), s.Background(p.OverlaySurface), s.BorderWidth(1), s.BorderColor(p.OverlayBorder), s.Radius(theme.RadiusMD), theme.OverlayShadow, s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)), ui.Animate(ui.Untrack(theme.TransitionOverlay))).MaterialFunc(material).Children(func() {
		ui.Row().Children(func() {
			ui.Text("播放信息").Style(theme.HUDTitle, s.TextColor(p.Text))
			ui.Spacer()
			w.IconButton(w.X, "关闭播放信息", closePanel, s.Size(24))
		})
		ui.Box().Style(s.Height(1), s.Background(p.Hairline))
		ui.Row().Children(func() {
			ui.Text("状态诊断").Style(theme.Caption, s.TextColor(p.TextMuted))
			ui.Spacer()
			ui.Text(func() string {
				_, text := diagnose()
				return text
			}).Style(theme.Mono, s.FontWeight(600), s.MaxLines(1), s.TextColor(func() s.Color {
				kind, _ := diagnose()
				switch kind {
				case player.StutterNetwork:
					return s.Hex("#FBBF24")
				case player.StutterLocal:
					return s.Hex("#FB7185")
				default:
					return s.Hex("#34D399")
				}
			}))
		})
		metric := func(label string, value func(player.Diagnostics) string) {
			ui.Row().Children(func() {
				ui.Text(label).Style(theme.Caption, s.TextColor(p.TextMuted))
				ui.Spacer()
				ui.Text(func() string {
					v := value(c.Diag.Get())
					if v == "" {
						return "—"
					}
					return v
				}).Style(theme.Mono, s.TextColor(p.Text), s.MaxLines(1))
			})
		}
		metric("CPU（整机 / 应用）", func(player.Diagnostics) string { return a.playLog.latest.Get().cpu })
		metric("界面响应延迟", func(player.Diagnostics) string {
			load := a.playLog.latest.Get()
			if load.cpu == "" {
				return ""
			}
			return fmt.Sprintf("%d ms", load.delay.Milliseconds())
		})
		metric("播放引擎", func(d player.Diagnostics) string { return d.BackendName })
		metric("渲染路径", func(d player.Diagnostics) string { return d.RenderPath })
		metric("硬件解码", func(d player.Diagnostics) string { return d.HWDec })
		metric("视频编码", func(d player.Diagnostics) string { return d.VideoCodec })
		metric("片源分辨率", func(d player.Diagnostics) string {
			if d.Width <= 0 || d.Height <= 0 {
				return ""
			}
			return fmt.Sprintf("%d × %d", d.Width, d.Height)
		})
		metric("渲染分辨率", func(d player.Diagnostics) string {
			if d.VideoHidden {
				return "已暂停渲染"
			}
			if d.RenderWidth <= 0 || d.RenderHeight <= 0 {
				return ""
			}
			return fmt.Sprintf("%d × %d", d.RenderWidth, d.RenderHeight)
		})
		metric("帧率（输出 / 片源）", func(d player.Diagnostics) string {
			if d.ActualFPS > 0 && d.FPS > 0 {
				return fmt.Sprintf("%.1f / %.1f fps", d.ActualFPS, d.FPS)
			}
			if d.FPS <= 0 {
				return ""
			}
			return fmt.Sprintf("%.2f fps", d.FPS)
		})
		metric("提交帧率 / 最长间隔", func(d player.Diagnostics) string {
			if d.RenderFPS <= 0 {
				return ""
			}
			return fmt.Sprintf("%.1f fps / %d ms", d.RenderFPS, d.MaxFrameGap.Milliseconds())
		})
		metric("网络缓冲", func(d player.Diagnostics) string {
			value := fmt.Sprintf("%.1f 秒", d.CacheDurationSec)
			if d.PausedForCache && d.BufferingPct > 0 && d.BufferingPct < 100 {
				value += fmt.Sprintf("（%d%%）", d.BufferingPct)
			} else if d.CacheDurationSec <= 0 && d.CacheSpeedBps <= 0 && !d.PausedForCache {
				return ""
			}
			if speed := cacheSpeed(d); speed != "" {
				value += " · " + speed
			}
			return value
		})
		metric("累计掉帧", func(d player.Diagnostics) string {
			return fmt.Sprintf("渲染 %d / 解码 %d", d.DroppedFrames, d.DecoderDroppedFrames)
		})
		metric("播放内容", func(d player.Diagnostics) string {
			if d.AudioOnly {
				return "仅音频"
			}
			return "音视频"
		})
	})
}
