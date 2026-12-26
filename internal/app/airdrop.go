package app

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/danmaku"
	"github.com/ZiyuZ/PiliFlow/internal/sponsorblock"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The fetchers publish immutable snapshots. Discard results overtaken by a page,
// segment, duration update or a switch to a different episode.
func (a *App) watchAirdrops(id tabs.TabID) {
	ctx := ui.Current()
	var stop func()
	var watched *playback
	invalidate := func() {
		if stop != nil {
			stop()
			stop = nil
		}
		if watched != nil {
			watched.vod.airdropGen++
			watched = nil
		}
	}
	ui.OnCleanup(invalidate)
	enabled := ui.NewMemo(func() bool { return a.cfg.Get().Player.DanmakuAirdrop })
	ui.Effect(func() {
		invalidate()
		b := a.live.Get()
		if !enabled.Get() || !b.isVOD() || b.id != id {
			return
		}
		dm, comments := b.dm.Get(), b.vod.comments.Get()
		duration := a.ctrl.Duration.Get().Seconds()
		if duration <= 0 {
			duration = b.vod.dmDuration
		}
		var items []bili.DanmakuItem
		var list []bili.Comment
		if dm != nil {
			items = dm.items
		}
		if comments != nil {
			list = comments.items
		}
		watched = b
		b.vod.airdropGen++
		ticket, cid := b.vod.airdropGen, b.vod.dmCID
		stop = ctx.After(200*time.Millisecond, func() {
			if ticket != b.vod.airdropGen || b.ctx.Err() != nil {
				return
			}
			go func() {
				points := danmaku.DetectAirdrops(items, list, duration)
				if b.ctx.Err() != nil {
					return
				}
				ctx.Post(func() {
					if ticket == b.vod.airdropGen && b.ctx.Err() == nil && b.vod.dmCID == cid && a.live.Peek() == b {
						b.vod.airdrops.Set(points)
					}
				})
			}()
		})
	})
}

func (a *App) timelineDrops() []danmaku.AirdropPoint {
	var local []danmaku.AirdropPoint
	if b := a.live.Get(); b.isVOD() && a.cfg.Get().Player.DanmakuAirdrop {
		local = b.vod.airdrops.Get()
	}
	if t := a.communityTimeline(); t != nil {
		points := t.community.Get()
		if !a.cfg.Get().Player.CommunityHighlights {
			points = slices.DeleteFunc(slices.Clone(points), func(pt danmaku.AirdropPoint) bool { return pt.Category == sponsorblock.Highlight })
		}
		return mergeDrops(points, local)
	}
	return local
}

func (a *App) jumpDrop(b *playback, pt danmaku.AirdropPoint) {
	if pt.Category == sponsorblock.Highlight {
		a.seek(seconds(pt.TriggerSec))
		return
	}
	if pt.Category != "" {
		a.skipCommunity(b, pt, false)
		return
	}
	b.dismissDrop(pt)
	a.seek(seconds(pt.TargetSec))
	if a.toast != nil {
		a.toast("已空降至 " + stamp(seconds(pt.TargetSec)))
	}
}

func (b *playback) dismissDrop(pt danmaku.AirdropPoint) {
	seen := maps.Clone(b.vod.dismissedDrops.Peek())
	seen[pt.TargetSec] = true
	b.vod.dismissedDrops.Set(seen)
}

func (a *App) airdropPrompt(id tabs.TabID, p theme.Palette, open func() bool) {
	ui.DynamicOn(a.live.Get, func(b *playback) {
		if !b.isVOD() || b.id != id {
			return
		}
		points := ui.NewMemoFunc(a.timelineDrops, nil)
		type prompt struct {
			point danmaku.AirdropPoint
			undo  *skipUndo
		}
		active := func() prompt {
			if b.vod.resumePromptSec.Get() <= 0 {
				if t := a.communityTimeline(); t != nil && t.undoSkip.Get() != nil {
					return prompt{undo: t.undoSkip.Get()}
				}
				pos := a.ctrl.Progress.Get().Seconds()
				seen := b.vod.dismissedDrops.Get()
				for _, pt := range points.Get() {
					if seen[pt.TargetSec] {
						continue
					}
					if pt.Category != "" {
						if inCommunitySegment(pt, pos) && a.cfg.Get().Player.CommunityPrompt && !slices.Contains(a.cfg.Get().Player.CommunityAuto, pt.Category) {
							return prompt{point: pt}
						}
					} else if pos >= pt.TriggerSec-2 && pos < pt.TargetSec-3 {
						return prompt{point: pt}
					}
				}
			}
			return prompt{}
		}
		ui.DynamicOn(active, func(v prompt) {
			pt := v.point
			if v == (prompt{}) {
				return
			}
			ui.Row().Label("空降提示").OnPointer(blockStage).Style(theme.HintMotion(), s.Position(s.Absolute), s.Left(18), s.Bottom(186), s.When(open, s.Left(12)), s.Padding(5, 7, 5, 14), s.Gap(8), s.Align(s.Center), s.Radius(theme.RadiusPill), s.Background(p.OverlaySurface), s.BorderWidth(1), s.BorderColor(p.OverlayBorder), theme.OverlayShadow).MaterialFunc(func() ui.Material { return a.overlayMaterial(false, false) }).Children(func() {
				text, action := fmt.Sprintf("%s → %s（%d 人指路）", pt.Label, stamp(seconds(pt.TargetSec)), pt.Votes), "空降"
				jump, dismiss := func() { a.jumpDrop(b, pt) }, func() { b.dismissDrop(pt) }
				if v.undo != nil {
					text, action = "已跳过"+v.undo.name, "撤销"
					t := b.vod.timeline.Peek()
					jump = func() {
						if a.live.Peek() == b && b.vod.timeline.Peek() == t && t.undoSkip.Peek() == v.undo {
							a.seek(v.undo.from)
						}
					}
					dismiss = func() { t.undoSkip.Set(nil) }
				} else if pt.Category != "" {
					ui.Box().Style(s.Size(9), s.Radius(theme.RadiusPill), s.Background(communityKinds[pt.Category].color))
					text, action = pt.Label+" · 至 "+stamp(seconds(pt.TargetSec)), "跳过"
				}
				ui.Text(text).Style(theme.Caption, s.TextColor(p.Text))
				ui.PrimaryButton(action).Style(s.Padding(5, 12), s.Radius(theme.RadiusPill)).OnClick(jump)
				ui.ButtonBase().Label("关闭空降提示").Style(theme.TapMotion(), s.Padding(4, 6), s.Radius(theme.RadiusPill), s.Cursor(s.CursorPointer), s.Hover(s.Background(p.OverlayHover))).OnClick(dismiss).Children(func() { ui.Text("×").Style(s.TextColor(p.TextSecondary)) })
			})
		})
	})
}

func (a *App) airdropChips(b *playback, p theme.Palette) {
	ui.Dynamic(func() {
		points := a.timelineDrops()
		if len(points) == 0 {
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(5), s.MarginBottom(8)).Children(func() {
			for _, pt := range points {
				ui.Button(pt.Label+" → "+stamp(seconds(pt.TargetSec))).Style(theme.Caption, s.Padding(5, 9), s.Radius(theme.RadiusPill), s.Background(p.AccentSoft), s.TextColor(p.AccentText)).OnClick(func() { a.jumpDrop(b, pt) })
			}
		})
	})
}
