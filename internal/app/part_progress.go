package app

import (
	"iter"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) recordPart(v media.Video) {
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
func (a *App) partResume(v media.Video) float64 {
	if !a.cfg.Peek().Player.AutoResume {
		return 0
	}
	r := a.progressFor(v, a.historyUID, 0, 0)
	if r.fraction >= 1 {
		return 0
	}
	return max(0, r.position)
}

func (a *App) partBadge(p theme.Palette, v media.Video) {
	ui.DynamicOn(func() string {
		r := a.progressFor(v, a.historyUID, 0, 0)
		if r.fraction >= 1 {
			return "已看完"
		}
		if r.position > 0 {
			return stamp(seconds(r.position))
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
		label := "继续观看第 " + countLabel(int64(v.index)) + " 集 · " + stamp(seconds(float64(v.pos)))
		if v.pos == 0 {
			label = "重新观看第 " + countLabel(int64(v.index)) + " 集"
		}
		w.ActionButton(ui.ButtonBase(), w.Play, label).Style(s.TextColor(p.AccentText), s.Background(p.AccentSoft), s.Padding(7, 10), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer)).OnClick(func() { play(v.cid, float64(v.pos)) })
	})
}
