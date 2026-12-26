//go:build !release

package dev

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/theme"
)

func TestTokenHotReloadDispatchesToUI(t *testing.T) {
	old := theme.Current.Peek()
	defer theme.Current.Set(old)

	dir := t.TempDir()
	tokensPath := filepath.Join(dir, "dev-tokens.toml")
	if err := os.WriteFile(tokensPath, []byte("accent = '#304ffe'\ncorner_scale = 1.25\n"), 0600); err != nil {
		t.Fatal(err)
	}
	queue := make(chan func(), 16)
	cleanup := WatchTokens(tokensPath, func(fn func()) { queue <- fn })
	defer cleanup()

	waitToken := func(accent string) theme.Tokens {
		t.Helper()
		deadline := time.After(3 * time.Second)
		for {
			select {
			case fn := <-queue:
				fn()
				if got := theme.Current.Peek(); got.Accent == accent {
					return got
				}
			case <-deadline:
				t.Fatalf("hot reload did not deliver accent %s; current %+v", accent, theme.Current.Peek())
			}
		}
	}

	first := waitToken("#304ffe")
	if first.CornerScale != 1.25 {
		t.Fatalf("first snapshot lost corner_scale: %+v", first)
	}

	if err := os.WriteFile(tokensPath, []byte("accent = '#ff8800'\ncorner_scale = 1.5\n"), 0600); err != nil {
		t.Fatal(err)
	}
	second := waitToken("#ff8800")
	if second.CornerScale != 1.5 {
		t.Fatalf("edited snapshot lost corner_scale: %+v", second)
	}
}
