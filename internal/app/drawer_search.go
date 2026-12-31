package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// Search an immutable snapshot off the UI thread. Live chat keeps arriving
// behind the results and becomes visible again when the query is cleared.
func drawerMatches[T any](a *App, query *ui.Signal[string], all func() []T, match func(T, string) bool) func() []T {
	window := ui.Current()
	found := ui.NewSignalFunc([]T(nil), nil)
	ui.Watch(func() string { return strings.ToLower(strings.TrimSpace(query.Get())) }, func(q, _ string) {
		if q == "" {
			found.Set(nil)
			return
		}
		ctx, cancel := context.WithCancel(a.lifetime)
		ui.OnCleanup(cancel)
		ui.OnCleanup(window.After(120*time.Millisecond, func() {
			items := ui.Untrack(all)
			fetchPlayback(a, ctx, func(ctx context.Context) ([]T, error) {
				rows := make([]T, 0)
				for _, item := range items {
					if ctx.Err() != nil {
						return nil, ctx.Err()
					}
					if match(item, q) {
						rows = append(rows, item)
					}
				}
				return rows, nil
			}, func(rows []T, _ error) { found.Set(rows) })
		}))
	})
	return func() []T {
		if strings.TrimSpace(query.Get()) == "" {
			return all()
		}
		if result := found.Get(); result != nil {
			return result
		}
		return all()
	}
}
