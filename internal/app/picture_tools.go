package app

import (
	"fmt"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type pictureView struct {
	zoom, x, y float32
	turns      int
	mirror     bool
}

func (v pictureView) apply(pose s.Transform, size ui.Size, ratio float32) s.Transform {
	pose.Scale *= max(1, v.zoom)
	pose.X += v.x
	pose.Y += v.y
	pose.Rotate = float32(v.turns * 90)
	if v.mirror {
		pose.ScaleX = -1
	}
	if v.turns%2 != 0 && ratio > 0 && size.Width > 0 && size.Height > 0 {
		w, h := min(size.Width, size.Height*ratio), min(size.Height, size.Width/ratio)
		pose.Scale *= min(size.Width/h, size.Height/w)
	}
	return pose
}

func (a *App) pictureMenu(id tabs.TabID, p theme.Palette, t *timelineView) func(*w.Menu) {
	open := ui.NewSignal(false)
	menu := func(m *w.Menu) {
		v := a.picture.Get()
		for _, scale := range []float32{1, 1.1, 1.25, 1.5, 2, 3} {
			m.Radio(fmt.Sprintf("缩放 %.0f%%", scale*100), max(1, v.zoom) == scale).OnClick(func() { v.zoom = scale; v.x, v.y = 0, 0; a.picture.Set(v) })
		}
		m.Separator()
		m.Item("顺时针旋转 90°").OnClick(func() { v.turns = (v.turns + 1) % 4; v.x, v.y = 0, 0; a.picture.Set(v) })
		m.Checked("水平镜像", v.mirror).OnClick(func() { v.mirror = !v.mirror; a.picture.Set(v) })
		m.Item("还原画面").OnClick(func() { a.picture.Set(pictureView{}) })
		if t != nil && a.currentTimeline(id) != nil && a.cfg.Get().Player.TimelineShots {
			m.Separator()
			m.Item("画面速览").OnClick(func() { t.requestShots(); open.Set(true) })
		}
	}
	if t == nil {
		return menu
	}
	w.DialogFrame(p, open, "画面速览", 580, 12, func(panel ui.Element, p theme.Palette) {
		panel.Style(s.MaxHeight(s.Percent(90)))
		close := func() { open.Set(false) }
		w.DialogTitle("画面速览", "关闭速览", close, nil)
		ui.DynamicOn(t.shots.Get, func(shots *bili.VideoShots) {
			if shots == nil {
				label := ui.NewSignal("正在读取缩略图…")
				ui.OnCleanup(ui.Current().After(4*time.Second, func() { label.Set("暂时没有可用的缩略图") }))
				ui.Text(label.Get).Style(theme.Caption, s.TextColor(p.TextMuted))
				return
			}
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(400)).Children(func() {
				ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(3, s.Fr(1))), s.Gap(8)).Children(func() {
					count := min(9, len(shots.Index))
					for i := 0; i < count; i++ {
						at := shots.Index[i*len(shots.Index)/count]
						ui.ButtonBase().Label("跳转至 "+stamp(seconds(float64(at)))).Style(theme.TapMotion(), s.Overflow(s.Clip), s.Cursor(s.CursorPointer), s.Radius(theme.RadiusSM), s.Padding(3), s.Align(s.Center), s.Hover(s.Background(p.OverlayHover))).OnClick(func() {
							close()
							if a.tabs.PlayingID.Peek() == id && t.shots.Get() == shots {
								a.seek(seconds(float64(at)))
							}
						}).Children(func() {
							t.preview(func() float64 { return float64(at) })
							ui.Text(stamp(seconds(float64(at)))).Style(theme.Caption, theme.Tabular, s.TextColor(p.Text))
						})
					}
				})
			})
		})
	})
	return menu
}
