package installer

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSystemProxyTTL(t *testing.T) {
	var cache proxyCache
	now := time.Now()
	var calls atomic.Int32
	read := func() (string, string) { calls.Add(1); return "proxy", "local" }
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			s, o := cache.get(now, read)
			if s != "proxy" || o != "local" {
				t.Error(s, o)
			}
		})
	}
	wg.Wait()
	cache.get(now.Add(4*time.Second), read)
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
	cache.get(now.Add(5*time.Second), read)
	if calls.Load() != 2 {
		t.Fatal(calls.Load())
	}
}
