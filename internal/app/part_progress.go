package app

import (
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"iter"
	"time"
)

func (a *App) recordPart(v tabs.VideoSnapshot) {
	b := a.live.Peek()
	if !b.isVOD() || v.CID <= 0 || v.BVID == "" || v.DurationSec <= 0 || v.IsPGC {
		return
	}
	d := b.vod.detail.Peek()
	if d == nil || len(d.Pages) < 2 && d.Season == nil {
		return
	}
	if a.parts == nil {
		a.parts = make(map[int64]store.PartProgress)
	}
	a.parts[v.CID] = store.PartProgress{BVID: v.BVID, Position: v.PositionSec, Duration: v.DurationSec, Updated: time.Now().UnixMilli()}
}
func (a *App) partResume(cid int64) float64 {
	if a.cfg.Peek().Player.Incognito || !a.cfg.Peek().Player.AutoResume {
		return 0
	}
	r := a.parts[cid]
	if r.Position >= r.Duration-1 {
		return 0
	}
	return r.Position
}

func (a *App) partBadge(p theme.Palette, v tabs.VideoSnapshot) {
	bar := a.historyBar(v, 0, 0)
	ui.DynamicOn(func() string {
		if a.cfg.Get().Player.Incognito {
			return ""
		}
		fraction := bar()
		if r, ok := a.parts[v.CID]; ok {
			if r.Position >= r.Duration-1 {
				return "已看完"
			}
			if r.Position > 0 {
				return stamp(seconds(r.Position))
			}
		}
		if fraction >= 1 {
			return "已看完"
		}
		if fraction > 0 {
			return stamp(seconds(float64(fraction) * v.DurationSec))
		}
		return ""
	}, func(label string) {
		if label != "" {
			ui.Text(label).Style(theme.Micro, s.NoShrink(true), s.TextColor(p.AccentText))
		}
	})
}

func (a *App) lastPartButton(p theme.Palette, ids iter.Seq[int64], play func(int64, float64)) {
	type last struct {
		cid   int64
		index int
		pos   int
	}
	ui.DynamicOn(func() last {
		if a.cfg.Get().Player.Incognito {
			return last{}
		}
		a.historyVersion.Get()
		b := a.live.Get()
		if !b.isVOD() {
			return last{}
		}
		current := a.video(b.id).CID
		var latest int64
		var out last
		i := 0
		for cid := range ids {
			i++
			r, ok := a.parts[cid]
			if cid == current && ok {
				r = b.vod.entryProgress
			}
			if r.Updated > latest {
				latest = r.Updated
				out = last{cid, i, int(r.Position)}
				if r.Position >= r.Duration-1 {
					out.pos = 0
				}
			}
		}
		return out
	}, func(v last) {
		if v.cid == 0 {
			return
		}
		label := "继续上次 · 第 " + countLabel(int64(v.index)) + " 集  " + stamp(seconds(float64(v.pos)))
		if v.pos == 0 {
			label = "重看上次 · 第 " + countLabel(int64(v.index)) + " 集"
		}
		w.ActionButton(ui.ButtonBase(), w.Play, label).Style(s.TextColor(p.AccentText), s.Background(p.AccentSoft), s.Padding(7, 10), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer)).OnClick(func() { play(v.cid, float64(v.pos)) })
	})
}
