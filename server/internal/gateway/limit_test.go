package gateway

import (
	"testing"
	"time"
)

func TestBucket(t *testing.T) {
	now := time.Unix(1731052800, 0)
	b := newBucket(2, 3, now)
	for i := range 3 {
		if !b.take(now) {
			t.Fatalf("message %d within the burst was dropped", i+1)
		}
	}
	if b.take(now) {
		t.Fatal("message beyond the burst passed")
	}
	half := now.Add(500 * time.Millisecond)
	if !b.take(half) || b.take(half) {
		t.Fatal("half a second at 2/s must refill exactly one token")
	}
	later := now.Add(time.Hour)
	for i := range 3 {
		if !b.take(later) {
			t.Fatalf("after a long pause, message %d was dropped", i+1)
		}
	}
	if b.take(later) {
		t.Fatal("refill must stop at the burst")
	}
	if b.take(now) {
		t.Fatal("a clock that goes back must not refill")
	}
}

func TestBucketZeroRateIsUnlimited(t *testing.T) {
	now := time.Unix(1731052800, 0)
	b := newBucket(0, 0, now)
	for range 1000 {
		if !b.take(now) {
			t.Fatal("rate 0 must not limit")
		}
	}
}
