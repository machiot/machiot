package dedupe

import (
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// at fixes w's clock at t0 + d.
func at(w *Window, t0 time.Time, d time.Duration) { w.now = func() time.Time { return t0.Add(d) } }

func TestSeen(t *testing.T) {
	w := New(10 * time.Minute)
	t0 := time.Unix(1700000000, 0)
	steps := []struct {
		at   time.Duration
		key  string
		seen bool
	}{
		{0, "dev/1", false},
		{0, "dev/1", true},
		{0, "dev/2", false},
		{9*time.Minute + 59*time.Second, "dev/1", true},
		{10 * time.Minute, "dev/1", true}, // rotated into the previous generation, still remembered
		{19*time.Minute + 59*time.Second, "dev/2", true},
		{20 * time.Minute, "dev/1", false}, // more than a window old: forgotten
		{20 * time.Minute, "dev/1", true},
	}
	for _, st := range steps {
		at(w, t0, st.at)
		if got := w.Seen(st.key); got != st.seen {
			t.Fatalf("at +%s Seen(%q) = %v, want %v", st.at, st.key, got, st.seen)
		}
	}
}

func TestSeenKeepsAKeyForAWholeWindow(t *testing.T) {
	w := New(time.Minute)
	t0 := time.Unix(1700000000, 0)
	at(w, t0, 0)
	w.Seen("start") // starts the first generation at t0
	at(w, t0, 59*time.Second)
	if w.Seen("k") {
		t.Fatal("new key reported as seen")
	}
	at(w, t0, 60*time.Second) // rotates just after k was added
	w.Seen("other")
	at(w, t0, 118*time.Second)
	if !w.Seen("k") {
		t.Fatal("k forgotten 59s after it was added")
	}
}

func TestSeenConcurrent(t *testing.T) {
	w := New(time.Minute)
	var fresh atomic.Int64
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for j := range 100 {
				if !w.Seen(strconv.Itoa(j)) {
					fresh.Add(1)
				}
			}
		})
	}
	wg.Wait()
	if n := fresh.Load(); n != 100 {
		t.Fatalf("%d keys reported new, want 100", n)
	}
}
