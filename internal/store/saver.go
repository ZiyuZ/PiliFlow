package store

import (
	"sync"
	"time"
)

const defaultConfigSaveDelay = 300 * time.Millisecond

// ConfigSaver debounces config persistence so rapid UI changes (such as
// dragging a slider) never perform disk I/O on the UI thread. Schedule records
// the latest config and arms a timer; the atomic write happens on the timer
// goroutine. Flush and Close write synchronously so shutdown never loses the
// freshest settings.
type ConfigSaver struct {
	path    string
	delay   time.Duration
	onError func(error)

	mu       sync.Mutex
	writeMu  sync.Mutex
	revision uint64
	timer    *time.Timer
	pending  Config
	dirty    bool
	closed   bool
}

// NewConfigSaver creates a debounced config saver. A non-positive delay uses
// the default of 300ms. onError is called from the timer goroutine when a
// scheduled background write fails.
func NewConfigSaver(path string, delay time.Duration, onError func(error)) *ConfigSaver {
	if delay <= 0 {
		delay = defaultConfigSaveDelay
	}
	return &ConfigSaver{path: path, delay: delay, onError: onError}
}

// Schedule records the latest config and resets the debounce timer. It never
// blocks on disk I/O and is safe to call from the UI thread. It is a no-op
// when the path is empty or the saver is closed.
func (s *ConfigSaver) Schedule(cfg Config) {
	if s == nil || s.path == "" {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.pending = cfg.Clone()
	s.dirty = true
	if s.timer != nil {
		s.timer.Stop()
	}
	s.revision++
	id := s.revision
	s.timer = time.AfterFunc(s.delay, func() { s.flushTimer(id) })
	s.mu.Unlock()
}

func (s *ConfigSaver) flushTimer(id uint64) {
	s.writeMu.Lock()
	s.mu.Lock()
	if s.revision != id || s.timer == nil {
		s.mu.Unlock()
		s.writeMu.Unlock()
		return
	}
	s.timer = nil
	if s.closed || !s.dirty || s.path == "" {
		s.mu.Unlock()
		s.writeMu.Unlock()
		return
	}
	cfg := s.pending
	s.dirty = false
	s.mu.Unlock()

	err := Save(s.path, cfg)
	s.writeMu.Unlock()

	if err != nil && s.onError != nil {
		s.onError(err)
	}
}

// PrepareFlush captures a checkpoint without blocking the UI thread.
// A later change or shutdown supersedes the returned write.
func (s *ConfigSaver) PrepareFlush(cfg Config) func() error {
	if s == nil || s.path == "" {
		return func() error { return nil }
	}
	s.mu.Lock()
	s.revision++
	id := s.revision
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.dirty = false
	s.mu.Unlock()
	snapshot := cfg.Clone()
	return func() error {
		s.writeMu.Lock()
		defer s.writeMu.Unlock()
		s.mu.Lock()
		current := !s.closed && id == s.revision
		s.mu.Unlock()
		if !current {
			return nil
		}
		return Save(s.path, snapshot)
	}
}

// Flush cancels any pending debounce timer, waits for an in-flight background
// write to finish, then synchronously persists cfg.
func (s *ConfigSaver) Flush(cfg Config) error {
	return s.PrepareFlush(cfg)()
}

// Close marks the saver closed, stops pending writes, and flushes cfg once.
// Subsequent calls are idempotent and return nil.
func (s *ConfigSaver) Close(cfg Config) error {
	if s == nil || s.path == "" {
		return nil
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.dirty = false
	s.mu.Unlock()

	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return Save(s.path, cfg)
}
