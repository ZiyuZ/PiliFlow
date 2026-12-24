package app

import (
	"context"
	"sort"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) selectSubtitle(b *playback, t bili.SubtitleTrack) {
	if b.cancelSub != nil {
		b.cancelSub()
	}
	b.activeSub.Set(t.ID)
	b.subCues.Set(nil)
	if t.ID == 0 {
		return
	}
	ctx, cancel := context.WithCancel(b.ctx)
	b.cancelSub = cancel
	client := a.bili
	fetchPlayback(a, ctx, func(ctx context.Context) ([]bili.SubtitleCue, error) { return client.FetchSubtitleCues(ctx, t.URL) }, func(rows []bili.SubtitleCue, err error) {
		if err != nil {
			b.activeSub.Set(0)
			a.toast("字幕加载失败")
			return
		}
		b.subCues.Set(rows)
	})
}

// Prefix maxima let the search include long cues overlapping shorter ones.
func cueLookup(cues []bili.SubtitleCue) func(float64) string {
	ends := make([]float64, len(cues))
	var end float64
	for i, c := range cues {
		end = max(end, c.To)
		ends[i] = end
	}
	return func(pos float64) string {
		i := sort.Search(len(ends), func(i int) bool { return ends[i] >= pos })
		var lines string
		for ; i < len(cues) && cues[i].From <= pos; i++ {
			if pos <= cues[i].To {
				if lines != "" {
					lines += "\n"
				}
				lines += cues[i].Content
			}
		}
		return lines
	}
}

func (a *App) subtitleOverlay(id tabs.TabID, p theme.Palette, hidden func() bool) {
	ui.DynamicOn(a.live.Get, func(b *playback) {
		if b == nil || b.id != id {
			return
		}
		ui.Dynamic(func() {
			cues := b.subCues.Get()
			if len(cues) == 0 {
				return
			}
			lookup := cueLookup(cues)
			passive := func(float32, float32, ui.Rect) bool { return false }
			ui.Box().HitTest(passive).Style(s.Position(s.Absolute), s.Bottom(112), s.Left(0), s.Right(0), s.Align(s.Center), s.Justify(s.Center),
				s.When(func() bool { return a.video(id).DrawerOpen }, s.Right(theme.DrawerWidth)),
				s.When(hidden, s.Bottom(34)), ui.Animate(ui.Untrack(theme.TransitionDrawer))).Children(func() {
				ui.DynamicOn(func() string { return lookup(a.ctrl.Position.Get().Seconds()) }, func(line string) {
					if line == "" {
						return
					}
					ui.Text(line).HitTest(passive).Style(s.MaxWidth(s.Percent(78)), s.TextAlign(s.Center), s.FontSize(17), s.FontWeight(600), s.LineHeight(1.4), s.TextColor(s.RGBA(255, 255, 255, 1)), s.Background(s.RGBA(8, 10, 14, .72)), s.Padding(5, 12), s.Radius(theme.RadiusSM))
				})
			})
		})
	})
}
func (a *App) resumePrompt(id tabs.TabID, p theme.Palette) {
	ui.DynamicOn(a.live.Get, func(b *playback) {
		if b == nil || b.id != id {
			return
		}
		ui.DynamicOn(b.resumePromptSec.Get, func(sec float64) {
			if sec <= 0 {
				return
			}
			dismiss := func() { b.resumePromptSec.Set(0) }
			ui.Row().OnPointer(blockStage).Style(s.Position(s.Absolute), s.Left(22), s.Bottom(124), s.Align(s.Center), s.Padding(4), s.Background(p.OverlaySurface), s.Radius(theme.RadiusMD)).Children(func() {
				ui.Button("从 " + stamp(seconds(sec)) + " 续播").OnClick(func() { a.ctrl.Seek(seconds(sec)); dismiss() })
				w.IconButton(w.X, "忽略续播", dismiss, s.Size(26))
			})
		})
	})
}

func (a *App) subtitleButton(b *playback, p theme.Palette) {
	ui.Dynamic(func() {
		tracks := b.subtitles.Get()
		if len(tracks) == 0 {
			return
		}
		ui.ButtonBase().Label("字幕").Style(s.Padding(6), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.OverlayHover))).PopoverMenuButton(func(m *ui.Menu) {
			styleMenu(m)
			m.Item("关闭字幕").Radio(b.activeSub.Get() == 0).OnClick(func() { a.selectSubtitle(b, bili.SubtitleTrack{}) })
			for _, t := range tracks {
				label := t.LanDoc
				if label == "" {
					label = t.Lan
				}
				if t.IsAI && !strings.Contains(strings.ToUpper(label), "AI") {
					label += "（AI）"
				}
				m.Item(label).Radio(b.activeSub.Get() == t.ID).OnClick(func() { a.selectSubtitle(b, t) })
			}
		}).Children(func() {
			ui.Text("字幕").Style(theme.Caption, s.When(func() bool { return b.activeSub.Get() != 0 }, s.TextColor(p.Accent)))
		})
	})
}
