// Package dedupe remembers recently seen keys, such as device envelope IDs
// (docs/protocol.md §6.2).
package dedupe

import (
	"sync"
	"time"
)

// Window reports keys seen within at least the last window. Keys live in two
// generations that rotate once per window, so a key is remembered for one to
// two windows and memory holds at most two windows of keys.
//
// ponytail: per process; a device that reconnects to another server process
// within the window can get one duplicate through. Move it to Postgres or a
// shared cache when several replicas run.
type Window struct {
	mu        sync.Mutex
	window    time.Duration
	now       func() time.Time
	start     time.Time // when cur began
	cur, prev map[string]struct{}
}

func New(window time.Duration) *Window {
	return &Window{window: window, now: time.Now, cur: map[string]struct{}{}}
}

// Seen reports whether key was recorded within the window. If not, it
// records key and returns false.
func (w *Window) Seen(key string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if now := w.now(); now.Sub(w.start) >= w.window {
		w.prev, w.cur, w.start = w.cur, map[string]struct{}{}, now
	}
	if _, ok := w.cur[key]; ok {
		return true
	}
	if _, ok := w.prev[key]; ok {
		return true
	}
	w.cur[key] = struct{}{}
	return false
}
