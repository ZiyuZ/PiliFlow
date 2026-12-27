package store

import (
	"sync"
	"time"
)

// Saver serializes writes without making the UI wait for disk I/O. A newer
// request supersedes all pending writes, including an update checkpoint.
type Saver[T any] struct {
	path    string
	save    func(string, T) error
	clone   func(T) T
	delay   time.Duration
	onError func(error)

	mu       sync.Mutex
	writeMu  sync.Mutex
	revision uint64
	timer    *time.Timer
	closed   bool
}

type writeMode uint8

const (
	delayedWrite writeMode = iota
	checkpoint
	finalWrite
)

// NewSaver takes immutable snapshots. Writers may still own an older snapshot
// after Schedule or PrepareFlush returns.
func NewSaver[T any](path string, save func(string, T) error, onError func(error)) *Saver[T] {
	return &Saver[T]{path: path, save: save, onError: onError, delay: 300 * time.Millisecond}
}

func NewConfigSaver(path string, delay time.Duration, onError func(error)) *Saver[Config] {
	s := NewSaver(path, Save, onError)
	s.clone = Config.Clone
	if delay > 0 {
		s.delay = delay
	}
	return s
}

func (s *Saver[T]) Schedule(value T) {
	s.prepare(value, delayedWrite)
}

// PrepareFlush captures the value on the caller's thread. Run the returned
// write on a worker before applying an update or shutting down.
func (s *Saver[T]) PrepareFlush(value T) func() error {
	return s.prepare(value, checkpoint)
}

func (s *Saver[T]) Close(value T) error {
	return s.prepare(value, finalWrite)()
}

func (s *Saver[T]) prepare(value T, mode writeMode) func() error {
	if s == nil || s.path == "" {
		return func() error { return nil }
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return func() error { return nil }
	}
	s.closed = mode == finalWrite
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if s.clone != nil {
		value = s.clone(value)
	}
	s.revision++
	id := s.revision
	write := func() error {
		s.writeMu.Lock()
		defer s.writeMu.Unlock()
		s.mu.Lock()
		current := s.revision == id
		s.mu.Unlock()
		if !current {
			return nil
		}
		return s.save(s.path, value)
	}
	if mode == delayedWrite {
		s.timer = time.AfterFunc(s.delay, func() {
			if err := write(); err != nil && s.onError != nil {
				s.onError(err)
			}
		})
	}
	return write
}
