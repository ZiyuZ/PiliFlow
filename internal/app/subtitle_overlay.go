package app

import (
	"context"
	"math"
	"os"
	"sort"
	"strings"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func preferredSubtitle(tracks []bili.SubtitleTrack, pref string) bili.SubtitleTrack {
	if pref == "prefer_human" || pref == "auto" {
		for _, t := range tracks {
			if !t.IsAI {
				return t
			}
		}
		if pref == "auto" && len(tracks) > 0 {
			return tracks[0]
		}
	}
	return bili.SubtitleTrack{}
}

func (a *App) loadSubtitle(b *playback, path string) {
	if a.live.Peek() != b || b.ctx.Err() != nil {
		return
	}
	if b.vod.cancelSub != nil {
		b.vod.cancelSub()
	}
	ctx, cancel := context.WithCancel(b.ctx)
	b.vod.cancelSub = cancel
	cid := a.video(b.id).CID
	fetchPlayback(a, ctx, func(context.Context) ([]bili.SubtitleCue, error) {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		return bili.ParseSubtitleFile(path, data)
	}, func(cues []bili.SubtitleCue, err error) {
		if a.live.Peek() != b || a.video(b.id).CID != cid {
			return
		}
		if err != nil {
			a.toast("字幕加载失败 · " + err.Error())
			return
		}
		b.vod.activeSub.Set(-1)
		b.vod.subCues.Set(cues)
		a.toast("已加载本地字幕")
	})
}

func (a *App) importSubtitle(b *playback) {
	files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "加载本地字幕", Filters: []mygo.FileFilter{{Name: "字幕", Extensions: []string{"srt", "vtt", "json"}}}})
	if err != nil {
		a.toast("无法打开字幕文件")
		return
	}
	if len(files) == 0 {
		return
	}
	a.loadSubtitle(b, files[0])
}

func (a *App) selectSubtitle(b *playback, t bili.SubtitleTrack) {
	if b.vod.cancelSub != nil {
		b.vod.cancelSub()
	}
	b.vod.activeSub.Set(t.ID)
	b.vod.subCues.Set(nil)
	if t.ID == 0 {
		return
	}
	ctx, cancel := context.WithCancel(b.ctx)
	b.vod.cancelSub = cancel
	client := a.bili
	fetchPlayback(a, ctx, func(ctx context.Context) ([]bili.SubtitleCue, error) { return client.FetchSubtitleCues(ctx, t.URL) }, func(rows []bili.SubtitleCue, err error) {
		if err != nil {
			b.vod.activeSub.Set(0)
			a.toast("字幕加载失败")
			return
		}
		b.vod.subCues.Set(rows)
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
	// Reuse the rendered line until the next cue boundary, including overlapping cues.
	var last, next float64
	var cached string
	return func(pos float64) string {
		if pos >= last && pos < next {
			return cached
		}
		last, next = pos, math.Inf(1)
		i := sort.Search(len(ends), func(i int) bool { return ends[i] >= pos })
		var lines string
		for ; i < len(cues); i++ {
			if cues[i].From > pos {
				next = min(next, cues[i].From)
				break
			}
			if pos <= cues[i].To {
				next = min(next, math.Nextafter(cues[i].To, math.Inf(1)))
				if lines != "" {
					lines += "\n"
				}
				lines += cues[i].Content
			}
		}
		cached = lines
		return lines
	}
}

func (a *App) subtitleOverlay(id tabs.TabID, p theme.Palette, hidden func() bool) {
	ui.DynamicOn(a.live.Get, func(b *playback) {
		if !b.isVOD() || b.id != id {
			return
		}
		ui.Dynamic(func() {
			cues := b.vod.subCues.Get()
			if len(cues) == 0 {
				return
			}
			lookup := cueLookup(cues)
			type appearance struct {
				SubtitleFontSize, SubtitleBottomPx int
				SubtitleBgOpacity                  float64
			}
			ui.DynamicOn(func() appearance {
				c := a.cfg.Get().Player
				return appearance{c.SubtitleFontSize, c.SubtitleBottomPx, c.SubtitleBgOpacity}
			}, func(cfg appearance) {
				passive := func(float32, float32, ui.Rect) bool { return false }
				ui.Box().HitTest(passive).Style(s.Position(s.Absolute), s.Bottom(112), s.Left(0), s.Right(0), s.Align(s.Center), s.Justify(s.Center),
					s.When(func() bool { return a.video(id).DrawerOpen }, s.Right(theme.DrawerWidth)),
					s.When(hidden, s.Bottom(cfg.SubtitleBottomPx)), ui.Animate(ui.Untrack(theme.TransitionDrawer))).Children(func() {
					ui.DynamicOn(func() string { return lookup(a.ctrl.Position.Get().Seconds()) }, func(line string) {
						if line == "" {
							return
						}
						ui.Text(line).HitTest(passive).Style(s.MaxWidth(s.Percent(78)), s.TextAlign(s.Center), s.FontSize(cfg.SubtitleFontSize), s.FontWeight(600), s.LineHeight(1.4), s.TextColor(s.RGBA(255, 255, 255, 1)), s.Background(s.RGBA(8, 10, 14, float32(cfg.SubtitleBgOpacity))), s.Padding(5, 12), s.Radius(theme.RadiusSM))
					})
				})
			})
		})
	})
}

func (a *App) resumePrompt(id tabs.TabID, p theme.Palette) {
	ui.DynamicOn(a.live.Get, func(b *playback) {
		if !b.isVOD() || b.id != id {
			return
		}
		ui.DynamicOn(b.vod.resumePromptSec.Get, func(sec float64) {
			if sec <= 0 {
				return
			}
			dismiss := func() { b.vod.resumePromptSec.Set(0) }
			ui.Row().OnPointer(blockStage).Style(s.Position(s.Absolute), s.Left(22), s.Bottom(124), s.Align(s.Center), s.Padding(4), s.Background(p.OverlaySurface), s.Radius(theme.RadiusMD)).Children(func() {
				ui.Button("从 " + stamp(seconds(sec)) + " 续播").OnClick(func() { a.seek(seconds(sec)); dismiss() })
				w.IconButton(w.X, "忽略续播", dismiss, s.Size(26))
			})
		})
	})
}

func (a *App) subtitleButton(b *playback, p theme.Palette) {
	ui.Dynamic(func() {
		tracks := b.vod.subtitles.Get()

		ui.ButtonBase().Label("字幕").Style(s.Padding(6), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.OverlayHover))).PopoverMenuButton(func(m *ui.Menu) {
			styleMenu(m)
			m.Item("加载本地字幕 (SRT/VTT/JSON)…").Radio(b.vod.activeSub.Get() == -1).OnClick(func() { a.importSubtitle(b) })
			m.Item("关闭字幕").Radio(b.vod.activeSub.Get() == 0).OnClick(func() { a.selectSubtitle(b, bili.SubtitleTrack{}) })
			for _, t := range tracks {
				label := t.LanDoc
				if label == "" {
					label = t.Lan
				}
				if t.IsAI && !strings.Contains(strings.ToUpper(label), "AI") {
					label += "（AI）"
				}
				m.Item(label).Radio(b.vod.activeSub.Get() == t.ID).OnClick(func() { a.selectSubtitle(b, t) })
			}
		}).Children(func() {
			ui.Text("字幕").Style(theme.Caption, s.When(func() bool { return b.vod.activeSub.Get() != 0 }, s.TextColor(p.Accent)))
		})
	})
}
