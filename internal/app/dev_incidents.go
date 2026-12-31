package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ZiyuZ/PiliFlow/internal/bili"
	"github.com/ZiyuZ/PiliFlow/internal/player"
	"github.com/ZiyuZ/PiliFlow/internal/version"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *App) incidentDir() string {
	if a.path == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(a.path), "logs", "diagnostics")
}

func (a *App) openIncidents() {
	dir := a.incidentDir()
	a.finish(func() {
		err := os.MkdirAll(dir, 0700)
		a.post(func() {
			if a.lifetime.Err() != nil {
				return
			}
			if err == nil {
				err = mygo.Shell.OpenPath(dir)
			}
			if err != nil {
				a.toast("无法打开诊断目录 · " + err.Error())
			}
		})
	})
}

// Never persist raw errors: transport and filesystem errors may contain
// signed URLs, account data or local filenames.
func failureCode(err error) string {
	var api *bili.APIError
	var httpErr *bili.HTTPError
	var network net.Error
	switch {
	case errors.As(err, &api):
		return fmt.Sprintf("api_%d", api.Code)
	case errors.As(err, &httpErr):
		return fmt.Sprintf("http_%d", httpErr.Status)
	case errors.Is(err, os.ErrPermission):
		return "permission"
	case errors.Is(err, os.ErrNotExist):
		return "missing"
	case errors.As(err, &network):
		if network.Timeout() {
			return "timeout"
		}
		return "network"
	case errors.Is(err, bili.ErrNoPlayableStream):
		return "no_stream"
	}
	return "unknown"
}

func (a *App) captureFailure(event string, err error) {
	if !a.playLog.recording || errors.Is(err, context.Canceled) {
		return
	}
	now := time.Now()
	code := failureCode(err)
	a.saveIncident(event, now, func(path, ver string) error {
		return os.WriteFile(path, []byte(fmt.Sprintf("time,event,code,app_ver\n%s,%s,%s,%s\n", eventTime(now), event, code, ver)), 0600)
	})
}

var incidentWrites sync.Mutex

const incidentTime = "20060102-150405.000"
const incidentPrefix = "PiliFlow-"

func (a *App) saveIncident(event string, at time.Time, write func(string, string) error) {
	dir := a.incidentDir()
	l := &a.playLog
	if dir == "" || at.Sub(l.saved[event]) < 30*time.Second {
		return
	}
	if l.saved == nil {
		l.saved = make(map[string]time.Time)
	}
	l.saved[event] = at
	name := incidentPrefix + at.Format(incidentTime) + "-" + event + ".csv"
	ver := version.Current().Version
	a.finish(func() {
		incidentWrites.Lock()
		err := os.MkdirAll(dir, 0700)
		if err == nil {
			err = write(filepath.Join(dir, name), ver)
		}
		if err == nil {
			pruneIncidents(dir)
		}
		incidentWrites.Unlock()
		if err != nil {
			a.post(func() {
				if a.lifetime.Err() == nil && a.playLog.recording {
					a.toast("异常记录保存失败 · " + err.Error())
				}
			})
		}
	})
}

func pruneIncidents(dir string) {
	const limit = 10
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var names []string
	for _, e := range entries {
		n, ok := strings.CutPrefix(e.Name(), incidentPrefix)
		if !ok || !e.Type().IsRegular() || !strings.HasSuffix(n, ".csv") || len(n) <= len(incidentTime) || n[len(incidentTime)] != '-' {
			continue
		}
		if _, err := time.Parse(incidentTime, n[:len(incidentTime)]); err == nil {
			names = append(names, e.Name())
		}
	}
	for len(names) > limit {
		os.Remove(filepath.Join(dir, names[0]))
		names = names[1:]
	}
}

func (a *App) finishIncident() {
	l := &a.playLog
	if l.pending == "" {
		return
	}
	event := l.pending
	l.pending, l.remaining = "", 0
	samples := slices.Clone(l.incident)
	a.saveIncident(event, l.triggered, func(path, ver string) error { return savePlaybackCSV(path, ver, samples, nil) })
}

func (a *App) watchPlaybackFailures() {
	c := a.ctrl
	ui.Watch(func() *streamInfo {
		b := a.live.Get()
		if b != nil && b.stream != nil {
			if s := b.stream.Get(); s != nil && s.err != nil {
				return s
			}
		}
		return nil
	}, func(s, _ *streamInfo) {
		if s != nil {
			a.captureFailure("stream", s.err)
		}
	})
	ui.Watch(c.Status.Get, func(status, _ player.BackendStatus) {
		if status != player.Error {
			return
		}
		l := &a.playLog
		a.finishIncident()
		sample := playbackSample{
			at: time.Now(), stream: l.stream, kind: c.Source.Peek().Kind, status: status,
			position: c.Position.Peek(), rate: c.Rate.Peek(), diag: c.Diag.Peek(),
			event: "player_error_" + failureCode(c.PlaybackError()),
		}
		l.add(sample)
		a.finishIncident()
	})
}
