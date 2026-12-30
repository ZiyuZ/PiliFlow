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
	// Keep the selected track alive until the local file has parsed successfully.
	if b.vod.cancelImport != nil {
		b.vod.cancelImport()
	}
	ctx, cancel := context.WithCancel(b.ctx)
	b.vod.cancelImport = cancel
	cid := a.video(b.id).CID
	fetchPlayback(a, ctx, func(context.Context) ([]bili.SubtitleCue, error) {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		return bili.ParseSubtitleFile(path, data)
	}, func(cues []bili.SubtitleCue, err error) {
		cancel()
		b.vod.cancelImport = nil
		if a.live.Peek() != b || a.video(b.id).CID != cid {
			return
		}
		if err != nil {
			a.toast("字幕加载失败 · " + err.Error())
			return
		}
		if b.vod.cancelSub != nil {
			b.vod.cancelSub()
			b.vod.cancelSub = nil
		}
		b.vod.activeSub.Set(-1)
		b.vod.subCues.Set(cues)
		a.rememberSubtitles(b)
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

type subtitleState struct {
	activeSub *ui.Signal[int64]
	subCues   *ui.Signal[[]bili.SubtitleCue]
	cancelSub context.CancelFunc
}

func newSubtitleState() subtitleState {
	return subtitleState{activeSub: ui.NewSignal(int64(0)), subCues: ui.NewSignalFunc([]bili.SubtitleCue(nil), nil)}
}

func (a *App) selectSubtitle(b *playback, t bili.SubtitleTrack) {
	if b.vod.cancelImport != nil {
		b.vod.cancelImport()
		b.vod.cancelImport = nil
	}
	if t.ID == 0 || t.ID == b.vod.secondary.activeSub.Peek() {
		a.setTrack(b, &b.vod.secondary, bili.SubtitleTrack{})
	}
	a.setTrack(b, &b.vod.subtitleState, t)
}

func (a *App) setTrack(b *playback, slot *subtitleState, t bili.SubtitleTrack) {
	if slot.cancelSub != nil {
		slot.cancelSub()
		slot.cancelSub = nil
	}
	slot.activeSub.Set(t.ID)
	slot.subCues.Set(nil)
	if t.ID == 0 {
		return
	}
	ctx, cancel := context.WithCancel(b.ctx)
	slot.cancelSub = cancel
	client, key := a.videoClient(), trackKey{a.video(b.id).CID, t.ID}
	fetchPlayback(a, ctx, func(ctx context.Context) ([]bili.SubtitleCue, error) {
		return client.subtitles.get(ctx, key, func(ctx context.Context) ([]bili.SubtitleCue, error) { return client.FetchSubtitleCues(ctx, t.URL) })
	}, func(rows []bili.SubtitleCue, err error) {
		if err != nil {
			slot.activeSub.Set(0)
			if slot == &b.vod.subtitleState {
				a.setTrack(b, &b.vod.secondary, bili.SubtitleTrack{})
			}
			if a.live.Peek() == b {
				a.toast("字幕加载失败")
			}
			return
		}
		if rows == nil {
			rows = []bili.SubtitleCue{}
		}
		slot.subCues.Set(rows)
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

// centerX is the video's offset from the stage center. The drawer can occupy
// a black bar, move the video partway, or float above an unmoved picture.
type subtitleFrame struct {
	size           ui.Size
	centerX, right float32
}

func (f subtitleFrame) fontSize(base int) float32 {
	// Use a 480p reference viewport. The shorter constraint keeps tall and
	// ultrawide windows from enlarging the captions disproportionately.
	scale := min(f.size.Height/480, f.size.Width*9/(16*480))
	return float32(math.Round(float64(float32(base) * min(3.5, max(1, scale)))))
}

func (f subtitleFrame) maxWidth() float32 {
	return max(1, min(f.size.Width*.78, f.size.Width-f.right-32))
}

func (f subtitleFrame) offset(width float32) float32 {
	// Leave short lines centered. Only shift a line if the drawer would cover it.
	return min(f.centerX, (f.size.Width-width)/2-f.right-16)
}

func (a *App) subtitleOverlay(id tabs.TabID, frame func() subtitleFrame, footer func() playerFooter) {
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
			second := cueLookup(b.vod.secondary.subCues.Get())
			area := ui.NewMemo(frame)
			type appearance struct {
				SubtitleFontSize, SubtitleBottomPx int
				SubtitleBgOpacity                  float64
			}
			ui.DynamicOn(func() appearance {
				c := a.cfg.Get().Player
				return appearance{c.SubtitleFontSize, c.SubtitleBottomPx, c.SubtitleBgOpacity}
			}, func(cfg appearance) {
				box := ui.Column().IgnoreInput(true)
				size := box.Size()
				lineSize := ui.NewSignal(ui.Size{})
				bottom := func() float32 {
					f, width := area.Get(), lineSize.Get().Width
					x := (f.size.Width-width)/2 + f.offset(width)
					return max(float32(cfg.SubtitleBottomPx), footer().clearance(x, width))
				}
				ui.Watch(func() float32 {
					height := size.Get().Height
					if height == 0 {
						return 0
					}
					return bottom() + height + 8
				}, func(v, _ float32) { b.vod.subtitleInset.Set(v) })
				ui.OnCleanup(func() { b.vod.subtitleInset.Set(0) })
				box.Style(s.Position(s.Absolute), s.Bottom(bottom), s.Left(0), s.Width(s.Fill), s.Align(s.Center),
					ui.Animate(ui.Untrack(theme.TransitionDrawer))).Children(func() {
					ui.DynamicOn(func() string { pos := a.ctrl.Position.Get().Seconds(); return bilingualLine(lookup(pos), second(pos)) }, func(line string) {
						if line == "" {
							return
						}
						text := ui.Text(line)
						measurePanel(text, lineSize)
						text.Style(s.MaxWidth(func() float32 { return area.Get().maxWidth() }),
							s.X(func() float32 { return area.Get().offset(lineSize.Get().Width) }),
							s.TextAlign(s.Center), s.FontSize(func() float32 { return area.Get().fontSize(cfg.SubtitleFontSize) }),
							s.FontWeight(600), s.LineHeight(1.4), s.TextColor(s.RGBA(255, 255, 255, 1)),
							s.Background(s.RGBA(8, 10, 14, float32(cfg.SubtitleBgOpacity))), s.Padding(5, 12), s.Radius(theme.RadiusSM),
							ui.Animate(ui.Untrack(theme.TransitionDrawer)))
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
			ui.Row().OnPointer(blockStage).Style(theme.HintMotion(), s.Align(s.Center), s.Padding(4), s.Background(p.OverlaySurface), s.Radius(theme.RadiusMD)).MaterialFunc(theme.ControlMaterial).Children(func() {
				ui.Button("从 " + stamp(seconds(sec)) + " 续播").OnClick(func() { a.seek(seconds(sec)); dismiss() })
				w.IconButton(w.X, "忽略续播", dismiss, s.Size(26))
			})
		})
	})
}

func bilingualLine(first, second string) string {
	if first == "" {
		return second
	}
	if second == "" || first == second {
		return first
	}
	return first + "\n" + second
}

func subtitleLabel(t bili.SubtitleTrack) string {
	label := t.LanDoc
	if label == "" {
		label = t.Lan
	}
	if t.IsAI && !strings.Contains(strings.ToUpper(label), "AI") {
		label += "（AI）"
	}
	return label
}

func (a *App) subtitleButton(b *playback, p theme.Palette) {
	ui.Dynamic(func() {
		tracks := b.vod.subtitles.Get()

		w.MenuButton(ui.ButtonBase().Label("字幕").Style(theme.TapMotion(), s.Padding(6), s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.OverlayHover))), func(m *w.Menu) {
			m.Item("搜索字幕全文").OnClick(func() {
				a.tabs.SetDrawer(b.id, true, tabs.DrawerTabTranscript)
			})
			m.Radio("加载本地字幕（SRT、VTT、JSON）…", b.vod.activeSub.Get() == -1).OnClick(func() { a.importSubtitle(b) })
			m.Radio("关闭字幕", b.vod.activeSub.Get() == 0).OnClick(func() { a.selectSubtitle(b, bili.SubtitleTrack{}); a.rememberSubtitles(b) })
			if b.vod.activeSub.Get() != 0 && len(tracks) > 0 {
				m.Submenu("第二字幕", func(m *w.Menu) {
					slot := &b.vod.secondary
					m.Radio("关闭第二字幕", slot.activeSub.Get() == 0).OnClick(func() { a.setTrack(b, slot, bili.SubtitleTrack{}); a.rememberSubtitles(b) })
					for _, t := range tracks {
						if t.ID == b.vod.activeSub.Get() {
							continue
						}
						m.Radio(subtitleLabel(t), slot.activeSub.Get() == t.ID).OnClick(func() { a.setTrack(b, slot, t); a.rememberSubtitles(b) })
					}
				})
			}
			for _, t := range tracks {
				m.Radio(subtitleLabel(t), b.vod.activeSub.Get() == t.ID).OnClick(func() { a.selectSubtitle(b, t); a.rememberSubtitles(b) })
			}
		}).Children(func() {
			ui.Text("字幕").Style(theme.Caption, s.When(func() bool { return b.vod.activeSub.Get() != 0 }, s.TextColor(p.Accent)))
		})
	})
}
