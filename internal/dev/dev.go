//go:build !release

package dev

import (
	"os"
	"sync"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/store"
	"github.com/ZiyuZ/PiliFlow/internal/tabs"
	"github.com/ZiyuZ/PiliFlow/internal/theme"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	defaultSessionPath = ".local/dev-session.json"
	defaultTokensPath  = ".local/dev-tokens.toml"
)

// Session writes are debounced so rapid tab/playback updates do not hammer
// the disk on every MyGo signal change.
var saveDebounce = 300 * time.Millisecond

// Enabled reports whether development-only helpers are active in this build.
// Production builds made with `mygo build` (or `-tags release`) disable dev helpers.
func Enabled() bool { return mygo.IsDev() }

// Options configures the dev helpers attached to the tab manager.
type Options struct {
	// SkipSession leaves persistence to the production session manager.
	SkipSession bool
	// SessionPath stores the automatic dev session snapshot.
	SessionPath string
	// TokensPath is watched for design token hot reload.
	TokensPath string
	// Dispatch marshals background callbacks onto the MyGo UI thread.
	// The watcher runs on a worker goroutine, so callers normally pass
	// ctx.Post or an equivalent queue. When nil, callbacks run inline.
	Dispatch func(func())
}

func (o *Options) DisableSession() { o.SkipSession = true }

func (o *Options) normalize() {
	if o.SessionPath == "" {
		o.SessionPath = defaultSessionPath
	}
	if o.TokensPath == "" {
		o.TokensPath = defaultTokensPath
	}
	if o.Dispatch == nil {
		o.Dispatch = func(fn func()) { fn() }
	}
}

// Attach restores the previous dev session, persists future changes with a
// debounce, and starts design-token hot reload. Call cleanup on shutdown to
// stop the watcher and flush the latest session synchronously.
func Attach(mgr *tabs.Manager, opts Options) (cleanup func()) {
	opts.normalize()
	if mgr == nil {
		return func() {}
	}
	if !Enabled() {
		return func() {}
	}

	var saver *sessionSaver
	if !opts.SkipSession {
		restoreSession(mgr, opts.SessionPath)

		saver = newSessionSaver(opts.SessionPath, saveDebounce)
		ui.Effect(func() {
			// Subscribe to every signal that feeds ExportSession. ExportSession
			// itself reads with Peek so this explicit read defines the dependencies.
			_ = mgr.Tabs.Get()
			_ = mgr.ActiveID.Get()
			_ = mgr.BrowseSec.Get()
			saver.schedule(mgr.ExportSession())
		})
	}
	dispatch := opts.Dispatch
	stopWatch := theme.WatchFile(opts.TokensPath, func(t theme.Tokens) {
		dispatch(func() { theme.Current.Set(t) })
	})

	var once sync.Once
	return func() {
		once.Do(func() {
			stopWatch()
			if saver != nil {
				saver.close(mgr.ExportSession())
			}
		})
	}
}

func restoreSession(mgr *tabs.Manager, path string) {
	if _, err := os.Stat(path); err != nil {
		return
	}
	snapshot, err := store.LoadSession(path)
	if err != nil {
		return
	}
	mgr.RestoreSession(snapshot)
}

// sessionSaver atomically writes the latest snapshot after a quiet period.
// Snapshots are captured on the UI thread; only file I/O happens on the timer
// goroutine.
type sessionSaver struct {
	path  string
	delay time.Duration

	mu      sync.Mutex
	writeMu sync.Mutex
	timer   *time.Timer
	pending store.SessionSnapshot
	dirty   bool
	closed  bool
}

func newSessionSaver(path string, delay time.Duration) *sessionSaver {
	return &sessionSaver{path: path, delay: delay}
}

func (s *sessionSaver) schedule(snapshot store.SessionSnapshot) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.pending = snapshot
	s.dirty = true
	if s.timer == nil {
		s.timer = time.AfterFunc(s.delay, s.flushTimer)
	}
	s.mu.Unlock()
}

func (s *sessionSaver) flushTimer() {
	s.mu.Lock()
	s.timer = nil
	if s.closed || !s.dirty {
		s.mu.Unlock()
		return
	}
	snapshot := s.pending
	s.dirty = false
	s.mu.Unlock()

	s.writeIfOpen(snapshot)
}

func (s *sessionSaver) writeIfOpen(snapshot store.SessionSnapshot) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return
	}
	_ = store.SaveSession(s.path, snapshot)
}

func (s *sessionSaver) close(snapshot store.SessionSnapshot) {
	s.mu.Lock()
	s.closed = true
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.mu.Unlock()

	// Wait for any in-flight timer write, then persist the freshest UI-thread
	// snapshot so a restart always picks up the state at shutdown.
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_ = store.SaveSession(s.path, snapshot)
}
