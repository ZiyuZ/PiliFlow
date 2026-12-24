package theme

import (
	"os"
	"path/filepath"
	"sync"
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

func TestAccentPresetsSystemAndCinema(t *testing.T) {
	defer AccentChoice.Set(AccentChoice.Peek())
	defer SystemAccent.Set(SystemAccent.Peek())
	defer Current.Set(Current.Peek())
	defer Appearance.Set(Appearance.Peek())

	presets := map[string][2]string{
		"pink":  {"#FB7299", "#FF7EA6"},
		"blue":  {"#2563EB", "#60A5FA"},
		"green": {"#059669", "#34D399"},
		"amber": {"#D97706", "#FBBF24"},
	}
	for choice, colors := range presets {
		AccentChoice.Set(choice)
		Appearance.Set(ModeLight)
		if got := Resolve(false).Accent; got != s.Hex(colors[0]) {
			t.Errorf("%s light accent = %v, want %s", choice, got, colors[0])
		}
		if got := ResolveCinema().Accent; got != s.Hex(colors[1]) {
			t.Errorf("%s cinema accent = %v, want %s", choice, got, colors[1])
		}
		Appearance.Set(ModeDark)
		if got := Resolve(false).Accent; got != s.Hex(colors[1]) {
			t.Errorf("%s dark accent = %v, want %s", choice, got, colors[1])
		}
	}

	// System accent uses the platform color when available and otherwise
	// falls back to the pink preset.
	AccentChoice.Set("system")
	Appearance.Set(ModeLight)
	SystemAccent.Set(s.Color{})
	if got := Resolve(false).Accent; got != s.Hex("#FB7299") {
		t.Fatalf("system accent fallback light = %v, want pink", got)
	}
	Appearance.Set(ModeDark)
	if got := Resolve(false).Accent; got != s.Hex("#FF7EA6") {
		t.Fatalf("system accent fallback dark = %v, want pink", got)
	}
	platform := s.Hex("#12AB34")
	SystemAccent.Set(platform)
	if got := Resolve(false).Accent; got != platform {
		t.Fatalf("system accent = %v, want %v", got, platform)
	}
	if got := ResolveCinema().Accent; got != platform {
		t.Fatalf("cinema system accent = %v, want %v", got, platform)
	}

	// Token overrides still win over the chosen accent.
	tokens := Defaults()
	tokens.Accent = "#304FFE"
	Current.Set(tokens)
	AccentChoice.Set("amber")
	if got := Resolve(false).Accent; got != s.Hex("#304FFE") {
		t.Fatalf("token accent override = %v, want #304FFE", got)
	}
	if got := ResolveCinema().Accent; got != s.Hex("#304FFE") {
		t.Fatalf("cinema token accent override = %v, want #304FFE", got)
	}
}

func TestWatchFileStopNonBlocking(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theme.toml")
	if err := os.WriteFile(path, []byte("accent = '#304ffe'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	var startedOnce, releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()

	stop := WatchFile(path, func(Tokens) {
		startedOnce.Do(func() { close(started) })
		<-release
	})
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("watch callback did not start")
	}

	stopped := make(chan struct{})
	go func() {
		stop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("stop blocked on an in-flight onUpdate callback")
	}
	stop() // idempotent and still non-blocking
	unblock()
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
