package gateway

import "time"

type bucket struct {
	rate, burst, tokens float64
	last                time.Time
}

func newBucket(rate, burst int, now time.Time) bucket {
	b := float64(max(burst, 1))
	return bucket{rate: float64(rate), burst: b, tokens: b, last: now}
}

func (b *bucket) take(now time.Time) bool {
	if b.rate <= 0 {
		return true
	}
	if now.After(b.last) {
		b.tokens = min(b.burst, b.tokens+now.Sub(b.last).Seconds()*b.rate)
		b.last = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}
