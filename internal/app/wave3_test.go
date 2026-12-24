package app

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type settingsBackend struct {
	player.Backend
	hw, quality string
}

func (b *settingsBackend) SetHWDec(v string) error         { b.hw = v; return nil }
func (b *settingsBackend) SetRenderQuality(v string) error { b.quality = v; return nil }

func TestWave3PerformanceAndAccent(t *testing.T) {
	defer theme.Appearance.Set(theme.Appearance.Peek())
	defer theme.SystemAccent.Set(theme.SystemAccent.Peek())
	defer theme.AccentChoice.Set(theme.AccentChoice.Peek())
	defer theme.LiteMode.Set(theme.LiteMode.Peek())
	defer theme.ReduceMotion.Set(theme.ReduceMotion.Peek())
	cfg := store.DefaultConfig()
	cfg.Appearance.Theme = "light"
	cfg.Player.RenderQuality = "high"
	cfg.Player.OverlayMaterial = "frosted"
	b := &settingsBackend{Backend: player.NewMockBackend()}
	a := New(cfg, "", tabs.NewManager(), func() player.Backend { return b })
	defer a.ctrl.Close()
	a.jump(tabs.SectionSettings)
	v := ui.NewTester(a.View, 920, 580)
	defer v.Close()
	click := func(name string) {
		t.Helper()
		if err := v.Click(name); err != nil {
			t.Fatal(err)
		}
		v.Advance(time.Second)
	}
	v.Advance(time.Second)
	click("冰川蓝")
	if theme.Resolve(false).Accent != s.Hex("#2563EB") || theme.ResolveCinema().Accent != s.Hex("#60A5FA") {
		t.Fatal("accent did not propagate")
	}
	click("性能模式")
	if !theme.LiteMode.Peek() || !theme.ReduceMotion.Peek() || a.overlayMaterial(true, false) != nil || effectiveRenderQuality(a.cfg.Peek()) != "lite" || b.quality != "lite" {
		t.Fatal("performance mode not applied")
	}
	if _, ok := v.Find("已由性能模式接管"); !ok {
		t.Fatal("missing override hint")
	}
	click("播放与画质")
	click("关闭（软解）")
	if b.hw != "no" {
		t.Fatal("runtime hardware decode not applied")
	}
	if r, ok := v.Find("均衡"); ok {
		v.ClickAt(r.Center())
	} else {
		t.Fatal("missing quality preset")
	}
	click("外观")
	click("性能模式")
	if theme.ReduceMotion.Peek() || a.overlayMaterial(false, true) == nil || b.quality != "high" || a.cfg.Peek().Player.OverlayMaterial != "frosted" {
		t.Fatal("saved preferences lost")
	}
	click("交互与快捷键")
	click("数据与诊断")
	if _, ok := v.Find("未设置"); !ok {
		t.Fatal("memory config directory")
	}
	if len(v.Untracked())+len(v.OwnedWrites())+len(v.StaticEffects()) != 0 {
		t.Fatal(v.Untracked(), v.OwnedWrites(), v.StaticEffects())
	}
}

func TestWave3QueueAdvance(t *testing.T) {
	cfg := store.DefaultConfig()
	cfg.Navigation.AutoCloseQueuedTab = true
	a := New(cfg, "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	first, second := catalog[0].snapshot(), catalog[1].snapshot()
	a.setQueue("test", []tabs.VideoSnapshot{first, second})
	a.playQueued(first, false)
	old := a.tabs.PlayingID.Peek()
	a.next(old)
	if _, ok := a.tabs.TabByID(old); ok || a.tabs.PlayingID.Peek() != a.tabs.ActiveID.Peek() || a.ctrl.Source.Peek().ID != second.ID || a.ctrl.Status.Peek() != player.Playing {
		t.Fatal("advancing disturbed playback")
	}
}

func TestWave3StepsAndMediaKeys(t *testing.T) {
	cfg := store.DefaultConfig()
	cfg.Player.SeekStepSec = 15
	cfg.Player.VolumeStepPct = 10
	cfg.Player.Volume = .4
	cfg.Player.WheelVolume = true
	a := New(cfg, "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.open(catalog[0].snapshot(), true)
	first := a.tabs.PlayingID.Peek()
	a.open(catalog[1].snapshot(), true)
	a.ctrl.Pause()
	a.seek(0)
	v := ui.NewTester(a.View, 1100, 700)
	defer v.Close()
	v.Advance(time.Second)
	v.Key(0, ui.KeyRight)
	v.Key(0, ui.KeyUp)
	if a.ctrl.Position.Peek() != 15*time.Second || math.Abs(a.ctrl.Volume.Peek()-.5) > 1e-6 {
		t.Fatal(a.ctrl.Position.Peek(), a.ctrl.Volume.Peek())
	}
	v.Key(0, ui.KeyLeft)
	v.Key(0, ui.KeyDown)
	if a.ctrl.Position.Peek() != 0 || math.Abs(a.ctrl.Volume.Peek()-.4) > 1e-6 {
		t.Fatal("inverse steps")
	}
	v.Scroll(ui.Point{X: 420, Y: 300}, 0, 120)
	if math.Abs(a.ctrl.Volume.Peek()-.3) > 1e-6 {
		t.Fatal("wheel step", a.ctrl.Volume.Peek())
	}
	a.mediaCommand(mygo.MediaSeek, 10*time.Second)
	a.mediaCommand(mygo.MediaPrevious, 0)
	if a.ctrl.Position.Peek() != 0 || a.tabs.PlayingID.Peek() == first {
		t.Fatal("previous should restart")
	}
	a.mediaCommand(mygo.MediaPrevious, 0)
	if a.tabs.PlayingID.Peek() != first {
		t.Fatal("previous tab")
	}
}

func TestWave3Session(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app", "session.json")
	for page, want := range map[string]tabs.BrowseSection{"home": tabs.SectionHome, "hot": tabs.SectionHot, "dynamic": tabs.SectionDynamic} {
		m := tabs.NewManager()
		ApplyStartupPage(m, path, page)
		if m.BrowseSec.Peek() != want {
			t.Fatal(page)
		}
	}
	m := tabs.NewManager()
	flush := AttachSessionPersistence(m, path, "hot")
	id := m.OpenVideo(catalog[0].snapshot(), true)
	m.UpdateVideo(id, func(v *tabs.VideoSnapshot) { v.PositionSec = 42 })
	m.SetPlaying(id)
	flush()
	restored := tabs.NewManager()
	ApplyStartupPage(restored, path, "restore")
	tab, ok := restored.TabByID(id)
	if !ok || tab.Video.PositionSec != 42 || restored.BrowseSec.Peek() != tabs.SectionHot || restored.ActiveID.Peek() != id || restored.PlayingID.Peek() != "" {
		t.Fatal("restore must retain position without autoplay")
	}
}

func TestWave3ForwardedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.mp4")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	a := New(store.DefaultConfig(), "", tabs.NewManager(), nil)
	defer a.ctrl.Close()
	a.handleSecondInstance([]string{"--ignored", "sample.mp4"}, dir)
	if a.ctrl.Source.Peek().PathOrURL != path {
		t.Fatal("relative file not resolved")
	}
}
