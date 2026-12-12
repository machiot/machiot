package httpserver

import (
	"context"
	"math"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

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

func (l *Limiter) refill(key string, now time.Time) *bucket {
	// ponytail: a sweep of the whole map once a minute under the one lock;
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

func (l *Limiter) Empty(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.refill(key, now).tokens < 1
}

func (l *Limiter) Refuse(w http.ResponseWriter) {
	w.Header().Set("Retry-After", l.retryAfter)
	WriteError(w, http.StatusTooManyRequests, "rate_limited", "too many attempts; try again later")
}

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

func WithClientIP(next http.Handler) http.Handler { return ClientIPBehind(nil)(next) }

func ClientIPBehind(trusted []netip.Prefix) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil {
				ip = r.RemoteAddr
			}
			if len(trusted) > 0 && isTrusted(ip, trusted) {
				ip = forwardedFor(r.Header.Values("X-Forwarded-For"), trusted, ip)
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), clientIPKey{}, clientKey(ip))))
		})
	}
}

func forwardedFor(headers []string, trusted []netip.Prefix, peer string) string {
	var hops []string
	for _, h := range headers {
		for _, v := range strings.Split(h, ",") {
			hops = append(hops, strings.TrimSpace(v))
		}
	}
	for i := len(hops) - 1; i >= 0; i-- {
		if _, err := netip.ParseAddr(hops[i]); err != nil {
			return peer
		}
		if !isTrusted(hops[i], trusted) {
			return hops[i]
		}
	}
	return peer
}

func isTrusted(ip string, trusted []netip.Prefix) bool {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	a = a.Unmap()
	for _, p := range trusted {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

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

func ClientIP(ctx context.Context) string {
	ip, _ := ctx.Value(clientIPKey{}).(string)
	return ip
}
