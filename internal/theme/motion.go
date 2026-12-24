package theme

import (
	"time"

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
	return transition(ui.Transition{Animation: AnimHover, Colors: true})
}
func TransitionPress() *ui.Transition {
	return transition(ui.Transition{Animation: AnimPress, Pose: true})
}
func TransitionTab() *ui.Transition {
	return transition(ui.Transition{Animation: AnimTab, Position: true, Pose: true, Colors: true, Opacity: true})
}
func TransitionDrawer() *ui.Transition {
	return transition(ui.Transition{Animation: AnimDrawer, Pose: true, Position: true, Opacity: true})
}
func TransitionOverlay() *ui.Transition {
	return transition(ui.Transition{Animation: AnimOverlayIn, Opacity: true, ExitDuration: AnimOverlayOut.Duration, ExitEase: AnimOverlayOut.Ease})
}
func TransitionCard() *ui.Transition {
	return transition(ui.Transition{Animation: AnimCard, Pose: true, Shadow: true, Colors: true})
}
