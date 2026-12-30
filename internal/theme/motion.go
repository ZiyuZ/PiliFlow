package theme

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ReduceMotion supplements MyGo's automatic desktop motion preference.
var ReduceMotion = ui.NewSignal(false)

// Base animations are unscaled. Use the transition helpers for live preferences.
var (
	AnimHover      = fade(150 * time.Millisecond)
	AnimPress      = spring(180*time.Millisecond, .12)
	AnimTab        = spring(260*time.Millisecond, .08)
	AnimDrawer     = spring(320*time.Millisecond, .04)
	AnimOverlayIn  = fade(200 * time.Millisecond)
	AnimOverlayOut = fade(260 * time.Millisecond)
	AnimCard       = spring(240*time.Millisecond, .08)
)

func fade(d time.Duration) ui.Animation {
	return ui.Animation{Duration: d, Ease: ui.EaseOut, NonMotion: true}
}
func spring(d time.Duration, bounce float64) ui.Animation {
	return ui.Animation{Spring: ui.SpringOptions{Duration: d, Bounce: bounce}}
}

func transition(t ui.Transition) *ui.Transition {
	if ReduceMotion.Get() {
		// An empty property mask would enable every paint property, including Pose.
		return &ui.Transition{Animation: fade(80 * time.Millisecond), Opacity: true, Colors: t.Colors}
	}
	speed := float64(Current.Get().AnimationSpeed)
	if speed > 0 && speed != 1 {
		t.Animation.Duration = time.Duration(float64(t.Animation.Duration) / speed)
		t.Animation.Spring.Duration = time.Duration(float64(t.Animation.Spring.Duration) / speed)
		t.ExitDuration = time.Duration(float64(t.ExitDuration) / speed)
	}
	return &t
}

func TransitionHover() *ui.Transition {
	return transition(ui.Transition{Animation: AnimHover, Colors: true, Opacity: true})
}
func TransitionSettings() *ui.Transition {
	return transition(ui.Transition{Animation: ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseInOut}, Opacity: true})
}
func TransitionPress() *ui.Transition {
	return transition(ui.Transition{Animation: AnimPress, Pose: true})
}
func TransitionTab() *ui.Transition {
	return transition(ui.Transition{Animation: AnimTab, Colors: true, Opacity: true})
}
func TransitionTabOpen() *ui.Transition {
	return transition(ui.Transition{Animation: spring(165*time.Millisecond, .08), Pose: true, Colors: true, Opacity: true})
}
func TransitionTabCue() *ui.Transition {
	return transition(ui.Transition{Animation: spring(145*time.Millisecond, .12), Pose: true, Opacity: true, ExitDuration: 115 * time.Millisecond, ExitEase: ui.EaseOut})
}
func TransitionCoverFeedback() *ui.Transition {
	return transition(ui.Transition{Animation: fade(90 * time.Millisecond), Opacity: true, ExitDuration: 160 * time.Millisecond, ExitEase: ui.EaseOut})
}
func TransitionDrawer() *ui.Transition {
	return transition(ui.Transition{Animation: AnimDrawer, Pose: true, Position: true, Opacity: true})
}
func TransitionVideoBar() *ui.Transition {
	return transition(ui.Transition{Animation: AnimDrawer, Pose: true, Opacity: true, ExitDuration: 75 * time.Millisecond, ExitEase: ui.EaseOut})
}
func TransitionOverlay() *ui.Transition {
	return transition(ui.Transition{Animation: AnimOverlayIn, Opacity: true, ExitDuration: AnimOverlayOut.Duration, ExitEase: AnimOverlayOut.Ease})
}
func TransitionCard() *ui.Transition {
	return transition(ui.Transition{Animation: AnimCard, Pose: true, Shadow: true, Colors: true})
}

// LayoutProgress keeps related dimensions in sync across a layout change.
func LayoutProgress(active func() bool, motion func() *ui.Transition) func() float32 {
	target := func() float32 {
		if active() {
			return 1
		}
		return 0
	}
	t := ui.Untrack(motion)
	if !t.Pose {
		return target
	}
	value := ui.AnimateTo(target, t.Animation)
	return func() float32 { return min(1, max(0, value.Get())) }
}

// The window remounts its appearance subtree when motion preferences change.
// Style construction must not subscribe the current list or page to them.
func HoverMotion() s.Attr { return ui.Animate(ui.Untrack(TransitionHover)) }

func CardMotion() s.Attr {
	t := ui.Untrack(TransitionCard)
	if !t.Pose {
		return ui.Animate(t)
	}
	return s.Of(s.Hover(s.Y(-2)), ui.Animate(t))
}

func TapMotion() s.Attr {
	t := ui.Untrack(TransitionPress)
	t.Colors, t.Opacity = true, true
	if !t.Pose {
		return ui.Animate(t)
	}
	return s.Of(s.Pressed(s.Scale(.965)), ui.Animate(t))
}

// Animate the incoming pane only. The previous list, including any video
// surfaces and scroll handlers, can be disposed immediately.
func PaneMotion() s.Attr {
	t := ui.Untrack(func() *ui.Transition {
		return transition(ui.Transition{Animation: ui.Animation{Duration: 155 * time.Millisecond, Ease: ui.EaseOut}, Pose: true, Opacity: true})
	})
	if !t.Pose {
		return s.Of(s.Enter(s.Opacity(.78)), ui.Animate(t))
	}
	return s.Of(s.Enter(s.Opacity(.52), s.Y(5)), ui.Animate(t))
}

func PopupMotion() s.Attr {
	t := ui.Untrack(func() *ui.Transition {
		return transition(ui.Transition{Animation: spring(190*time.Millisecond, .025), Pose: true, Opacity: true, ExitDuration: 115 * time.Millisecond, ExitEase: ui.EaseOut})
	})
	if !t.Pose {
		return s.Of(s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)), ui.Animate(t))
	}
	return s.Of(s.Enter(s.Opacity(0), s.Y(7), s.Scale(.978)), s.Exit(s.Opacity(0), s.Scale(.99)), ui.Animate(t))
}

func FadeMotion() s.Attr {
	return s.Of(s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)), ui.Animate(ui.Untrack(TransitionCoverFeedback)))
}

// Let the artwork settle just after the playback controls.
func AudioMotion(artwork bool) s.Attr {
	duration, y, scale := 240*time.Millisecond, 12, float32(.985)
	if artwork {
		duration, y, scale = 320*time.Millisecond, 6, .955
	}
	t := ui.Untrack(func() *ui.Transition {
		return transition(ui.Transition{Animation: spring(duration, .025), Pose: true, Opacity: true, ExitDuration: 145 * time.Millisecond, ExitEase: ui.EaseOut})
	})
	if !t.Pose {
		return s.Of(s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)), ui.Animate(t))
	}
	return s.Of(s.Enter(s.Opacity(0), s.Y(y), s.Scale(scale)), s.Exit(s.Opacity(0), s.Y(6), s.Scale(.985)), ui.Animate(t))
}

// A loaded image or list replaces a placeholder once. No outgoing copy
// should remain when another load starts or the user scrolls.
func ContentFade() s.Attr {
	return s.Of(s.Enter(s.Opacity(.45)), ui.Animate(ui.Untrack(TransitionCoverFeedback)))
}

func HintMotion() s.Attr {
	t := ui.Untrack(TransitionTabCue)
	t.Colors = true
	if !t.Pose {
		return s.Of(s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)), ui.Animate(t))
	}
	return s.Of(s.Enter(s.Opacity(0), s.Scale(.93), s.Y(3)), s.Exit(s.Opacity(0), s.Y(2)), ui.Animate(t))
}

func ReorderMotion() s.Attr {
	t := ui.Untrack(TransitionTabOpen)
	t.Position = t.Pose
	return s.Of(s.Enter(s.Opacity(0)), ui.Animate(t))
}
