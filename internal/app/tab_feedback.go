package app

import (
	"fmt"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/media"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	w "github.com/ZiyuZ/PiliFlow/internal/ui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// One event per gesture, even when the same tab is opened twice.
type tabCue struct {
	id, origin tabs.TabID
	at         ui.Point
	added      int
	cover      string
}

// Keep the source identity when a virtualized row moves (e.g. recent opens).
// A repost can share a video with another card in the same feed.
type cardAction struct {
	previewTime func() time.Duration
	app         *App
	video       media.Video
	key         string
}

func (a *App) bindCard(c *w.Card, v media.Video) *cardAction {
	if c.Progress == nil && !v.IsLive && !v.IsPGC && v.ID != "" {
		c.Progress = a.historyBar(v, 0, 0)
	}
	action := &cardAction{app: a, video: v, key: v.ID}
	ui.OnCleanup(func() { action.hover(false) })
	c.OpenFeedback = func() string {
		cue := action.background()
		if cue == nil || a.cfg.Get().Navigation.BackgroundFeedback == "tabs" {
			return ""
		}
		if cue.added == 0 {
			return "已在后台"
		}
		return "已在后台打开"
	}
	return action
}

func (c *cardAction) hover(over bool) {
	if over {
		c.app.hoveredCard.Set(c)
	} else if c.app.hoveredCard.Peek() == c {
		c.app.hoveredCard.Set(nil)
	}
}

func (c *cardAction) background() *tabCue {
	a := c.app
	cue := a.tabCue.Get()
	if cue == nil || cue.cover == "" || cue.cover != c.key || a.tabs.ActiveID.Get() != cue.origin {
		return nil
	}
	if _, ok := a.tabs.TabByID(cue.id); !ok {
		return nil
	}
	return cue
}

func (c *cardAction) open(front bool) {
	v := c.video
	// Scrubbing a cover selects a start time only for immediate playback.
	// A queued tab must keep its own checkpoint, including an unwatched zero.
	if front && c.previewTime != nil {
		v.PositionSec = c.previewTime().Seconds()
	}
	c.app.openFrom(v, front, c.key)
}

func (c *cardAction) click(background bool) {
	c.open(!background && !c.app.cfg.Peek().Navigation.ClickOpensInBackground)
}

// The secondary button always offers the opposite of a normal click.
func alternateVideoAction(defaultBackground bool, open func(front bool)) (*ui.SVG, string, func()) {
	if defaultBackground {
		return w.Play, "立即观看", func() { open(true) }
	}
	return w.TabPlus, "在后台打开", func() { open(false) }
}

func (a *App) noteBackground(id tabs.TabID, before int, cover string) {
	origin := a.tabs.ActiveID.Peek()
	if id == "" || id == origin {
		return
	}
	a.tabCue.Set(&tabCue{id: id, origin: origin, at: a.pointer, added: len(a.tabs.Tabs.Peek()) - before, cover: cover})
}

func (a *App) backgroundCue(p theme.Palette, hidden func() bool) {
	ctx := ui.Current()
	window := ctx.Size()
	ui.DynamicOn(a.tabCue.Get, func(cue *tabCue) {
		if cue == nil {
			return
		}
		mode := a.cfg.Peek().Navigation.BackgroundFeedback
		label := "已在后台打开"
		switch {
		case cue.added == 0:
			label = "已在后台"
		case cue.added > 1:
			label = fmt.Sprintf("已在后台打开 %d 个标签页", cue.added)
		}
		// When the strip is hidden the small icon alone lacks context.
		text := mode == "text" || cue.added != 1 || ui.Untrack(hidden)
		duration := 580 * time.Millisecond
		if text || cue.cover != "" {
			duration = 900 * time.Millisecond
		}
		expire := func() {
			if a.tabCue.Peek() == cue {
				a.tabCue.Set(nil)
			}
		}
		if cue.cover != "" {
			// A keyboard or menu open may have no hovered card. Keep the normal
			// timeout in that case, and only use the short grace period on leave.
			held := ui.NewMemo(func() bool {
				card := a.hoveredCard.Get()
				return card != nil && card.background() == cue
			})
			ui.Effect(func() {
				if held.Get() {
					duration = 350 * time.Millisecond
					return
				}
				ui.OnCleanup(ctx.After(duration, expire))
			})
			return
		}
		ui.OnCleanup(ctx.After(duration, expire))
		if mode == "tabs" || cue.at == (ui.Point{}) {
			return
		}
		ui.Show(func() bool {
			_, open := a.tabs.TabByID(cue.id)
			return open && a.tabs.ActiveID.Get() == cue.origin
		}, func() {
			badge := ui.Row().Label(label).IgnoreInput(true)
			size := badge.Size()
			badge.Style(s.Position(s.Absolute), s.ZIndex(10),
				s.Left(func() float32 {
					w := size.Get().Width
					return max(6, min(window.Get().Width-w-6, cue.at.X-w/2))
				}),
				s.Top(func() float32 {
					y := cue.at.Y - 42
					if y < 6 {
						y = cue.at.Y + 16
					}
					return max(6, min(window.Get().Height-36, y))
				}),
				s.Height(30), s.Padding(0, 8), s.Gap(6), s.Align(s.Center),
				s.Radius(theme.RadiusPill), s.Background(p.HUDSurface),
				s.BorderWidth(1), s.BorderColor(p.OverlayBorder),
				s.Enter(s.Scale(.78), s.Y(6), s.Opacity(.55)), s.Exit(s.Y(-5), s.Opacity(0)),
				ui.Animate(ui.Untrack(theme.TransitionTabCue))).Children(func() {
				ui.Icon(w.TabCheck).Style(s.Size(17), s.TextColor(p.Accent))
				if text {
					ui.Text(label).Style(theme.Caption, s.TextColor(p.OverlayText), s.NoShrink(true))
				}
			})
		})
	})
}

// The playback position is the only bar on a tab. Inactive videos use their
// saved position. Only the playing tab subscribes to player checkpoints.
func (a *App) tabProgress(p theme.Palette, id tabs.TabID, closing func() bool) {
	bar := ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Bottom(1), s.Left(7), s.Right(7), s.Height(2))
	size := bar.Size()
	var pixels int
	ui.Watch(func() int {
		if closing() {
			return 0
		}
		t, ok := a.tabs.TabByID(id)
		if !ok || t.Video == nil || t.Video.IsLive {
			return 0
		}
		v := t.Video
		fraction := v.Fraction()
		if a.tabs.PlayingID.Get() == id && a.ctrl.Duration.Get() > 0 {
			fraction = media.Fraction(a.ctrl.Progress.Get().Seconds(), a.ctrl.Duration.Get().Seconds())
		} else if a.tabFinished(t) {
			fraction = 1
		}
		if fraction <= 0 {
			return 0
		}
		return max(1, int(fraction*size.Get().Width+.5))
	}, func(value, _ int) { pixels = value; bar.Repaint() })
	bar.Draw(func(b *ui.Painter, r ui.Rect) {
		if pixels <= 0 {
			return
		}
		b.Fill(r, p.Hairline, 1)
		r.W = min(r.W, float32(pixels))
		b.Fill(r, p.Accent, 1)
	})
}

// The whole tab warms up with the timer. Keep playback bars, unread counts
// and the close warning visually distinct, including after a layout change.
func (a *App) tabCloseFeedback(p theme.Palette, id tabs.TabID, compact func() bool) {
	ui.DynamicOn(func() time.Time { return a.pendingTabClose.Get()[id].deadline }, func(deadline time.Time) {
		if deadline.IsZero() {
			return
		}
		early, late, ink := s.Hex("#FFF0CC"), s.Hex("#FFBF87"), s.Hex("#853A08")
		if p.Dark {
			early, late, ink = s.Hex("#42351F"), s.Hex("#78391D"), s.Hex("#FFD398")
		}
		reduced := theme.ReduceMotion.Peek()
		ui.Box().IgnoreInput(true).Label("即将自动关闭，切回此页可取消").Style(
			s.Position(s.Absolute), s.Insets(0), theme.FadeMotion()).Draw(func(b *ui.Painter, r ui.Rect) {
			phase := float32(.65)
			if !reduced && !b.ReduceMotion() {
				left := deadline.Sub(b.Now())
				phase = 1 - min(1, max(0, float32(left)/float32(tabCloseDelay)))
				if left > 0 {
					b.AnimationFrameRate(20)
				}
			}
			b.FillGradient(r, ui.LinearGradient{Angle: 100, From: early.Mix(late, .72*phase), To: early.Mix(late, .35+.65*phase)}, theme.RadiusSM)
		})
		// Share the close button's space without changing title wrapping.
		top := float32(7)
		if compact != nil {
			top = (verticalTabHeight - 16) / 2
		}
		icon := ui.Icon(w.Hourglass).IgnoreInput(true).Style(theme.HintMotion(), s.Position(s.Absolute),
			s.Top(top), s.Right(7), s.Size(16), s.TextColor(ink), s.GroupHover(s.Opacity(0)))
		if compact != nil {
			icon.Style(s.When(compact, s.Opacity(0)))
		}
	})
}
