package gateway

import "time"

// bucket is a token bucket: rate tokens per second, holding at most burst.
// Not safe for concurrent use; Receive is serial per session.
type bucket struct {
	rate, burst, tokens float64
	last                time.Time
}

// newBucket starts full. rate <= 0 disables the limit.
func newBucket(rate, burst int, now time.Time) bucket {
	b := float64(max(burst, 1))
	return bucket{rate: float64(rate), burst: b, tokens: b, last: now}
}

// take reports whether one message may pass at now, spending a token if so.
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
