package app

import (
	"math"
	"slices"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const defaultFontChoice = "默认字体"

func (a *App) danmakuFontSettings(p theme.Palette) {
	if a.danmakuFonts == nil {
		a.danmakuFonts = ui.NewSignalFunc([]string(nil), nil)
		ctx, post := a.lifetime, a.post
		go func() {
			names := append([]string{defaultFontChoice}, w.CJKFontFamilies()...)
			post(func() {
				if ctx.Err() == nil {
					a.danmakuFonts.Set(names)
				}
			})
		}()
	}
	ui.Dynamic(func() {
		names := a.danmakuFonts.Get()
		if names == nil {
			a.settingRow("字体", "", func() { ui.Text("正在读取本机字体…").Style(theme.Caption, s.TextColor(p.TextMuted)) })
			return
		}
		chosen := func() string { return a.cfg.Get().Player.DanmakuFontFamily }
		ui.DynamicOn(func() bool { return chosen() != "" && !slices.Contains(names, chosen()) }, func(missing bool) {
			desc := "按名称搜索本机支持中日韩文字的字体"
			name := ui.Untrack(chosen)
			if missing {
				desc = "本机未找到「" + name + "」，已使用默认字体"
			}
			if name == "" || missing {
				name = defaultFontChoice
			}
			a.settingRow("字体", desc, func() {
				selected := ui.NewSignal(name)
				ui.Combobox(selected, names).Label("弹幕字体").OnChange(func() {
					family := selected.Peek()
					if family == defaultFontChoice {
						family = ""
					}
					a.change(func(c *store.Config) { c.Player.DanmakuFontFamily = family })
				}).Style(s.Width(232))
			})
		})
	})
	a.settingRow("字重", "可用字重取决于所选字体", func() {
		w.SegmentedControl(p, []string{"常规", "中等", "半粗", "粗体"}, func() int {
			return (a.cfg.Get().Player.DanmakuFontWeight - 400) / 100
		}, func(i int) {
			a.change(func(c *store.Config) { c.Player.DanmakuFontWeight = 400 + i*100 })
		}, 254)
	})
}

func (a *App) danmakuPreview() {
	ctx := ui.Current()
	scale := ctx.Scale()
	font := ui.NewMemo(func() ui.Font { return bulletFont(a.cfg.Get().Player) })
	ui.Box().Style(s.Width(s.Fill), s.Padding(6, 16, 10)).Children(func() {
		panel := ui.Box().Label("弹幕预览").Style(s.Width(s.Fill), s.Height(func() float32 {
			return 2*(font.Get().Size+10) + 16
		}), s.Overflow(s.Clip), s.Radius(theme.RadiusSM), ui.GradientFill(ui.LinearGradient{
			From: s.Hex("#20273B"), To: s.Hex("#EEF2F8"), Angle: 82, Start: .32, End: .68,
		}))
		visible := panel.InView(ui.InViewOptions{})
		var lines [2]bullet
		ui.Effect(func() {
			face := font.Get()
			lines[0] = shapeBullet("这段太精彩了！", 0xffffff, face)
			lines[1] = shapeBullet("前方高能 2333", 0xff2525, face)
		})
		ui.Effect(func() {
			a.cfg.Get()
			theme.ReduceMotion.Get()
			if visible.Get() {
				panel.Repaint()
			}
		})
		var last time.Time
		var distance float64
		panel.Draw(func(p *ui.Painter, r ui.Rect) {
			if !visible.Peek() || r.W <= 0 {
				return
			}
			cfg := a.cfg.Peek().Player
			moving := !theme.ReduceMotion.Peek() && !p.ReduceMotion()
			if moving {
				now := p.Now()
				if !last.IsZero() {
					distance += min(.1, now.Sub(last).Seconds()) * danmakuSpeed(cfg.DanmakuSpeedScale)
				}
				last = now
				p.AnimationFrame()
			}
			sc := max(float32(.1), scale.Peek()*ctx.Zoom())
			align := func(v float32) float32 { return float32(math.Round(float64(v*sc))) / sc }
			p.Clip(r, theme.RadiusSM, func() {
				for i, t := range lines {
					if len(t.glyphs) == 0 {
						continue
					}
					step := max(r.W/2, t.width+32)
					x := (step - t.width) / 2
					if moving {
						x -= float32(math.Mod(distance, float64(step)))
					}
					y := r.Y + 11 + float32(i)*(font.Peek().Size+10) + t.ascent
					for ; x < r.W; x += step {
						drawBullet(p, t, align(r.X+x), align(y), float32(cfg.DanmakuOpacity), cfg.DanmakuEffect)
					}
				}
			})
		})
	})
}
