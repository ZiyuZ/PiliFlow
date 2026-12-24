package theme

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestTokenOverrides(t *testing.T) {
	got, err := ParseTokens([]byte("accent = '#304ffe'\noverlay_opacity = 0\ndrawer_width = 420"))
	if err != nil {
		t.Fatal(err)
	}
	want := Defaults()
	want.Accent, want.OverlayOpacity, want.DrawerWidth = "#304ffe", 0, 420
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for _, p := range []Palette{Light, Dark, OnDark} {
		applied := got.Apply(p)
		if applied.Accent != s.Hex(want.Accent) || applied.OverlaySurface.A != 0 || applied.OverlayText != OnDark.Text {
			t.Fatalf("incorrect palette override: %+v", applied)
		}
	}
	for _, invalid := range []string{"accent='oops'", "accent='#1230'", "overlay_opacity=nan", "animation_speed=0", "drawer_width=-1", "corner_scale=inf", "acccent='#fff'"} {
		if _, err := ParseTokens([]byte(invalid)); err == nil {
			t.Errorf("accepted %q", invalid)
		}
	}
}

func TestMotionPreferences(t *testing.T) {
	defer Current.Set(Current.Peek())
	defer ReduceMotion.Set(ReduceMotion.Peek())
	tokens := Defaults()
	tokens.AnimationSpeed = 2
	Current.Set(tokens)
	overlay := TransitionOverlay()
	if overlay.Animation.Duration != 100*time.Millisecond || overlay.ExitDuration != 130*time.Millisecond || TransitionDrawer().Animation.Spring.Duration != 160*time.Millisecond {
		t.Fatal("speed override must scale both curves and spring periods")
	}
	ReduceMotion.Set(true)
	for _, tr := range []*ui.Transition{TransitionTab(), TransitionDrawer(), TransitionCard(), TransitionPress()} {
		if tr.Pose || tr.Position || !tr.Opacity || tr.Animation.Duration <= 0 {
			t.Fatalf("unexpected reduced transition: %+v", tr)
		}
	}
}
