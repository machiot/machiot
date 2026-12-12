package dedupe

import (
	"sync"
	"time"
)

// ponytail: per process; a device that reconnects to another server process
type Window struct {
	mu        sync.Mutex
	window    time.Duration
	now       func() time.Time
	start     time.Time
	cur, prev map[string]struct{}
}

func New(window time.Duration) *Window {
	return &Window{window: window, now: time.Now, cur: map[string]struct{}{}}
}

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
