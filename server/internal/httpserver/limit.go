package httpserver

import (
	"context"
	"math"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"
)

// Limiter is a token bucket per key, normally a client IP: burst requests at
// once, then perMin a minute.
type Limiter struct {
	mu         sync.Mutex
	perSec     float64
	burst      float64
	retryAfter string
	buckets    map[string]*bucket
	swept      time.Time
}

type bucket struct {
	tokens float64
	last   time.Time
}

// NewLimiter panics unless perMin and burst are at least 1; config.validate
// guarantees that for the configured limits.
func NewLimiter(perMin, burst int) *Limiter {
	if perMin < 1 || burst < 1 {
		panic("httpserver: NewLimiter needs perMin and burst >= 1")
	}
	return &Limiter{
		perSec:     float64(perMin) / 60,
		burst:      float64(burst),
		retryAfter: strconv.Itoa(int(math.Ceil(60 / float64(perMin)))),
		buckets:    map[string]*bucket{},
	}
}

// refill returns key's bucket brought up to now. Callers hold l.mu.
func (l *Limiter) refill(key string, now time.Time) *bucket {
	// ponytail: a sweep of the whole map once a minute under the one lock;
	// shard the map if a flood of distinct IPs makes the sweep show up.
	if now.Sub(l.swept) >= time.Minute {
		for k, b := range l.buckets {
			if b.tokens+now.Sub(b.last).Seconds()*l.perSec >= l.burst {
				delete(l.buckets, k)
			}
		}
		l.swept = now
	}
	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{tokens: l.burst, last: now}
		l.buckets[key] = b
	}
	if d := now.Sub(b.last); d > 0 {
		b.tokens = min(l.burst, b.tokens+d.Seconds()*l.perSec)
		b.last = now
	}
	return b
}

// Take spends one token for key. It returns false, spending nothing, when the
// key is out of tokens.
func (l *Limiter) Take(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.refill(key, now)
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// Empty reports whether Take would fail, without spending a token. It lets a
// caller limit only failures: check Empty first, Take after a failure.
func (l *Limiter) Empty(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.refill(key, now).tokens < 1
}

// Refuse answers 429 rate_limited with Retry-After.
func (l *Limiter) Refuse(w http.ResponseWriter) {
	w.Header().Set("Retry-After", l.retryAfter)
	WriteError(w, http.StatusTooManyRequests, "rate_limited", "too many attempts; try again later")
}

// Limit spends one token per request from the client's IP and answers 429
// when there is none.
func Limit(l *Limiter, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !l.Take(ClientIP(r.Context()), time.Now()) {
			l.Refuse(w)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type clientIPKey struct{}

// WithClientIP puts the client's key in the request context: the TCP peer's
// address without the port, except that an IPv6 client is keyed by its /64,
// since one site usually owns a whole /64, and an IPv4-mapped address by its
// IPv4 form. X-Forwarded-For is not trusted (see docs/security.md).
func WithClientIP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			ip = r.RemoteAddr
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), clientIPKey{}, clientKey(ip))))
	})
}

// clientKey maps a peer address to its limiter key. An address that does not
// parse is kept as it is.
func clientKey(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	a = a.Unmap()
	if a.Is6() {
		return netip.PrefixFrom(a, 64).Masked().String()
	}
	return a.String()
}

// ClientIP returns the address WithClientIP stored, or "" outside a request.
func ClientIP(ctx context.Context) string {
	ip, _ := ctx.Value(clientIPKey{}).(string)
	return ip
}
